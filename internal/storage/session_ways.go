package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// SessionWay is what the agent said about a new link (#678).
type SessionWay struct {
	Through string // agent id of the host it goes through, "" directly
	Why     string // one of link.Left…, "" if not said
	// Quiet is for how long the agent had not heard the server, 0 if not said.
	Quiet time.Duration
	// Better is set if it left a way that worked for this one.
	Better *BetterWay
}

// BetterWay is what the agent measured of the way it left and of the new one.
type BetterWay struct {
	WasRTTMS, RTTMS int64 // from the agent to the server and back
	WasLoad, Load   int64 // connections of the busiest host on it
}

// Who said when a session ended.
const (
	EndedByPeer   = "peer"   // the connection was closed, so it is exact
	EndedByAgent  = "agent"  // the agent, with its next link
	EndedByNotice = "notice" // the server noticed a silence: up to a minute late
	EndedByServer = "server" // the server stopped, and may say so late
)

// Begin inserts a session, and ends the earlier ones of its host when its agent heard
// the server last: a host has one link, and an agent notices a silence long
// before the server does.
func (r *SessionRepo) Begin(ctx context.Context, s *Session, way SessionWay) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	start := s.ConnectedAt.UTC()
	lost := start.Add(-max(way.Quiet, 0))
	var last time.Time
	err = tx.QueryRowContext(ctx, `SELECT connected_at FROM sessions WHERE host_id = ? AND connected_at <= ? ORDER BY connected_at DESC, id DESC LIMIT 1`, s.HostID, start).Scan(&last)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if last.After(lost) { // no word about the links before
		lost = last.UTC()
	}
	// This one may be late, so what began after it is not ended. What is open is
	// among the last: the host may have very many rows.
	if _, err := tx.ExecContext(ctx, `
		UPDATE sessions SET disconnected_at = ?,
		       ended_by = CASE WHEN ended_by = '`+EndedByServer+`' THEN ended_by ELSE '`+EndedByAgent+`' END
		 WHERE id IN (SELECT id FROM sessions WHERE host_id = ? AND connected_at <= ? ORDER BY connected_at DESC, id DESC LIMIT 100)
		   AND (disconnected_at IS NULL OR disconnected_at > ?)`, lost, s.HostID, start, lost); err != nil {
		return err
	}
	if err := r.insert(ctx, tx, s); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE sessions SET why = ?, via_host_id = COALESCE((SELECT id FROM hosts WHERE agent_id = ? AND project_id = ?), ?) WHERE id = ?`,
		way.Why, way.Through, s.ProjectID, way.Through, s.ID); err != nil {
		return err
	}
	if b := way.Better; b != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE sessions SET was_rtt_ms = ?, new_rtt_ms = ?, was_load = ?, new_load = ? WHERE id = ?`,
			b.WasRTTMS, b.RTTMS, b.WasLoad, b.Load, s.ID); err != nil {
			return err
		}
	}
	// So that open pages read the topology again: a host that only takes another
	// way is never offline.
	if _, err := tx.ExecContext(ctx, `UPDATE host_list_revs SET rev = rev + 1 WHERE project_id = ?`, s.ProjectID); err != nil {
		return err
	}
	return tx.Commit()
}

// SetRTT stores the round trip of a session, in milliseconds.
func (r *SessionRepo) SetRTT(ctx context.Context, id string, ms int64) error {
	_, err := r.db.ExecContext(ctx, `UPDATE sessions SET rtt_ms = ? WHERE id = ?`, ms, id)
	return err
}

// End ends a session now, unless it has ended. by is one of EndedBy…; rtt is
// the last round trip in milliseconds, nil if there was none.
func (r *SessionRepo) End(ctx context.Context, id, by string, rtt *int64) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE sessions SET ended_by = CASE WHEN disconnected_at IS NULL OR ? = '`+EndedByServer+`' THEN ? ELSE ended_by END,
		       disconnected_at = COALESCE(disconnected_at, ?), rtt_ms = COALESCE(?, rtt_ms)
		 WHERE id = ?`, by, by, time.Now().UTC(), rtt, id)
	return err
}
