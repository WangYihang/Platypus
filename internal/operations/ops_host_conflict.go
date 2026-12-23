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

// Identity conflicts. An agent that reports the machine id or
// fingerprint of a host bound to another agent is recorded on a new
// pending row marked as conflicting with that host (storage
// HostRepo.Upsert); agent-reported identifiers never re-bind a host.
// The admin's decision is approve_host (a new host; the mark goes) or
// replace_host below (the machine of the existing host now runs the
// new agent, e.g. it was reinstalled).

// ReplaceHostRequest names a pending host marked as conflicting with
// another host, and that host, whose row the pending host's agent
// takes over.
type ReplaceHostRequest struct {
	HostTarget
	ReplaceHostID string `json:"replace_host_id" jsonschema:"Id of the host the pending host conflicts with, whose row its agent takes over."`
	Reason        string `json:"reason,omitempty"`
}

func (r *ReplaceHostRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// HostReplaced is the outcome of replace_host.
type HostReplaced struct {
	// Host is the replaced host, now bound to the new agent.
	Host *storage.Host `json:"host"`
	// RemovedHostID is the pending row, deleted.
	RemovedHostID string `json:"removed_host_id"`
	// RevokedCerts counts the old agent's certificates revoked.
	RevokedCerts int64 `json:"revoked_certs"`
}

func (s *Service) registerHostConflicts() {
	s.ReplaceHost = define(s, Spec{
		Name: "replace_host", Action: authz.HostsManage, SideEffect: Destructive, Audit: hostAudit("host.replace"),
	}, s.replaceHost)
}

// replaceHost binds the conflicting host's agent to the host it
// conflicts with: that host keeps its id, name, tags and history and
// is approved; the pending row is removed; the old agent's
// certificates are revoked and its link on this replica closed.
//
// A link the old agent holds on another replica stays up until it
// drops, but nothing reaches it any more: the host resolves to the new
// agent, and the revoked certificate cannot link again.
func (s *Service) replaceHost(ctx context.Context, c *Call, req *ReplaceHostRequest) (*HostReplaced, error) {
	if req.ReplaceHostID == "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "replace_host_id is required")
	}
	c.setMeta("reason", req.Reason)
	c.setMeta("pending_host_id", c.Host.ID)
	c.setMeta("new_agent_id", c.Host.AgentID)
	res, err := s.db.Hosts().ReplaceWithConflicting(ctx, c.Host.ID, req.ReplaceHostID, c.Caller.UserID, req.Reason, time.Now().UTC())
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return nil, Errorf(apierror.CodeNotFound, "host not found")
	case errors.Is(err, storage.ErrNoHostConflict):
		return nil, Errorf(apierror.CodeConflict, "host %s is not marked as conflicting with host %s", c.Host.ID, req.ReplaceHostID)
	case err != nil:
		log.Warn("hosts: replace %s with %s: %v", req.ReplaceHostID, c.Host.ID, err)
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "replace host", Err: err}
	}
	c.setTarget("host", res.Host.ID, res.Host.Hostname)
	c.setMeta("old_agent_id", res.OldAgentID)
	c.setMeta("revoked_certs", res.RevokedCerts)
	// The old agent's certificates are revoked: end its live link on
	// whichever replica holds it (the agent.revoked bus event).
	if res.OldAgentID != "" && s.links != nil {
		s.links.RevokeAgent(res.OldAgentID)
	}
	s.db.Relay().Notify()
	return &HostReplaced{Host: res.Host, RemovedHostID: res.RemovedHostID, RevokedCerts: res.RevokedCerts}, nil
}
