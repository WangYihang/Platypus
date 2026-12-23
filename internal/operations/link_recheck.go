package operations

import (
	"context"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// LinkRecheckInterval is how often RunLinkRecheck looks at the live
// links again.
const LinkRecheckInterval = 2 * time.Minute

// RunLinkRecheck re-checks this replica's live agent links every
// interval until ctx ends: it closes the links whose certificate has
// expired, and is the backstop behind the revocations
// revoke_issued_cert, reject_host and archive_host relay at once (a
// replica that missed the event, a revocation between a link's
// handshake and its registration).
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

// RecheckLinksAt is RecheckLinks with now as the time a certificate's
// expiry is judged against (this server's clock).
//
// An expired certificate closes only the links that proved it, never
// the agent's other links: an agent renews its certificate over the
// link (#506) but that link keeps running on the certificate of its
// handshake, so the agent usually holds a valid renewed one and
// reconnects with it right away. Expiry is a pure time check, so every
// replica closes its own links and nothing goes over the bus. A link
// may outlive its certificate by up to one recheck interval.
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
		row, err := db.IssuedCerts().Get(ctx, cred.ProjectID, cred.Serial)
		switch {
		case errors.Is(err, storage.ErrNotFound):
			return "certificate not issued here", true
		case err == nil && row.RevokedAt != nil:
			return "certificate revoked", true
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
