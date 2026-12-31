package operations

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/resumable"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Followed tasks: what a person started and the server does itself, not the
// runner of bulk tasks. A scan or an audit is a task from its start, a reading
// or an action once it takes longer than followAfter or nobody waits for its
// answer. What a schedule or the server starts is none.
const (
	taskKindSecurityScan    = "security_scan"
	taskKindConfigAudit     = "config_audit"
	taskKindInventoryRead   = "inventory_read"
	taskKindServiceAction   = "service_action"
	taskKindContainerAction = "container_action"
)

// maxDetached is how many readings and actions go on at a time, on one server,
// and maxDetachedReads how many of them are readings (newDetached). A reading
// that finds no place waits as a task (waiting_reads.go).
const (
	maxDetached      = 500
	maxDetachedReads = 400
)

func scanTaskKind() bulkKind {
	return bulkKind{action: authz.HostsScan, retry: (*Service).retryScan, cancel: (*Service).cancelJobOf}
}

// followed is what goes on hosts and may become a task.
type followed struct {
	kind string
	// title is what it is done to: the reading, or the action and its target.
	title string
	hosts []*storage.Host
	limit time.Duration
}

// followedEnd says how it ended: for all hosts, or for those that failed.
type followedEnd struct {
	err   error
	hosts map[string]error // by host id
}

func (e *followedEnd) outcome(kind string, h *storage.BulkTaskHost) bulkOutcome {
	err := e.err
	if err == nil {
		err = e.hosts[h.HostID]
	}
	if err == nil {
		return bulkOutcome{state: storage.BulkSucceeded}
	}
	own, _ := errors.AsType[*Error](err)
	lost := errors.Is(err, context.DeadlineExceeded) || own != nil && (own.Kind == apierror.CodeTimeout || own.Kind == apierror.CodeUpstream && own.Err != nil)
	if out := callFailed(h.AgentID, err); out.state != storage.BulkUnknown || lost && kind != taskKindInventoryRead {
		if errors.Is(err, errStillWorking) {
			out.code = bulkCodeStillWorking
		}
		return out
	}
	return bulkOutcome{state: storage.BulkFailed, err: err.Error()}
}

type retryKey struct{}

// retryAs in a context makes what follow gets a task at once.
type retryAs struct{ id, of string }

// follow has f become a task if end is not called soon. A server that stops
// waits for the end as long as it does for others.
func (s *Service) follow(ctx context.Context, c *Call, f followed) (end func(followedEnd), err error) {
	if !s.follows {
		return func(followedEnd) {}, nil
	}
	again, isRetry := ctx.Value(retryKey{}).(retryAs)
	t := &storage.BulkTask{
		ID: uuid.NewString(), ProjectID: f.hosts[0].ProjectID, Kind: f.kind, Title: TruncateForAudit(f.title, 256), MaxConcurrency: len(f.hosts),
		CreatedBy: c.Caller.UserID, TokenID: c.Caller.accessToken(), HostUser: c.hostAs().Name(), CreatedAt: time.Now().UnixMilli(),
	}
	hosts := taskHosts(f.hosts)
	for _, h := range hosts {
		h.Runner, h.DeadlineAt = s.bulk.Runner, time.Now().Add(f.limit+bulkSettleGrace).UnixMilli()
	}
	store := func() error {
		once, cancel := context.WithTimeout(context.WithoutCancel(ctx), bulkDBTimeout)
		defer cancel()
		err := s.db.BulkTasks().Follow(once, t, hosts)
		if err == nil {
			s.bulk.changed(t)
		}
		return err
	}
	if isRetry {
		t.ID, t.RetryOf = again.id, again.of
		if err := store(); err != nil {
			return nil, err
		}
	}
	tracked, wait := s.bulk.Drain.Track(), s.readWait
	ended := make(chan followedEnd, 1)
	go func() {
		defer tracked()
		if !isRetry {
			if endsSoon(ctx, ended, wait) {
				return
			}
			if err := store(); err != nil {
				log.L.WarnContext(ctx, "followed_task.not_stored", "kind", f.kind, "error", err.Error())
				return
			}
		}
		how := <-ended
		s.bulk.ended(context.WithoutCancel(ctx), t, hosts, how)
	}()
	return func(how followedEnd) { ended <- how }, nil
}

func (b *BulkTasks) ended(ctx context.Context, t *storage.BulkTask, hosts []*storage.BulkTaskHost, how followedEnd) {
	for _, h := range hosts {
		out := how.outcome(t.Kind, h)
		h.State, h.Code, h.Error = out.state, out.code, out.err
		b.settle(ctx, t, h)
	}
}

// endsSoon is whether it ends within wait and before ctx.
func endsSoon(ctx context.Context, ended <-chan followedEnd, wait time.Duration) bool {
	select {
	case <-ended:
		return true
	case <-ctx.Done():
	case <-time.After(wait):
	}
	return len(ended) > 0 // just now
}

func jobOf(h *storage.BulkTaskHost) *storage.FollowedJob {
	var j storage.FollowedJob
	if h.Result == "" || json.Unmarshal([]byte(h.Result), &j) != nil {
		return nil
	}
	return &j
}

// scanTask is the task of a scan that c starts, or nil for one of a schedule.
// What is asked for is in the job: a task would have to seal it, and a scan
// also runs on a server without a KEK.
func scanTask(ctx context.Context, c *Call, req *resumable.StartRequest) *storage.BulkTask {
	kind := map[string]string{resumable.SecurityScanMethod: taskKindSecurityScan, resumable.ConfigAuditMethod: taskKindConfigAudit}[req.Method]
	if _, system := systemPluginRule(req.PluginID, req.Method); kind == "" || !system || req.ScheduleID != "" {
		return nil
	}
	again, _ := ctx.Value(retryKey{}).(retryAs)
	return &storage.BulkTask{RetryOf: again.of, Kind: kind, TokenID: c.Caller.accessToken(), HostUser: c.hostAs().Name()}
}

// JobChanged tells who looks at the task of a job that it changed.
func (b *BulkTasks) JobChanged(projectID, jobID, method string) {
	switch method {
	case resumable.SecurityScanMethod, resumable.ConfigAuditMethod:
		b.changed(&storage.BulkTask{ID: jobID, ProjectID: projectID, Kind: method})
	}
}

func (s *Service) cancelJobOf(ctx context.Context, t *storage.BulkTask, _ string) error {
	runner, err := s.needRunner()
	if err != nil {
		return err
	}
	_, err = runner.Cancel(ctx, t.ID)
	return err
}

func (s *Service) retryScan(ctx context.Context, caller *Caller, t *storage.BulkTask, agents []string) (*BulkTaskView, error) {
	host := HostTarget{Project: t.ProjectID, AgentID: agents[0]}
	before, err := s.db.ResumableJobs().Get(ctx, t.ID)
	if err != nil {
		return nil, Errorf(apierror.CodeConflict, "what was scanned is no longer known; start it again on the page of the host")
	}
	asked := []byte(before.RequestJSON)
	ctx = context.WithValue(ctx, retryKey{}, retryAs{of: t.ID})
	var job *ResumableJob
	if t.Kind == taskKindSecurityScan {
		var what struct {
			CheckIDs   []string `json:"check_ids"`
			Categories []string `json:"categories"`
		}
		_ = json.Unmarshal(asked, &what)
		job, err = s.SecurityScan.Do(ctx, caller, &SecurityScanRequest{HostTarget: host, CheckIDs: what.CheckIDs, Categories: what.Categories})
	} else {
		var what struct {
			AuditorIDs []string `json:"auditor_ids"`
			Categories []string `json:"categories"`
		}
		_ = json.Unmarshal(asked, &what)
		job, err = s.ConfigAudit.Do(ctx, caller, &ConfigAuditRequest{HostTarget: host, AuditorIDs: what.AuditorIDs, Categories: what.Categories})
	}
	if err != nil {
		return nil, err
	}
	return s.bulkTaskNow(ctx, storage.AllHosts(), job.Job.ID)
}

// retryRead reads the same again, as a task at once.
func (s *Service) retryRead(ctx context.Context, caller *Caller, t *storage.BulkTask, agents []string) (*BulkTaskView, error) {
	read := s.readAgain[t.Title]
	if read == nil {
		return nil, Errorf(apierror.CodeConflict, "this server cannot read %q", t.Title)
	}
	id := uuid.NewString()
	err := read(context.WithValue(ctx, retryKey{}, retryAs{id: id, of: t.ID}), caller, HostTarget{Project: t.ProjectID, AgentID: agents[0]})
	if view, unknown := s.bulkTaskNow(ctx, storage.AllHosts(), id); unknown == nil {
		return view, nil // Whether it failed is in the task.
	}
	if on, ok := errors.AsType[*StillReading](err); ok && on.WaitingTaskID != "" {
		return s.bulkTaskNow(ctx, storage.AllHosts(), on.WaitingTaskID)
	} else if ok || err == nil {
		err = Errorf(apierror.CodeConflict, "it is being read already")
	}
	return nil, err
}

// readerOf is op without its answer, which the task does not need.
func readerOf[R any](op *Op[RefreshRequest, R]) func(context.Context, *Caller, HostTarget) error {
	return func(ctx context.Context, caller *Caller, host HostTarget) error {
		_, err := op.Do(ctx, caller, &RefreshRequest{HostTarget: host})
		return err
	}
}

func (s *Service) registerReadAgain() {
	s.readAgain = map[string]func(context.Context, *Caller, HostTarget) error{
		storage.InventoryKindEnv:             readerOf(s.RefreshHostEnvironment),
		storage.InventoryKindHistory:         readerOf(s.RefreshCommandHistory),
		storage.InventoryKindSSHAudit:        readerOf(s.RefreshHostSSHAudit),
		storage.InventoryKindAuthEvents:      readerOf(s.RefreshAuthEvents),
		storage.InventoryKindAutostart:       readerOf(s.RefreshHostAutostart),
		storage.InventoryKindCredentialFiles: readerOf(s.RefreshHostCredentialFiles),
		storage.InventoryKindNetworkSecurity: readerOf(s.RefreshHostNetworkSecurity),
		storage.InventoryKindServices:        readerOf(s.RefreshHostServices),
		storage.InventoryKindBackups:         readerOf(s.RefreshHostBackups),
		storage.InventoryKindHardware:        readerOf(s.RefreshHostHardware),
		storage.InventoryKindPackageAudit:    readerOf(s.RefreshHostPackageAudit),
		inventory.ReadPackageFiles:           readerOf(s.CheckHostPackageFiles),
		storage.InventoryKindDeveloperTools:  readerOf(s.RefreshHostDeveloperTools),
		storage.InventoryKindGitRepositories: readerOf(s.RefreshHostGitRepositories),
		storage.InventoryKindFileIntegrity:   readerOf(s.RefreshHostFileIntegrity),
		storage.InventoryKindNeighbours:      readerOf(s.RefreshHostNeighbours),
		storage.InventoryKindVulnerabilities: readerOf(s.RefreshHostVulnerabilities),
		storage.InventoryKindContainers: func(ctx context.Context, caller *Caller, host HostTarget) error {
			_, err := s.RefreshHostContainers.Do(ctx, caller, &ContainersRefreshRequest{HostTarget: host})
			return err
		},
	}
}
