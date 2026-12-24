package operations

import (
	"context"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Identity conflicts. An agent that reports the machine id or fingerprint of a
// host bound to another agent gets a new pending row, marked as conflicting
// (HostRepo.Upsert): what an agent reports never takes over a host. The admin
// decides: approve_host, it is a new host, or replace_host, the machine was
// reinstalled.
//
// Agents of today report the machine id only once they work. Then the host
// works on and is marked too, and the same two decide (#624).

// dropClones takes the mark off working hosts whose other host is online: two
// machines have one id then, and nothing was installed again.
func (s *Service) dropClones(ctx context.Context, hosts []*storage.Host, now time.Time) error {
	for _, h := range hosts {
		if h.ConflictHostID == "" || h.ApprovalStatus != storage.HostApprovalApproved {
			continue
		}
		other, err := s.db.Hosts().GetByID(ctx, h.ConflictHostID)
		if err != nil && !errors.Is(err, storage.ErrNotFound) {
			return &Error{Kind: apierror.CodeInternal, Msg: "look up the conflicting host", Err: err}
		}
		if err != nil || HostOnline(other, now) {
			h.ConflictHostID, h.ConflictField = "", ""
			if err == nil {
				h.ConflictKeptHostID = other.ID
			}
		}
	}
	return nil
}

// ReplaceHostRequest names a host marked as conflicting with another
// host, and that host, whose row the agent of the first takes over.
type ReplaceHostRequest struct {
	HostTarget
	ReplaceHostID string `json:"replace_host_id" jsonschema:"Id of the host that this host conflicts with, whose row its agent takes over."`
	Reason        string `json:"reason,omitempty"`
}

func (r *ReplaceHostRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// HostReplaced is the outcome of replace_host.
type HostReplaced struct {
	// Host is the replaced host, now bound to the new agent.
	Host *storage.Host `json:"host"`
	// RemovedHostID is the conflicting row, deleted.
	RemovedHostID string `json:"removed_host_id"`
	// RevokedCerts counts the old agent's certificates revoked.
	RevokedCerts int64 `json:"revoked_certs"`
}

func (s *Service) registerHostConflicts() {
	s.ReplaceHost = define(s, Spec{
		Name: "replace_host", Action: authz.HostsManage, SideEffect: Destructive, Audit: hostAudit("host.replace"),
	}, s.replaceHost)
}

// replaceHost binds the conflicting host's agent to the host it conflicts
// with. The conflicting row goes, and the old agent's certificates are revoked.
func (s *Service) replaceHost(ctx context.Context, c *Call, req *ReplaceHostRequest) (*HostReplaced, error) {
	if req.ReplaceHostID == "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "replace_host_id is required")
	}
	c.setMeta("reason", req.Reason)
	c.setMeta("conflicting_host_id", c.Host.ID)
	c.setMeta("new_agent_id", c.Host.AgentID)
	now := time.Now().UTC()
	res, err := s.db.Hosts().ReplaceWithConflicting(ctx, storage.HostReplace{
		ConflictingID: c.Host.ID, TargetID: req.ReplaceHostID, ByUser: c.Caller.UserID, Reason: req.Reason,
		At: now, OnlineSince: now.Add(-HostOnlineWindow),
	})
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return nil, Errorf(apierror.CodeNotFound, "host not found")
	case errors.Is(err, storage.ErrNoHostConflict):
		return nil, Errorf(apierror.CodeConflict, "host %s is not marked as conflicting with host %s", c.Host.ID, req.ReplaceHostID)
	case errors.Is(err, storage.ErrReplacedOnline):
		return nil, Errorf(apierror.CodeConflict, "host %s is online: these are two machines with one machine id, so it cannot be replaced", req.ReplaceHostID)
	case errors.Is(err, storage.ErrHostInTask):
		return nil, Errorf(apierror.CodeConflict, "a bulk task is not finished on host %s: wait for it or cancel it, then try again", c.Host.ID)
	case err != nil:
		log.Warn("hosts: replace %s with %s: %v", req.ReplaceHostID, c.Host.ID, err)
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "replace host", Err: err}
	}
	c.setTarget("host", res.Host.ID, res.Host.Hostname)
	c.setMeta("old_agent_id", res.OldAgentID)
	c.setMeta("revoked_certs", res.RevokedCerts)
	// On whichever replica holds them. The old agent cannot come back; the new
	// one connects again, as the replaced host.
	if s.links != nil {
		s.links.RevokeAgent(res.OldAgentID)
		s.links.RevokeAgent(res.NewAgentID)
	}
	return &HostReplaced{Host: res.Host, RemovedHostID: res.RemovedHostID, RevokedCerts: res.RevokedCerts}, nil
}
