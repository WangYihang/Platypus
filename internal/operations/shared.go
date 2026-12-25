package operations

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Terminals and desktops that are open now, for others than who opened them
// (docs/design/share-terminal.md). Who is there and who types is known to
// internal/share; here is who may.

// SharedRequest names a terminal or desktop that is open now, by the ID of its work.
type SharedRequest struct {
	Project, ID string
	// Uninvited: also if it is not shared.
	Uninvited bool
}

func (r *SharedRequest) scope() Scope { return Scope{Project: r.Project} }

// SharedOwnerRequest is a SharedRequest of who opened the terminal.
type SharedOwnerRequest struct{ ID string }

func (r *SharedOwnerRequest) scope() Scope {
	return Scope{Personal: &ObjectRef{Kind: PersonalTerminal, ID: r.ID}}
}

func (s *Service) registerShared() {
	s.LookOn = define(s, Spec{
		Name: "look_on_terminal", Action: authz.HostsRead, Reach: ReachFiltered, HostUser: HostUserNoHost,
		Audit: &AuditSpec{Category: storage.CategorySession, Action: "shell.join", FailuresOnly: true},
	}, s.lookOn)
	// The terminal itself is checked while it is open.
	s.ShareTerminal = define(s, Spec{Name: "share_terminal", Action: authz.Authenticated, Reach: ReachNoHosts, HostUser: HostUserNoHost},
		func(context.Context, *Call, *SharedOwnerRequest) (*Done, error) { return &Done{}, nil })
	s.EndTerminal = define(s, Spec{
		Name: "end_terminal", Action: authz.ProjectsSettings, Reach: ReachRefused, HostUser: HostUserNoHost, SideEffect: Destructive,
		Audit: &AuditSpec{Category: storage.CategorySession, Action: "shell.end_by_other"},
	}, s.endTerminal)
}

// ReplicaOfTerminal is the replica that holds a terminal, or "" without one. It
// asks for no permission: the replica does.
func (s *Service) ReplicaOfTerminal(ctx context.Context, id string) string {
	w, err := s.db.HostWork().Get(ctx, storage.AllHosts(), id)
	if err != nil {
		return ""
	}
	return w.ReplicaID
}

// sharedTerminal finds a terminal, whose host becomes the target of the call.
func (s *Service) sharedTerminal(ctx context.Context, c *Call, req *SharedRequest) (*storage.HostWork, *storage.Host, error) {
	w, err := s.db.HostWork().Get(ctx, c.visible(), req.ID)
	if err == nil && (w.ProjectID != req.Project || w.Kind != storage.WorkTerminal && w.Kind != storage.WorkDesktop) {
		err = storage.ErrNotFound
	}
	if err != nil {
		return nil, nil, lookupError(err, PersonalTerminal, "get terminal")
	}
	host, err := s.db.Hosts().GetByID(ctx, w.HostID)
	if err != nil {
		return nil, nil, lookupError(err, PersonalTerminal, "get host")
	}
	if seen, err := s.db.Hosts().Reached(ctx, c.visible(), host.ID); err != nil || !seen[host.ID] {
		return nil, nil, lookupError(cmp.Or(err, storage.ErrNotFound), PersonalTerminal, "get host")
	}
	c.setTarget("agent", host.AgentID, "")
	c.setMeta(w.Kind, w.ID)
	c.setMeta("opened_by", w.UserID)
	if w.Kind == storage.WorkDesktop {
		c.setAction(desktopRow(c.Spec.Audit.Action))
	}
	return w, host, nil
}

func (s *Service) endTerminal(ctx context.Context, c *Call, req *SharedRequest) (*Done, error) {
	_, _, err := s.sharedTerminal(ctx, c, req)
	return &Done{}, err
}

// desktopRow is the action of a desktop that has this name for a terminal.
func desktopRow(action string) string { return "desktop." + strings.TrimPrefix(action, "shell.") }

// Viewer is an authorized guest in the terminal of somebody else.
type Viewer struct {
	s      *Service
	caller Caller
	host   *storage.Host
	work   *storage.HostWork
	since  time.Time
	barred bool
	*hostAccess
}

func (s *Service) lookOn(ctx context.Context, c *Call, req *SharedRequest) (*Viewer, error) {
	needs := []authz.Action{authz.HostsRead, authz.RecordingsRead}
	if req.Uninvited {
		needs = append(needs, authz.ProjectsSettings)
	}
	for _, a := range needs[1:] { // before the lookup, which then tells nothing
		if err := s.mayInProject(ctx, c.Caller, a, req.Project); err != nil {
			return nil, fromAuthz(err)
		}
	}
	w, host, err := s.sharedTerminal(ctx, c, req)
	if err != nil {
		return nil, err
	}
	v := &Viewer{s: s, caller: *c.Caller, host: host, work: w, since: time.Now()}
	v.hostAccess = &hostAccess{every: s.recheckEvery(), check: func(ctx context.Context) error {
		for _, a := range needs {
			if _, err := s.mayStillUse(ctx, &v.caller, a, host); err != nil {
				return err
			}
		}
		return nil
	}}
	err = v.checkOnce(ctx)
	if _, denied := errors.AsType[*authz.Denied](err); denied { // on this host
		return nil, Errorf(apierror.CodeNotFound, "%s not found", PersonalTerminal)
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "check access", Err: err}
	}
	as, err := s.mayStillUse(ctx, &v.caller, v.toType(), host)
	v.barred = err == nil && !mayTypeAs(as, w)
	return v, nil
}

// toType is what somebody needs to type there.
func (v *Viewer) toType() authz.Action {
	if v.work.Kind == storage.WorkDesktop {
		return authz.DesktopsOpen
	}
	return authz.HostsExec
}

// mayTypeAs is whether somebody who works on hosts as this user may type into
// w. It has the rights of its own user, whoever types.
func mayTypeAs(as authz.HostUser, w *storage.HostWork) bool {
	return as.Name() == "" || as.Name() == w.HostUser
}

// Barred: the terminal runs as another user of the host than the role of the
// guest names, so there is no use in asking to type.
func (v *Viewer) Barred() bool { return v.barred }

// Name is the user name of the guest.
func (v *Viewer) Name() string { return v.caller.Username }

func (v *Viewer) row(action string, meta map[string]any) activity.Input {
	meta[v.work.Kind], meta["opened_by"] = v.work.ID, v.work.UserID
	if v.work.Kind == storage.WorkDesktop {
		action = desktopRow(action)
	}
	return sessionRow(v.host, &v.caller, action, meta)
}

// Joined and Left write that the guest looks on, and no longer does.
func (v *Viewer) Joined(uninvited bool) {
	activity.Record(v.row("shell.join", map[string]any{"uninvited": uninvited}))
}

func (v *Viewer) Left() {
	in := v.row("shell.leave", map[string]any{})
	dur := time.Since(v.since).Milliseconds()
	in.DurationMs = &dur
	activity.Record(in)
}

// BeginTyping asks whether the guest may type now, for which the owner agreed.
// The context ends when they no longer may.
func (v *Viewer) BeginTyping() (context.Context, func(), error) {
	ctx, cancel := context.WithTimeout(context.Background(), accessRecheckTimeout)
	defer cancel()
	access, err := v.typing(ctx)
	in := v.row("shell.typing_begin", map[string]any{"allowed_by": v.work.UserID})
	if err != nil {
		in.Outcome, in.Error = storage.OutcomeDenied, err.Error()
		activity.Record(in)
		return nil, nil, err
	}
	activity.Record(in)
	may, stop := access.WatchAccess(context.Background())
	return may, stop, nil
}

func (v *Viewer) typing(ctx context.Context) (*hostAccess, error) {
	action, kind, rule := v.toType(), storage.WorkSharedTerminal, HostUserRuns
	if v.work.Kind == storage.WorkDesktop {
		kind, rule = storage.WorkSharedDesktop, HostUserRefused
		if err := scopeWritten(&v.caller.Principal, action); err != nil {
			return nil, err
		}
	}
	as, err := v.s.mayStillUse(ctx, &v.caller, action, v.host)
	if err != nil {
		return nil, err
	}
	if !mayTypeAs(as, v.work) {
		return nil, authz.NotAsHostUser(as)
	}
	c := &Call{Spec: &Spec{Action: action, HostUser: rule}, Caller: &v.caller, Host: v.host, As: as, Resource: authz.Resource{
		ProjectID: v.host.ProjectID, Hosts: []authz.Host{{ID: v.host.ID, ProjectID: v.host.ProjectID, AgentID: v.host.AgentID}},
	}}
	access := v.s.newHostAccess(c, kind)
	access.listed.HostUser = v.work.HostUser // the shell has one user, whoever types
	return access, v.s.mayAct(v.s.checkWrites(ctx, c))
}

// TypingEnded writes how much the guest typed, and why they no longer may.
func (v *Viewer) TypingEnded(took time.Duration, bytes int64, why string) {
	in := v.row("shell.typing_end", map[string]any{"bytes": bytes, "why": why})
	dur := took.Milliseconds()
	in.DurationMs = &dur
	activity.Record(in)
}

// EndedBy is the cause that ends a terminal or desktop which name ended.
func EndedBy(name string) error { return &accessEnd{endedByOther + name} }

// endedByOther begins the reason of a terminal that somebody else ended; their
// name follows.
const endedByOther = "ended_by:"
