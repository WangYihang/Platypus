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
// works on and is marked too, and the same two decide (#624). The hardware that
// an agent reports only marks: whether the host waits for approval is as
// without it, and the agent does not learn of the mark (#634).

// dropClones takes the mark off hosts whose other host turns out to be another
// machine: both are online, or were at a time. An older agent that waits for
// approval because of a machine id keeps its mark.
func (s *Service) dropClones(ctx context.Context, hosts []*storage.Host, now time.Time) error {
	for _, h := range hosts {
		var err error
		switch {
		case h.ConflictHostID == "":
		case h.HardwareConflict():
			err = s.checkTwin(ctx, h, now)
		case h.ApprovalStatus == storage.HostApprovalApproved:
			err = s.checkHolder(ctx, h, now)
		}
		if err != nil {
			return &Error{Kind: apierror.CodeInternal, Msg: "look up the conflicting host", Err: err}
		}
	}
	return nil
}

// hideConflicts takes the mark off hosts whose other host reach leaves out.
func (s *Service) hideConflicts(ctx context.Context, reach storage.HostReach, hosts []*storage.Host) error {
	if !reach.Limited() {
		return nil
	}
	var others []string
	for _, h := range hosts {
		others = append(others, h.ConflictHostID, h.ConflictKeptHostID)
	}
	seen, err := s.db.Hosts().Reached(ctx, reach, others...)
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "look up the conflicting hosts", Err: err}
	}
	for _, h := range hosts {
		if !seen[h.ConflictHostID] {
			h.ConflictHostID, h.ConflictField = "", ""
		}
		if !seen[h.ConflictKeptHostID] {
			h.ConflictKeptHostID, h.ConflictKeptField = "", ""
		}
	}
	return nil
}

func (s *Service) checkTwin(ctx context.Context, h *storage.Host, now time.Time) error {
	twin, err := s.db.Hosts().HardwareTwin(ctx, h, now.Add(-HostOnlineWindow))
	if err == nil && (twin == nil || twin.ID != h.ConflictHostID) {
		h.ConflictHostID, h.ConflictField = "", ""
	}
	return err
}

func (s *Service) checkHolder(ctx context.Context, h *storage.Host, now time.Time) error {
	other, err := s.db.Hosts().GetByID(ctx, h.ConflictHostID)
	if errors.Is(err, storage.ErrNotFound) {
		h.ConflictHostID, h.ConflictField = "", ""
		return nil
	}
	if err == nil && HostOnline(other, now) {
		h.ConflictHostID, h.ConflictField = "", ""
		h.ConflictKeptHostID, h.ConflictKeptField = other.ID, ""
	}
	return err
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
		Name: "replace_host", Action: authz.HostsManage, Reach: ReachHost, SideEffect: Destructive, Audit: hostAudit("host.replace"),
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
	seen, err := s.db.Hosts().Reached(ctx, c.visible(), req.ReplaceHostID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "host lookup", Err: err}
	}
	if !seen[req.ReplaceHostID] {
		return nil, Errorf(apierror.CodeNotFound, "host not found")
	}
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
		return nil, Errorf(apierror.CodeConflict, "host %s is online, or was after the new one came: these are two machines, so it cannot be replaced", req.ReplaceHostID)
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
	s.db.Relay().Notify()
	return &HostReplaced{Host: res.Host, RemovedHostID: res.RemovedHostID, RevokedCerts: res.RevokedCerts}, nil
}
