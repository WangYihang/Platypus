package operations

import (
	"context"
	"slices"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

// RestoreBulkTaskRequest puts back the files that a task replaced.
type RestoreBulkTaskRequest struct {
	BulkTaskRequest
	// Agents, when given, are the only hosts of the task to restore.
	Agents  []string
	RetryOf string
}

func (s *Service) registerBulkRestore() {
	// The interceptor asks for the permission of the task's kind.
	s.RestoreBulkTask = define(s, Spec{
		Name: "bulk_task_restore", Action: authz.HostsRead, Reach: ReachFiltered, SideEffect: Destructive, RateLimited: true,
		Audit: &AuditSpec{Category: storage.CategoryCommand, Action: "bulk_task.restore", Target: TargetProject},
	}, s.restoreBulkTask)
}

func (s *Service) restoreBulkTask(ctx context.Context, c *Call, req *RestoreBulkTaskRequest) (*BulkTaskView, error) {
	of := c.Object.(*storage.BulkTask)
	c.setTarget("bulk_task", of.ID, of.Kind)
	restore := s.restoreSSHKeys
	switch of.Kind {
	case bulkKindSSHKeyAdd, bulkKindSSHKeyRemove:
	case bulkKindFileSend:
		restore = s.restoreFiles
	default:
		return nil, Errorf(apierror.CodeInvalidArgument, "a task of this kind keeps no old files")
	}
	if of.FinishedAt == 0 {
		return nil, Errorf(apierror.CodeConflict, "the task is still running")
	}
	return restore(ctx, c, of, req)
}

// hostsToRestore are the hosts of a task that have a copy to go back to.
func (s *Service) hostsToRestore(ctx context.Context, reach storage.HostReach, of *storage.BulkTask, agents []string, has func(*storage.BulkTaskHost) bool) ([]*storage.BulkTaskHost, error) {
	rows, err := s.db.BulkTasks().Hosts(ctx, reach, of.ID, storage.BulkHostFilter{})
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read bulk task", Err: err}
	}
	var hosts []*storage.BulkTaskHost
	for _, h := range rows {
		if has(h) && (agents == nil || slices.Contains(agents, h.AgentID)) {
			hosts = append(hosts, &storage.BulkTaskHost{HostID: h.HostID, AgentID: h.AgentID, Hostname: h.Hostname})
		}
	}
	if len(hosts) == 0 {
		return nil, Errorf(apierror.CodeConflict, "the task replaced no file, so there is none to restore")
	}
	return hosts, nil
}
