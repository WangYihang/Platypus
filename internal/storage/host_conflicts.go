package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/WangYihang/Platypus/internal/plugincompat"
)

// ErrNoHostConflict: the host is not marked as conflicting with the
// host it was asked to replace.
var ErrNoHostConflict = errors.New("host does not conflict with that host")

// Why a working host cannot replace another one now.
var (
	ErrReplacedOnline = errors.New("the host to replace is online, or was after the new one came")
	ErrHostInTask     = errors.New("a task is not finished on the host")
)

// HostReplace asks for ReplaceWithConflicting.
type HostReplace struct {
	ConflictingID, TargetID string
	ByUser, Reason          string
	At                      time.Time
	// OnlineSince: a host seen after it is online.
	OnlineSince time.Time
}

// HostReplacement is the outcome of ReplaceWithConflicting.
type HostReplacement struct {
	// Host is the replaced host as it is now, bound to the new agent.
	Host *Host
	// RemovedHostID is the conflicting row, now deleted.
	RemovedHostID string
	// OldAgentID is the agent the host was bound to ("" for none);
	// NewAgentID the one it is bound to now.
	OldAgentID string
	NewAgentID string
	// RevokedCerts counts the old agent's certificates revoked.
	RevokedCerts int64
}

// ReplaceWithConflicting makes the agent of conflictingID the agent of
// targetID, on an admin's decision (it was installed again, say). In one
// transaction the conflicting row is deleted, targetID gets the agent, is
// approved and un-archived and keeps the rest, and the old agent's live
// certificates are revoked.
//
// The caller closes the links of both agents. ErrNotFound when either row is
// missing or they are in different projects; ErrNoHostConflict when
// conflictingID is not marked as conflicting with targetID; for a conflicting
// host that works already, also ErrReplacedOnline and ErrHostInTask.
func (r *HostRepo) ReplaceWithConflicting(ctx context.Context, req HostReplace) (*HostReplacement, error) {
	tx, err := checkedTx(ctx, r.db)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	pending, target, err := conflictPair(ctx, tx, req.ConflictingID, req.TargetID)
	if err != nil {
		return nil, err
	}
	if err := checkTwin(ctx, tx, pending, target, req.OnlineSince); err != nil {
		return nil, err
	}
	if pending.ApprovalStatus == HostApprovalApproved {
		if err := handOver(ctx, tx, pending, target, req.OnlineSince); err != nil {
			return nil, err
		}
	}
	at := req.At.UTC()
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
		at, req.ByUser, nullIfEmpty(req.Reason), target.ID); err != nil {
		return nil, err
	}
	// Its plugins get no secrets that were chosen for the old machine.
	if _, err := tx.ExecContext(ctx, `DELETE FROM host_plugin_settings WHERE host_id = ?`, target.ID); err != nil {
		return nil, err
	}
	// A machine that was installed again is not a new host (#649).
	if err := notNewHosts(ctx, tx, `h.id = ?`, target.ID); err != nil {
		return nil, err
	}
	revoked, err := revokeAgentCerts(ctx, tx, target.ProjectID, target.AgentID, req.ByUser, "host replaced by a newly enrolled agent", at)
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

// handOver gives target what people did on h, which works already: sessions,
// recordings, transfers and jobs, which go on under target. What the agent
// collected goes with h.
func handOver(ctx context.Context, tx *sql.Tx, h, target *Host, onlineSince time.Time) error {
	if target.OnlineSince(onlineSince) {
		return ErrReplacedOnline
	}
	var tasks int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM bulk_task_hosts
		WHERE agent_id = ? AND state IN (`+activeBulkStates+`)`, h.AgentID).Scan(&tasks); err != nil {
		return err
	}
	if tasks > 0 {
		return ErrHostInTask
	}
	for _, move := range []string{
		`UPDATE sessions SET host_id = ? WHERE host_id = ?`,
		`UPDATE sessions SET via_host_id = ? WHERE via_host_id = ?`,
		`UPDATE terminal_recordings SET host_id = ? WHERE host_id = ?`,
		`UPDATE file_transfers SET host_id = ? WHERE host_id = ?`,
		`UPDATE resumable_jobs SET host_id = ? WHERE host_id = ?`,
	} {
		if _, err := tx.ExecContext(ctx, move, target.ID, h.ID); err != nil {
			return err
		}
	}
	return nil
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

// decodeAgentSupport is what encodeAgentSupport made; nil if nothing is stored.
func decodeAgentSupport(stored sql.NullString) (*plugincompat.Advertisement, error) {
	if stored.String == "" {
		return nil, nil
	}
	var adv plugincompat.Advertisement
	if err := json.Unmarshal([]byte(stored.String), &adv); err != nil {
		return nil, fmt.Errorf("hosts: decode agent_support: %w", err)
	}
	return &adv, nil
}

func laterOf(a, b time.Time) time.Time {
	if a.After(b) {
		return a.UTC()
	}
	return b.UTC()
}

// revokeAgentCerts revokes every live certificate of the agent in the
// project. No agent, nothing to revoke.
func revokeAgentCerts(ctx context.Context, tx *sql.Tx, projectID, agentID, byUser, reason string, at time.Time) (int64, error) {
	if agentID == "" {
		return 0, nil
	}
	serials, err := revokeCerts(ctx, tx, projectID, `agent_id = ?`, []any{agentID}, byUser, reason, at)
	return int64(len(serials)), err
}
