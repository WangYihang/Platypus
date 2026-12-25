package operations

import (
	"context"
	"time"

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

// noteWork lists call c as work of this kind on its host until ctx ends.
func (s *Service) noteWork(ctx context.Context, c *Call, kind, id string) {
	// Who has a signed URL is not known.
	if kind == "" || c.Caller.Grant != nil || c.Caller.UserID == "" {
		return
	}
	w := &storage.HostWork{
		ID: id, ProjectID: c.Host.ProjectID, HostID: c.Host.ID, UserID: c.Caller.UserID,
		Kind: kind, StartedAtMs: time.Now().UnixMilli(),
	}
	begin := func() {
		once, cancel := context.WithTimeout(ctx, workDBTimeout)
		defer cancel()
		if err := s.db.HostWork().Begin(once, w); err != nil && ctx.Err() == nil {
			log.L.WarnContext(ctx, "host_work.not_noted", "error", err.Error())
		}
	}
	atOnce := kind == storage.WorkTerminal || kind == storage.WorkSharedTerminal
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
	Kind   string `json:"kind" enums:"terminal,shared_terminal,desktop,download,upload,command,tunnel,task" jsonschema:"terminal, shared_terminal (may type in the terminal of somebody else), desktop, download, upload, command, tunnel or task."`
	UserID string `json:"user_id"`
	// Username is empty for a user that was deleted.
	Username string `json:"username"`
	Mine     bool   `json:"mine" jsonschema:"It is of the user you act for."`
	// Automatic: a schedule or a new host began the task, not a person. The user
	// is then the one who set it up.
	Automatic bool `json:"automatic" jsonschema:"A schedule or a new host began the task, not a person."`
	// TaskKind is what a task does.
	TaskKind string `json:"task_kind,omitempty" enums:"exec,connect_check,agent_upgrade,plugin_install,plugin_upgrade,package_check,package_install,ssh_key_add,ssh_key_remove,ssh_key_restore"`
	// TaskID is there only for who may open the task.
	TaskID      string `json:"task_id,omitempty"`
	StartedAtMs int64  `json:"started_at_ms" jsonschema:"Unix milliseconds."`
}

// HostWorkList is who works on the hosts now, the longest first.
type HostWorkList struct {
	Work []HostWorkItem `json:"work"`
	// Truncated: there is more than the list has.
	Truncated bool `json:"truncated" jsonschema:"There is more than the list has: ask for one host."`
}

func (s *Service) registerHostWork() {
	s.ListHostWork = define(s, Spec{Name: "list_host_work", Action: seeHostWork, Audit: &AuditSpec{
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
	found, err := s.db.HostWork().List(ctx, c.Resource.ProjectID, hostID, time.Now().Add(-uploadActiveFor), limit+1)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list who works on a host", Err: err}
	}
	out := &HostWorkList{Work: make([]HostWorkItem, min(len(found), limit)), Truncated: len(found) > limit}
	opens := map[string]bool{} // the kinds of tasks the caller may open
	for i := range out.Work {
		w := found[i]
		out.Work[i] = HostWorkItem{
			ID: w.ID, HostID: w.HostID, Kind: w.Kind, UserID: w.UserID, Username: w.Username, Mine: w.UserID == c.Caller.UserID && !w.Automatic,
			Automatic: w.Automatic, TaskKind: w.TaskKind, StartedAtMs: w.StartedAtMs,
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
