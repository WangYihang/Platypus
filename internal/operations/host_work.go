package operations

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Who works on a host now (docs/design/working-together.md).

const (
	// workShownAfter keeps commands and downloads of a moment out.
	workShownAfter = 2 * time.Second
	workDBTimeout  = 10 * time.Second
	// uploadActiveFor is how long an upload in parts counts after a part.
	uploadActiveFor = 2 * time.Minute

	maxHostWork    = 500
	maxMCPHostWork = 100
)

// seeHostWork is what it takes to see who works on a host: the activity log
// says who opened a terminal there already.
const seeHostWork = authz.ActivityRead

// work is call c as work of this kind on its host. Of a signed URL it is of
// nobody: who has it is not known.
func (c *Call) work(kind string) *storage.HostWork {
	w := &storage.HostWork{ID: uuid.NewString(), ProjectID: c.Host.ProjectID, HostID: c.Host.ID, Kind: kind, HostUser: c.hostAs().Name()}
	if c.Caller.Grant == nil {
		w.UserID = c.Caller.UserID
	}
	return w
}

// noteWork lists w until ctx ends, if it has a kind and a user.
func (s *Service) noteWork(ctx context.Context, w *storage.HostWork) {
	if w.Kind == "" || w.UserID == "" {
		return
	}
	w.StartedAtMs = time.Now().UnixMilli()
	begin := func() {
		once, cancel := context.WithTimeout(ctx, workDBTimeout)
		defer cancel()
		if err := s.db.HostWork().Begin(once, w); err != nil && ctx.Err() == nil {
			log.L.WarnContext(ctx, "host_work.not_noted", "error", err.Error())
		}
	}
	atOnce := slices.Contains([]string{storage.WorkTerminal, storage.WorkSharedTerminal, storage.WorkDesktop, storage.WorkSharedDesktop}, w.Kind)
	if atOnce {
		begin() // before anybody has a link to it: this row is how it is found
	}
	go func() {
		if !atOnce {
			select {
			case <-ctx.Done():
				return
			case <-time.After(s.workAfter):
			}
			begin()
		}
		<-ctx.Done()
		s.endWork(context.WithoutCancel(ctx), w.ID)
	}()
}

// endWork goes on until the row is gone: nobody else deletes it while this
// server runs.
func (s *Service) endWork(ctx context.Context, id string) {
	for {
		once, cancel := context.WithTimeout(ctx, workDBTimeout)
		err := s.db.HostWork().End(once, id)
		cancel()
		if err == nil {
			return
		}
		log.L.WarnContext(ctx, "host_work.not_ended", "error", err.Error())
		time.Sleep(workDBTimeout)
	}
}

// HostWorkRequest asks who works on the hosts of a project, or on one.
type HostWorkRequest struct {
	HostTarget
}

func (r *HostWorkRequest) scope() Scope {
	if r.Host == "" && r.HostID == "" {
		return Scope{Project: r.Project}
	}
	return Scope{Host: &r.HostTarget}
}

// HostWorkItem is something that is done on a host now.
type HostWorkItem struct {
	// ID tells the entries apart.
	ID     string `json:"id"`
	HostID string `json:"host_id"`
	Kind   string `json:"kind" enums:"terminal,shared_terminal,desktop,shared_desktop,download,upload,command,ssh,tunnel,task" jsonschema:"terminal, shared_terminal (may type in the terminal of somebody else), desktop, shared_desktop, download, upload, command, ssh, tunnel or task."`
	UserID string `json:"user_id"`
	// Username is empty for a user that was deleted.
	Username string `json:"username"`
	Mine     bool   `json:"mine" jsonschema:"It is of the user you act for."`
	// HostUser is as whom it is done on the host; absent for the agent's user.
	HostUser string `json:"host_user,omitempty" jsonschema:"The user of the host as whom it is done, if a role names one."`
	// Automatic: a schedule or a new host began the task, not a person. The user
	// is then the one who set it up.
	Automatic bool `json:"automatic" jsonschema:"A schedule or a new host began the task, not a person."`
	// TaskKind is what a task does.
	TaskKind string `json:"task_kind,omitempty" enums:"exec,connect_check,agent_upgrade,plugin_install,plugin_upgrade,package_check,package_install,ssh_key_add,ssh_key_remove,ssh_key_restore,file_send,file_restore,file_delete,file_trash,host_report,security_scan,config_audit,inventory_read,service_action,container_action"`
	// TaskID is there only for who may open the task.
	TaskID      string `json:"task_id,omitempty"`
	StartedAtMs int64  `json:"started_at_ms" jsonschema:"Unix milliseconds."`
	// DetachedAtMs is since when a terminal goes on without a browser; absent
	// while one shows it.
	DetachedAtMs int64 `json:"detached_at_ms,omitempty" jsonschema:"Since when no browser shows the terminal, which goes on; Unix milliseconds."`
}

// HostWorkList is who works on the hosts now, the longest first.
type HostWorkList struct {
	Work []HostWorkItem `json:"work"`
	// Truncated: there is more than the list has.
	Truncated bool `json:"truncated" jsonschema:"There is more than the list has: ask for one host."`
}

func (s *Service) registerHostWork() {
	s.ListHostWork = define(s, Spec{Name: "list_host_work", Action: seeHostWork, Reach: ReachFiltered, Audit: &AuditSpec{
		Category: storage.CategorySession, Action: "host.work", Reads: true,
	}}, s.listHostWork)
}

func (s *Service) listHostWork(ctx context.Context, c *Call, _ *HostWorkRequest) (*HostWorkList, error) {
	limit, hostID := maxHostWork, ""
	if c.Caller.Origin.bounded() {
		limit = maxMCPHostWork
	}
	if c.Host != nil {
		hostID = c.Host.ID
	}
	found, err := s.db.HostWork().List(ctx, c.visible(), c.Resource.ProjectID, hostID, time.Now().Add(-uploadActiveFor), limit+1)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list who works on a host", Err: err}
	}
	out := &HostWorkList{Work: make([]HostWorkItem, min(len(found), limit)), Truncated: len(found) > limit}
	opens := map[string]bool{} // the kinds of tasks the caller may open
	for i := range out.Work {
		w := found[i]
		out.Work[i] = HostWorkItem{
			ID: w.ID, HostID: w.HostID, Kind: w.Kind, UserID: w.UserID, Username: w.Username, HostUser: w.HostUser, Mine: w.UserID == c.Caller.UserID && !w.Automatic,
			Automatic: w.Automatic, TaskKind: w.TaskKind, StartedAtMs: w.StartedAtMs, DetachedAtMs: w.DetachedAtMs,
		}
		if w.TaskID == "" {
			continue
		}
		open, asked := opens[w.TaskKind]
		if !asked {
			kinds, err := s.visibleBulkKinds(ctx, c, []string{w.TaskKind})
			if err != nil {
				return nil, err
			}
			open = len(kinds) > 0
			opens[w.TaskKind] = open
		}
		if open {
			out.Work[i].TaskID = w.TaskID
		}
	}
	return out, nil
}
