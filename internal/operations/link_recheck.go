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
// interval until ctx ends: the backstop behind the revocations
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
// certificate is revoked or unknown, or whose host is rejected or
// archived, and returns how many it closed. A lookup that fails keeps
// the link: the next pass tries again. Natural certificate expiry is
// left to the next connect.
func RecheckLinks(ctx context.Context, db *storage.DB, links *core.AgentLinkService) int {
	closed := 0
	for _, cred := range links.Tracked() {
		if ctx.Err() != nil {
			break
		}
		reason, byCert := linkRevoked(ctx, db, cred)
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

// linkRevoked says why a link with cred may no longer stay up, and
// whether that is its certificate's doing; "" keeps it.
func linkRevoked(ctx context.Context, db *storage.DB, cred core.LinkCredential) (reason string, byCert bool) {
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
	if err != nil {
		return "", false
	}
	switch {
	case h.ApprovalStatus == storage.HostApprovalRejected:
		return "host rejected", false
	case h.ArchivedAt != nil:
		return "host archived", false
	}
	return "", false
}
