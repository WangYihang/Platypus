package storage

import (
	"context"
	"database/sql"
	"time"
)

// WayRow is one link of a host in the past: when, and by which way.
type WayRow struct {
	HostID string
	// Via is the host that it went through, "" if none; nil in rows that are
	// older than this record.
	Via     *string
	Why     string // one of link.Left…, "" if not said
	EndedBy string // one of EndedBy…
	RTTMS   *int64
	Start   time.Time
	End     *time.Time // nil while it is up
}

const wayCols = `s.host_id, s.via_host_id, s.why, s.ended_by, s.rtt_ms, s.connected_at, s.disconnected_at`

func scanWay(rows *sql.Rows) (w WayRow, err error) {
	err = rows.Scan(&w.HostID, &w.Via, &w.Why, &w.EndedBy, &w.RTTMS, &w.Start, &w.End)
	return w, err
}

// WaysAt returns the last link that each host in reach had begun before at.
func (r *SessionRepo) WaysAt(ctx context.Context, reach HostReach, projectID string, at time.Time) ([]WayRow, error) {
	reached, args := reach.ofRows("s")
	return relayRows(ctx, r.db, scanWay, `
		SELECT `+wayCols+` FROM hosts h JOIN sessions s ON s.id = (
		       SELECT l.id FROM sessions l WHERE l.host_id = h.id AND l.connected_at < ? ORDER BY l.connected_at DESC, l.id DESC LIMIT 1)
		 WHERE h.project_id = ? AND h.archived_at IS NULL`+reached+` ORDER BY s.host_id`,
		append([]any{at.UTC(), projectID}, args...)...)
}

// WaysBetween returns the links of the hosts in reach that began from from to
// to, at most limit of them, in the order in which they began.
func (r *SessionRepo) WaysBetween(ctx context.Context, reach HostReach, projectID string, from, to time.Time, limit int) ([]WayRow, error) {
	reached, args := reach.ofRows("s")
	return relayRows(ctx, r.db, scanWay, `
		SELECT `+wayCols+betweenSQL+reached+` ORDER BY s.connected_at, s.id LIMIT ?`,
		append(append([]any{projectID, from.UTC(), to.UTC()}, args...), limit)...)
}

const betweenSQL = `
		  FROM sessions s JOIN hosts h ON h.id = s.host_id
		 WHERE s.project_id = ? AND s.connected_at >= ? AND s.connected_at < ? AND h.archived_at IS NULL`

// CountWays counts what WaysBetween would return without a limit, for each of
// steps parts of the time.
func (r *SessionRepo) CountWays(ctx context.Context, reach HostReach, projectID string, from, to time.Time, steps int) ([]int, error) {
	reached, args := reach.ofRows("s")
	//nolint:gosec // G202: constant fragments, values bound
	rows, err := r.db.QueryContext(ctx, `SELECT s.connected_at`+betweenSQL+reached, append([]any{projectID, from.UTC(), to.UTC()}, args...)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]int, steps)
	for rows.Next() {
		var at time.Time
		if err := rows.Scan(&at); err != nil {
			return nil, err
		}
		out[min(int(float64(at.Sub(from))/float64(to.Sub(from))*float64(steps)), steps-1)]++
	}
	return out, rows.Err()
}
