package operations

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Starting a task again: retryBulkTask picks the hosts, the retry of its kind
// (bulkKind) starts the new one.

// retryBulkTask repeats a finished task on some of its hosts, as a new
// task through the operation that made it, so the caller is authorized
// for every host, charged and recorded again.
func (s *Service) retryBulkTask(ctx context.Context, c *Call, req *RetryBulkTaskRequest) (*BulkTaskView, error) {
	t := c.Object.(*storage.BulkTask)
	c.setTarget("bulk_task", t.ID, t.Kind)
	states := req.States
	if len(states) == 0 {
		states = []string{storage.BulkFailed, storage.BulkOffline}
		if s.bulk.kinds[t.Kind].retryKnown {
			states = append(states, storage.BulkCancelled) // it goes on where it stopped
		}
	}
	if err := checkBulkStates(states, retryableBulkStates); err != nil {
		return nil, err
	}
	plugin := t.Kind == bulkKindPluginInstall || t.Kind == bulkKindPluginUpgrade
	if req.Confirm && (!plugin || req.Digest == "") {
		return nil, Errorf(apierror.CodeInvalidArgument, "confirm_scope_change is for plugin tasks and needs scope_digest")
	}
	if t.FinishedAt == 0 {
		return nil, Errorf(apierror.CodeConflict, "the task is still running")
	}
	if s.bulk.kinds[t.Kind].retry == nil {
		return nil, Errorf(apierror.CodeConflict, "it may be in another state now; start it again on the page of the host")
	}
	c.setMeta("kind", t.Kind)
	c.setMeta("states", states)
	if len(req.Codes) > 0 {
		c.setMeta("codes", req.Codes)
	}
	if req.Confirm {
		c.setMeta("scope_digest", req.Digest)
	}
	agents, err := s.bulkAgents(ctx, c.visible(), t, storage.BulkHostFilter{States: states, Codes: req.Codes}, req.ScopeApproval)
	if err != nil {
		return nil, err
	}
	c.setMeta("agents", len(agents))
	next, err := s.retryOnAgents(ctx, c.Caller, t, agents, req.ScopeApproval)
	if err != nil {
		return nil, err
	}
	c.setMeta("task_id", next.ID)
	return next, nil
}

func (s *Service) retryOnAgents(ctx context.Context, caller *Caller, t *storage.BulkTask, agents []string, approval ScopeApproval) (*BulkTaskView, error) {
	if approval.Confirm {
		return s.retryPluginTask(ctx, caller, t, agents, approval)
	}
	return s.bulk.kinds[t.Kind].retry(s, ctx, caller, t, agents)
}

func (s *Service) retryPluginAsBefore(ctx context.Context, caller *Caller, t *storage.BulkTask, agents []string) (*BulkTaskView, error) {
	return s.retryPluginTask(ctx, caller, t, agents, ScopeApproval{})
}

// bulkAgents lists the agents of f's hosts of t in reach that are still in its
// project; with an approval, only of those that wait for it.
func (s *Service) bulkAgents(ctx context.Context, reach storage.HostReach, t *storage.BulkTask, f storage.BulkHostFilter, a ScopeApproval) ([]string, error) {
	hosts, err := s.db.BulkTasks().Hosts(ctx, reach, t.ID, f)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read task", Err: err}
	}
	var agents []string
	for _, h := range hosts {
		if a.Confirm && !waitsForApproval(h, a.Digest) {
			continue
		}
		now, err := s.db.Hosts().GetByAgentID(ctx, h.AgentID)
		switch {
		case err != nil && !errors.Is(err, storage.ErrNotFound):
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "agent lookup", Err: err}
		case err == nil && now.ProjectID == t.ProjectID:
			agents = append(agents, h.AgentID)
		}
	}
	if len(agents) == 0 {
		return nil, Errorf(apierror.CodeConflict, "no host of this task in the project is one to retry")
	}
	return agents, nil
}

func (s *Service) retryBulkExec(ctx context.Context, caller *Caller, t *storage.BulkTask, agents []string) (*BulkTaskView, error) {
	var cmd execTask
	if t.Request == "" || json.Unmarshal([]byte(t.Request), &cmd) != nil {
		return nil, Errorf(apierror.CodeConflict, "the stored command cannot be read; send it again")
	}
	if len(cmd.EnvNames) > 0 {
		return nil, Errorf(apierror.CodeConflict, "the command had environment values, which are not kept; send it again")
	}
	res, err := s.BulkExec.Do(ctx, caller, &BulkExecRequest{
		Project: t.ProjectID, Agents: agents, MaxConcurrency: t.MaxConcurrency, Selector: t.Selector,
		Command: cmd.Command, Args: cmd.Args, Shell: cmd.Shell, Cwd: cmd.Cwd, TimeoutMs: cmd.TimeoutMs,
		BulkTaskOptions: BulkTaskOptions{Async: true, RetryOf: t.ID}, script: cmd.again(t),
	})
	if err != nil {
		return nil, err
	}
	return res.Task, nil
}

func (s *Service) retryUpgradeBatch(ctx context.Context, caller *Caller, t *storage.BulkTask, agents []string) (*BulkTaskView, error) {
	var target UpgradeTarget
	if t.Request == "" || json.Unmarshal([]byte(t.Request), &target) != nil {
		return nil, Errorf(apierror.CodeConflict, "the stored request cannot be read; send it again")
	}
	b, err := s.StartUpgradeBatch.Do(ctx, caller, &StartUpgradeBatchRequest{
		Project: t.ProjectID, AgentIDs: agents, TargetVersion: target.TargetVersion, Channel: target.Channel,
		MaxConcurrency: t.MaxConcurrency, Selector: t.Selector, RetryOf: t.ID,
	})
	if err != nil {
		return nil, err
	}
	// Its hosts are those that caller named.
	return s.bulkTaskNow(ctx, storage.AllHosts(), b.ID)
}
