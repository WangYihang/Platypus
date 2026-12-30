package operations

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	// scriptNewHostTick is how often new hosts are looked for.
	scriptNewHostTick = 10 * time.Second
	// newHostSettles is how long a new host may take to tell whether it is an
	// old one that was installed again.
	newHostSettles = 2 * time.Minute
)

// startOnNewHosts runs each script that is for new hosts on those that are
// online now; of a look-only one the task only says so. The one that is stored first has a host: neither a restart nor
// another server runs the script there twice.
func (s *Service) startOnNewHosts(ctx context.Context) error {
	scripts, err := s.db.Scripts().ForNewHosts(ctx, s.now())
	if err != nil {
		return err
	}
	var failed error
	for _, v := range scripts {
		agents, err := s.newHostsOf(ctx, v)
		if err == nil && len(agents) > 0 {
			err = s.runByItself(ctx, v, agents, s.now().UnixMilli())
		}
		failed = errors.Join(failed, err)
	}
	return failed
}

// newHostsOf are the agents of the hosts on which v is to run because they are
// new. One that may be an old host, installed again, waits until somebody
// decides (replace_host, approve_host).
func (s *Service) newHostsOf(ctx context.Context, v *storage.Script) ([]string, error) {
	now := s.now()
	hosts, err := s.db.Scripts().NewHosts(ctx, v, now)
	if err != nil {
		return nil, err
	}
	hosts = slices.DeleteFunc(hosts, func(h *storage.Host) bool {
		_, online := s.links.Get(h.AgentID)
		known := h.MachineID != "" && h.ConflictHostID == ""
		return !online || !runsOn(v.Interpreter, h.OS) || (!known && now.Sub(h.FirstSeenAt) < newHostSettles)
	})
	if err := s.dropClones(ctx, hosts, now); err != nil {
		return nil, err
	}
	if hosts, err = s.reachedBySaver(ctx, v, hosts); err != nil {
		return nil, err
	}
	var agents []string
	for _, h := range hosts {
		if h.ConflictHostID == "" && len(agents) < MaxBulkAgents {
			agents = append(agents, h.AgentID)
		}
	}
	return agents, nil
}

// reachedBySaver are those of hosts that who saved v last sees now. For somebody
// who may no longer run it they are all, so that the run is refused and v stops.
func (s *Service) reachedBySaver(ctx context.Context, v *storage.Script, hosts []*storage.Host) ([]*storage.Host, error) {
	if len(hosts) == 0 {
		return nil, nil
	}
	var no *authz.Denied
	caller, err := storedCaller(ctx, s.db, v.UpdatedBy, v.TokenID, OriginSchedule)
	if errors.As(err, &no) {
		return hosts, nil
	}
	if err != nil {
		return nil, err
	}
	may, err := s.accessInProject(ctx, caller, authz.HostsExec, v.ProjectID)
	if errors.As(err, &no) {
		return hosts, nil
	}
	if err != nil {
		return nil, err
	}
	seen, err := s.db.Hosts().Reached(ctx, may.Hosts, distinct(hosts, func(h *storage.Host) string { return h.ID })...)
	return slices.DeleteFunc(hosts, func(h *storage.Host) bool { return !seen[h.ID] }), err
}

// NewHostRunsRequest asks for the scripts that ran on a host because it was new.
type NewHostRunsRequest struct{ HostTarget }

func (r *NewHostRunsRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// NewHostRunView is the run of a script on a host because that was new.
type NewHostRunView struct {
	ScriptID   string `json:"script_id"`
	ScriptName string `json:"script_name"`
	// TaskID and Seq name its result: the host Seq of that bulk task.
	TaskID string `json:"task_id"`
	Seq    int    `json:"seq"`
	State  string `json:"state" enums:"queued,running,succeeded,failed,offline,cancelled,unknown"`
	Code   string `json:"code,omitempty"`
	// Waiting: nothing was sent to the host, and it is tried again.
	Waiting bool `json:"waiting,omitempty"`
	// SucceededLater: a later run of the script did succeed there.
	SucceededLater bool  `json:"succeeded_later,omitempty"`
	StartedAtMs    int64 `json:"started_at_ms"`
	FinishedAtMs   int64 `json:"finished_at_ms,omitempty"`
}

// NewHostRuns are the runs on a host because it was new, the first one first.
type NewHostRuns struct {
	Runs []NewHostRunView `json:"runs"`
}

func (s *Service) registerNewHostRuns() {
	s.NewHostRuns = define(s, Spec{Name: "new_host_runs", Action: authz.HostsExec, Reach: ReachHost, HostUser: HostUserNoHost}, s.newHostRuns)
}

func (s *Service) newHostRuns(ctx context.Context, c *Call, _ *NewHostRunsRequest) (*NewHostRuns, error) {
	runs, err := s.db.Scripts().RunsOnNewHost(ctx, c.Host.ID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list the runs on a new host", Err: err}
	}
	out := &NewHostRuns{Runs: make([]NewHostRunView, len(runs))}
	for i, r := range runs {
		out.Runs[i] = NewHostRunView{
			ScriptID: r.ScriptID, ScriptName: r.ScriptName, TaskID: r.TaskID, Seq: r.Seq, State: r.State, Code: r.Code,
			Waiting: r.Waiting, SucceededLater: r.SucceededLater, StartedAtMs: r.StartedAt, FinishedAtMs: r.FinishedAt,
		}
	}
	return out, nil
}
