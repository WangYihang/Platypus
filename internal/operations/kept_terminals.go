package operations

import (
	"context"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Shells that go on when the browser goes away (docs/design/terminal-stays.md).

const (
	// maxKept is how many of them one user may have.
	maxKept = 16
	// KeptUnattended is how long one goes on while nobody has it.
	KeptUnattended = 24 * time.Hour
)

// ErrUnattended ends a terminal that nobody had for KeptUnattended.
var ErrUnattended error = &accessEnd{"unattended"}

// Seat is the access to a terminal of one sign-in of its user. The one that took
// it last is asked for while the shell runs, also when nobody has it.
type Seat struct {
	Caller Caller
	*hostAccess
}

func (s *Service) seat(c *Call, work string) *Seat {
	return &Seat{Caller: *c.Caller, hostAccess: s.newUsedAccess(c, work)}
}

func (t *Terminal) caller() *Caller { return &t.seat.Load().Caller }

// firstSeat is the access of the terminal, which is that of whoever has the
// seat: signing out where it was opened does not end what another device took.
func (t *Terminal) firstSeat(first *Seat) *hostAccess {
	t.seat.Store(first)
	a := *first.hostAccess
	a.check = func(ctx context.Context) error {
		for {
			now := t.seat.Load()
			if err := now.check(ctx); t.seat.Load() == now {
				return err
			}
		}
	}
	a.used = func(ctx context.Context) {
		if now := t.seat.Load(); now.used != nil && !t.away.Load() {
			now.used(ctx)
		}
	}
	return &a
}

// keep makes t one that is listed as kept.
func (s *Service) keep(t *Terminal) {
	t.listed.Kept = true
	if t.Container != nil {
		t.listed.ContainerID, t.listed.Container = t.Container.ID, t.Container.Name
	}
	t.note = func(shell string, detachedAt time.Time) {
		var ms int64
		if !detachedAt.IsZero() {
			ms = detachedAt.UnixMilli()
		}
		ctx, cancel := context.WithTimeout(context.Background(), workDBTimeout)
		defer cancel()
		if err := s.db.HostWork().SetKept(ctx, t.WorkID, shell, t.caller().TokenID, ms); err != nil {
			log.L.Warn("host_work.kept_not_noted", "error", err.Error())
		}
	}
	t.noteTitle = func(title string) {
		ctx, cancel := context.WithTimeout(context.Background(), workDBTimeout)
		defer cancel()
		if err := s.db.HostWork().SetTitle(ctx, t.WorkID, title); err != nil {
			log.L.Warn("host_work.title_not_noted", "error", err.Error())
		}
	}
}

// mayOpen says whether c may open a terminal like this: one that goes on is
// for who signed in, up to maxKept.
func (s *Service) mayOpen(ctx context.Context, c *Call, keep bool) error {
	if !keep {
		if c.Caller.ForTerminals() {
			return Errorf(apierror.CodeForbidden, "a sign-in for terminals opens only those that go on: add keep=true")
		}
		return nil
	}
	if !c.Caller.KeepsTerminals() {
		return Errorf(apierror.CodeForbidden, "an access token cannot come back to a terminal, so it opens none with keep: leave keep out")
	}
	open, err := s.db.HostWork().Kept(ctx, storage.AllHosts(), c.Caller.UserID)
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "count open terminals", Err: err}
	}
	if len(open) >= maxKept {
		return Errorf(apierror.CodeConflict, "%d terminals are open, which is the most a user can have: end some with the x on their tab in the terminal panel, which also has those from other devices, or with platypus-cli terminal end", len(open))
	}
	return nil
}

// Taken: this sign-in has the terminal from now on.
func (t *Terminal) Taken(by *Seat) {
	was := t.seat.Swap(by)
	t.away.Store(false)
	if was.Caller.TokenID != by.Caller.TokenID || was.Caller.IP != by.Caller.IP {
		activity.Record(t.row("shell.attach"))
	}
}

// Left: nobody has it now, which is no use of a sign-in.
func (t *Terminal) Left() { t.away.Store(true) }

// NoteSeat writes since when nobody has it, for the lists; zero is not now.
func (t *Terminal) NoteSeat(detachedAt time.Time) {
	if t.note != nil {
		t.note(t.shell, detachedAt)
	}
}

// NoteTitle writes the title of the window, for the list.
func (t *Terminal) NoteTitle(title string) {
	if t.noteTitle != nil {
		t.noteTitle(title)
	}
}

// KeptRequest is about a kept terminal of the caller, on this replica; nil if
// there is none.
type KeptRequest struct {
	Project  string    `json:"-"`
	Terminal *Terminal `json:"-"`
}

func (r *KeptRequest) scope() Scope { return Scope{Project: r.Project} }

// KeptTerminal is a terminal of the caller that goes on without a browser.
type KeptTerminal struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	HostID    string `json:"host_id"`
	Host      string `json:"host"`
	// Shell is the one that started; empty for a moment before.
	Shell string `json:"shell"`
	// Title is what a program gave the window; absent without one.
	Title string `json:"title,omitempty"`
	// ContainerID and Container are absent for a shell on the host itself.
	ContainerID string `json:"container_id,omitempty"`
	Container   string `json:"container,omitempty"`
	HostUser    string `json:"host_user,omitempty"`
	StartedAtMs int64  `json:"started_at_ms"`
	// DetachedAtMs is since when no browser has it; absent while one does.
	DetachedAtMs int64 `json:"detached_at_ms,omitempty"`
	// Mine: this sign-in had it last, so the terminal ends when that does.
	Mine bool `json:"mine"`
}

// KeptTerminals are those of the caller, the oldest first.
type KeptTerminals struct {
	Terminals []KeptTerminal `json:"terminals"`
}

// KeptListRequest asks for the caller's own, in all projects.
type KeptListRequest struct{}

func (*KeptListRequest) scope() Scope { return Scope{AllProjects: true} }

func (s *Service) registerKeptTerminals() {
	// myTerminal checks the host and its user, once it is known which.
	s.AttachTerminal = define(s, Spec{
		Name: "attach_terminal", ForTerminals: true, Action: authz.HostsExec, Reach: ReachFiltered, HostUser: HostUserNoHost, SideEffect: Destructive,
		Audit: &AuditSpec{Category: storage.CategorySession, Action: "shell.attach", FailuresOnly: true},
	}, s.attachTerminal)
	s.CloseTerminal = define(s, Spec{
		Name: "close_terminal", ForTerminals: true, Action: authz.HostsExec, Reach: ReachFiltered, HostUser: HostUserNoHost, SideEffect: Destructive,
		Audit: &AuditSpec{Category: storage.CategorySession, Action: "shell.close", FailuresOnly: true},
	}, func(ctx context.Context, c *Call, req *KeptRequest) (*Done, error) {
		_, err := s.myTerminal(ctx, c, req)
		return &Done{}, err
	})
	s.ListTerminals = define(s, Spec{Name: "list_terminals", ForTerminals: true, Action: authz.Authenticated, Reach: ReachFiltered}, s.listTerminals)
}

// KeepsTerminals says whether c is a person who signed in: only they come back to
// their terminals. An access token has none, whoever's it is.
func (c *Caller) KeepsTerminals() bool { return c.Grant == nil && !c.Token }

// myTerminal lets the caller at a terminal that they opened, and says as whom
// they may work on its host now. All else is one answer: that there is a
// terminal is nobody else's business.
func (s *Service) myTerminal(ctx context.Context, c *Call, req *KeptRequest) (authz.HostUser, error) {
	t, none := req.Terminal, Errorf(apierror.CodeNotFound, "you have no such terminal open")
	if t == nil || !c.Caller.KeepsTerminals() || c.Caller.UserID != t.caller().UserID || t.Host.ProjectID != req.Project {
		return authz.HostUser{}, none
	}
	c.setTarget("agent", t.Host.AgentID, "")
	c.setMeta(storage.WorkTerminal, t.WorkID)
	as, err := s.mayStillUse(ctx, c.Caller, c.Spec.Action, t.Host)
	switch {
	case endReason(err) != "":
		return authz.HostUser{}, none
	case err != nil:
		return authz.HostUser{}, &Error{Kind: apierror.CodeInternal, Msg: "check access", Err: err}
	}
	return as, s.mayAct(ctx)
}

func (s *Service) attachTerminal(ctx context.Context, c *Call, req *KeptRequest) (*Seat, error) {
	as, err := s.myTerminal(ctx, c, req)
	if err != nil {
		return nil, err
	}
	if as != req.Terminal.as {
		return nil, fromAuthz(authz.OtherHostUser(as))
	}
	c.Host, c.As = req.Terminal.Host, as // as after open_terminal, for the seat
	return s.seat(c, ""), nil
}

// listTerminals leaves out those of projects where the caller may open none by now.
func (s *Service) listTerminals(ctx context.Context, c *Call, _ *KeptListRequest) (*KeptTerminals, error) {
	out := &KeptTerminals{Terminals: []KeptTerminal{}}
	if !c.Caller.KeepsTerminals() {
		return out, nil
	}
	may, err := s.authz.VisibleProjects(ctx, &c.Caller.Principal, authz.HostsExec)
	if err != nil {
		return nil, fromAuthz(err)
	}
	open, err := s.db.HostWork().Kept(ctx, c.visible(), c.Caller.UserID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list open terminals", Err: err}
	}
	for _, w := range open {
		if slices.Contains(may, w.ProjectID) {
			out.Terminals = append(out.Terminals, KeptTerminal{
				ID: w.ID, ProjectID: w.ProjectID, HostID: w.HostID, Host: w.Host, Shell: w.Shell, Title: w.Title, ContainerID: w.ContainerID, Container: w.Container,
				HostUser: w.HostUser, StartedAtMs: w.StartedAtMs, DetachedAtMs: w.DetachedAtMs, Mine: w.SignIn == c.Caller.TokenID,
			})
		}
	}
	return out, nil
}
