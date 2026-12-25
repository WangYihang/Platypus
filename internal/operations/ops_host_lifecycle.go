package operations

import (
	"cmp"
	"context"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/resumable"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Host lifecycle: the approval queue, approve and reject, archive and
// restore. Whether the caller may decide is authz's (hosts:manage);
// the state rules (archiving an archived host is a no-op) are the
// operations'.

// HostJobCanceller cancels a host's background jobs. The resumable
// runner implements it; archive_host calls it so a paused job does not
// wait forever for an agent that will not return under that host.
type HostJobCanceller interface {
	CancelForHost(ctx context.Context, hostID, reason string) (int, error)
}

// ProjectRequest names a project.
type ProjectRequest struct {
	Project string `json:"project"`
}

func (r *ProjectRequest) scope() Scope { return Scope{Project: r.Project} }

// HostRows is a list of host rows; NextCursor, for a paged list, is
// the cursor of the next page ("" on the last).
type HostRows struct {
	Hosts      []*storage.Host `json:"hosts"`
	NextCursor string          `json:"next_cursor,omitempty"`
}

// ListArchivedHostsRequest asks for one page of a project's archived
// hosts.
type ListArchivedHostsRequest struct {
	Project string `json:"project"`
	ListPage
}

func (r *ListArchivedHostsRequest) scope() Scope { return Scope{Project: r.Project} }

// Count is a number.
type Count struct {
	N int `json:"count"`
}

// HostDecisionRequest names one host of a project and an optional
// free-form reason recorded with the decision.
type HostDecisionRequest struct {
	HostTarget
	Reason string `json:"reason,omitempty"`
}

func (r *HostDecisionRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

func hostAudit(action string) *AuditSpec {
	return &AuditSpec{Category: storage.CategoryAdmin, Action: action, Target: TargetHost}
}

func (s *Service) registerHostLifecycle() {
	s.ListPendingHosts = define(s, Spec{Name: "list_pending_hosts", Action: authz.HostsRead, Reach: ReachFiltered}, s.listPendingHosts)
	s.CountPendingHosts = define(s, Spec{Name: "count_pending_hosts", Action: authz.HostsRead, Reach: ReachFiltered}, s.countPendingHosts)
	s.ListArchivedHosts = define(s, Spec{Name: "list_archived_hosts", Action: authz.HostsRead, Reach: ReachFiltered}, s.listArchivedHosts)
	s.ApproveHost = define(s, Spec{
		Name: "approve_host", Action: authz.HostsManage, Reach: ReachHost, SideEffect: Additive, Audit: hostAudit("host.approve"),
	}, s.approveHost)
	s.RejectHost = define(s, Spec{
		Name: "reject_host", Action: authz.HostsManage, Reach: ReachHost, SideEffect: Destructive, Audit: hostAudit("host.reject"),
	}, s.rejectHost)
	s.ArchiveHost = define(s, Spec{
		Name: "archive_host", Action: authz.HostsManage, Reach: ReachHost, SideEffect: Destructive, Audit: hostAudit("host.archive"),
	}, s.archiveHost)
	s.RestoreHost = define(s, Spec{
		Name: "restore_host", Action: authz.HostsManage, Reach: ReachHost, SideEffect: Additive, Audit: hostAudit("host.restore"),
	}, s.restoreHost)
}

func (s *Service) listPendingHosts(ctx context.Context, c *Call, req *ProjectRequest) (*HostRows, error) {
	hosts, err := s.db.Hosts().ListPendingByProject(ctx, c.visible(), req.Project)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list pending approvals", Err: err}
	}
	if err := cmp.Or(s.dropClones(ctx, hosts, time.Now()), s.hideConflicts(ctx, c.visible(), hosts)); err != nil {
		return nil, err
	}
	return &HostRows{Hosts: hosts}, nil
}

func (s *Service) countPendingHosts(ctx context.Context, c *Call, req *ProjectRequest) (*Count, error) {
	n, err := s.db.Hosts().CountPendingByProject(ctx, c.visible(), req.Project)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "count pending approvals", Err: err}
	}
	return &Count{N: n}, nil
}

func (s *Service) listArchivedHosts(ctx context.Context, c *Call, req *ListArchivedHostsRequest) (*HostRows, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	hosts, next, err := s.db.Hosts().ListArchivedByProject(ctx, c.visible(), req.Project, page)
	if err != nil {
		log.Warn("hosts: list archived %s: %v", req.Project, err)
		return nil, listError("list archived hosts", err)
	}
	if err := s.hideConflicts(ctx, c.visible(), hosts); err != nil {
		return nil, err
	}
	return &HostRows{Hosts: hosts, NextCursor: next}, nil
}

// decide applies one approval decision with the caller as decider.
func (s *Service) decide(ctx context.Context, c *Call, req *HostDecisionRequest, verb string,
	apply func(ctx context.Context, id, by, reason string, at time.Time) error,
) error {
	c.setMeta("reason", req.Reason)
	err := apply(ctx, c.Host.ID, c.Caller.UserID, req.Reason, time.Now().UTC())
	if errors.Is(err, storage.ErrNotFound) {
		return Errorf(apierror.CodeNotFound, "host not found")
	}
	if err != nil {
		log.Warn("hosts: %s %s: %v", verb, c.Host.ID, err)
		return &Error{Kind: apierror.CodeInternal, Msg: verb + " host", Err: err}
	}
	return nil
}

func (s *Service) approveHost(ctx context.Context, c *Call, req *HostDecisionRequest) (*Done, error) {
	return &Done{}, s.decide(ctx, c, req, "approve", s.db.Hosts().Approve)
}

// rejectHost refuses the host and ends its live link, on whichever
// replica holds it: a rejected agent is refused at its next connect,
// and must not keep the one it has.
func (s *Service) rejectHost(ctx context.Context, c *Call, req *HostDecisionRequest) (*Done, error) {
	if err := s.decide(ctx, c, req, "reject", s.db.Hosts().Reject); err != nil {
		return nil, err
	}
	s.endHostLinks(c.Host)
	return &Done{}, nil
}

// endHostLinks closes the live links of h's agent on every replica, and has
// the hosts told that carry others.
func (s *Service) endHostLinks(h *storage.Host) {
	s.db.Relay().Notify()
	if s.links != nil && h != nil && h.AgentID != "" {
		s.links.RevokeAgent(h.AgentID)
	}
}

// archiveHost soft-deletes the host: it leaves the fleet list and the
// approval queue, everything that references it stays. Archiving an
// archived host is a no-op, so a double click is not an error.
func (s *Service) archiveHost(ctx context.Context, c *Call, req *HostDecisionRequest) (*Done, error) {
	if c.Host.ArchivedAt != nil {
		c.setMeta("reason", req.Reason)
		return &Done{}, nil
	}
	told := s.tellWorkers(ctx, c, ActArchiveHost, "")
	err := s.decide(ctx, c, req, "archive", s.db.Hosts().Archive)
	told.ended(c.Host.ID, endOf(err))
	if err != nil {
		return nil, err
	}
	s.cancelHostJobs(ctx, c.Host, resumable.ReasonHostArchived)
	s.endHostLinks(c.Host)
	return &Done{}, nil
}

// restoreHost undoes an archive; restoring a live host is a no-op.
func (s *Service) restoreHost(ctx context.Context, c *Call, _ *HostDecisionRequest) (*Done, error) {
	if c.Host.ArchivedAt == nil {
		return &Done{}, nil
	}
	err := s.db.Hosts().Restore(ctx, c.Host.ID)
	if errors.Is(err, storage.ErrNotFound) {
		return &Done{}, nil
	}
	if err != nil {
		log.Warn("hosts: restore %s: %v", c.Host.ID, err)
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "restore host", Err: err}
	}
	return &Done{}, nil
}
