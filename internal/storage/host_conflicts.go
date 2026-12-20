package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// ErrNoHostConflict: the host is not marked as conflicting with the
// host it was asked to replace.
var ErrNoHostConflict = errors.New("host does not conflict with that host")

// HostReplacement is the outcome of ReplaceWithConflicting.
type HostReplacement struct {
	// Host is the replaced host as it is now, bound to the new agent.
	Host *Host
	// RemovedHostID is the conflicting pending row, now deleted.
	RemovedHostID string
	// OldAgentID is the agent the host was bound to ("" for none);
	// NewAgentID the one it is bound to now.
	OldAgentID string
	NewAgentID string
	// RevokedCerts counts the old agent's certificates revoked.
	RevokedCerts int64
}

// ReplaceWithConflicting is an admin's decision that the agent of
// conflictingID, a row marked as conflicting with targetID, is the
// machine of targetID now (it reinstalled its agent, say). In one
// transaction:
//
//   - the conflicting row is deleted (it was never approved, so nothing
//     of the machine's history hangs off it);
//   - targetID is bound to the new agent, approved by byUser and
//     un-archived; its id, name, tags, plugin baseline and history stay;
//   - every live certificate of the old agent is revoked, so it cannot
//     link again.
//
// Closing the old agent's open link is the caller's. ErrNotFound when
// either row is missing or they are in different projects;
// ErrNoHostConflict when conflictingID is not marked as conflicting
// with targetID.
func (r *HostRepo) ReplaceWithConflicting(ctx context.Context, conflictingID, targetID, byUser, reason string, at time.Time) (*HostReplacement, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	pending, target, err := conflictPair(ctx, tx, conflictingID, targetID)
	if err != nil {
		return nil, err
	}
	at = at.UTC()
	// Delete first: agent_id is unique.
	if _, err := tx.ExecContext(ctx, `DELETE FROM hosts WHERE id = ?`, pending.ID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE hosts
		   SET agent_id = ?, agent_support = ?,
		       build_version = ?, build_commit = ?, build_date = ?, protocol_version = ?,
		       last_seen_at = ?,
		       approval_status = 'approved', approval_decided_at = ?,
		       approval_decided_by = ?, approval_reason = ?,
		       archived_at = NULL, archived_by_user = NULL, archived_reason = NULL,
		       conflict_host_id = NULL, conflict_field = NULL
		 WHERE id = ?`,
		pending.AgentID, encodeAgentSupport(pending),
		nullIfEmpty(pending.BuildVersion), nullIfEmpty(pending.BuildCommit),
		nullIfEmpty(pending.BuildDate), nullIfUint32(pending.ProtocolVersion),
		laterOf(pending.LastSeenAt, target.LastSeenAt),
		at, byUser, nullIfEmpty(reason), target.ID); err != nil {
		return nil, err
	}
	revoked, err := revokeAgentCerts(ctx, tx, target.ProjectID, target.AgentID, byUser, at)
	if err != nil {
		return nil, err
	}
	after, err := scanHostSingle(tx.QueryRowContext(ctx, `SELECT `+hostAllCols+` FROM hosts WHERE id = ?`, target.ID))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &HostReplacement{
		Host: after, RemovedHostID: pending.ID,
		OldAgentID: target.AgentID, NewAgentID: pending.AgentID, RevokedCerts: revoked,
	}, nil
}

// conflictPair loads the conflicting row and the host it names.
func conflictPair(ctx context.Context, tx *sql.Tx, conflictingID, targetID string) (pending, target *Host, err error) {
	for _, l := range []struct {
		id  string
		dst **Host
	}{{conflictingID, &pending}, {targetID, &target}} {
		h, err := scanHostSingle(tx.QueryRowContext(ctx, `SELECT `+hostAllCols+` FROM hosts WHERE id = ?`, l.id))
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, ErrNotFound
		}
		if err != nil {
			return nil, nil, err
		}
		*l.dst = h
	}
	if pending.ProjectID != target.ProjectID {
		return nil, nil, ErrNotFound
	}
	if pending.ConflictHostID == "" || pending.ConflictHostID != target.ID || pending.AgentID == "" {
		return nil, nil, ErrNoHostConflict
	}
	return pending, target, nil
}

// encodeAgentSupport is h's agent_support column value.
func encodeAgentSupport(h *Host) any {
	if h.AgentSupport == nil {
		return nil
	}
	b, err := json.Marshal(h.AgentSupport)
	if err != nil {
		return nil
	}
	return string(b)
}

func laterOf(a, b time.Time) time.Time {
	if a.After(b) {
		return a.UTC()
	}
	return b.UTC()
}

// revokeAgentCerts revokes every live certificate of the agent in the
// project. No agent, nothing to revoke.
func revokeAgentCerts(ctx context.Context, tx *sql.Tx, projectID, agentID, byUser string, at time.Time) (int64, error) {
	if agentID == "" {
		return 0, nil
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE issued_certs
		   SET revoked_at = ?, revoked_by_user = ?, revoked_reason = ?
		 WHERE project_id = ? AND agent_id = ? AND revoked_at IS NULL`,
		at, byUser, "host replaced by a newly enrolled agent", projectID, agentID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
