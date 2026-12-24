package operations

import (
	"context"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/authn"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// LinkRecheckInterval is how often RunLinkRecheck looks at the live
// links again.
const LinkRecheckInterval = 2 * time.Minute

// RunLinkRecheck checks the live links of this replica every interval until
// ctx ends. It closes those whose certificate has expired, and those that a
// revocation missed, for example between the handshake and the registration.
func RunLinkRecheck(ctx context.Context, db *storage.DB, links *core.AgentLinkService, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		RecheckLinks(ctx, db, links)
	}
}

// RecheckLinks closes the live links this replica holds whose
// certificate has expired, is revoked or is unknown, or whose host is
// not recorded, rejected or archived, and returns how many it closed. A lookup that
// fails keeps the link: the next pass tries again.
func RecheckLinks(ctx context.Context, db *storage.DB, links *core.AgentLinkService) int {
	return RecheckLinksAt(ctx, db, links, time.Now())
}

// RecheckLinksAt is RecheckLinks at the time now.
//
// An expired certificate closes only the links that proved it. An agent renews
// over its link, which goes on with the old certificate, so it usually has a
// new one and reconnects at once. Every replica checks its own links by the
// time alone, nothing goes over the bus. A link may outlive its certificate by
// one interval.
func RecheckLinksAt(ctx context.Context, db *storage.DB, links *core.AgentLinkService, now time.Time) int {
	closed := 0
	for _, cred := range links.Tracked() {
		if ctx.Err() != nil {
			break
		}
		reason, byCert := linkRevoked(ctx, db, cred, now)
		if reason == "" {
			continue
		}
		var n int
		if byCert {
			n = links.CloseCertLocal(cred.ProjectID, cred.Serial, cred.AgentID)
		} else {
			n = links.CloseAgentLocal(cred.AgentID)
		}
		if n > 0 {
			log.L.Warn("link.revoked", "agent_id", cred.AgentID, "project_id", cred.ProjectID,
				"serial", cred.Serial, "reason", reason)
		}
		closed += n
	}
	return closed
}

// linkRevoked says why a link with cred may no longer stay up at now,
// and whether that is its certificate's doing; "" keeps it.
func linkRevoked(ctx context.Context, db *storage.DB, cred core.LinkCredential, now time.Time) (reason string, byCert bool) {
	if cred.Serial != 0 && !cred.NotAfter.IsZero() && !now.Before(cred.NotAfter) {
		return "certificate expired", true
	}
	if cred.Serial != 0 {
		ag := authz.Agent{AgentID: cred.AgentID, ProjectID: cred.ProjectID}
		if _, err := authn.KnownCert(ctx, db, ag, cred.Serial, cred.Key); errors.Is(err, authn.ErrAgentDenied) {
			return err.Error(), true
		}
	}
	h, err := db.Hosts().GetByAgentID(ctx, cred.AgentID)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return "host not recorded", false
	case err != nil:
		return "", false
	case h.ApprovalStatus == storage.HostApprovalRejected:
		return "host rejected", false
	case h.ArchivedAt != nil:
		return "host archived", false
	}
	return "", false
}
