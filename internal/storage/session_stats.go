package storage

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// SessionHour counts the sessions opened in the hour starting at Start.
type SessionHour struct {
	Start time.Time `json:"start"`
	Count int       `json:"count"`
}

// SessionHost counts the sessions one host opened.
type SessionHost struct {
	HostID   string `json:"host_id"`
	Hostname string `json:"hostname"`
	Alias    string `json:"alias"`
	Count    int    `json:"count"`
}

// SessionEvent is a session that was opened or closed at At.
type SessionEvent struct {
	SessionID string    `json:"session_id"`
	HostID    string    `json:"host_id"`
	Hostname  string    `json:"hostname"`
	Alias     string    `json:"alias"`
	Closed    bool      `json:"closed"`
	At        time.Time `json:"at"`
}

// RecentEvents returns the last limit times a session opened since from
// was opened or closed, on hosts in reach, newest first. An older session's end is left
// out: finding it would read every session of the project.
func (r *SessionRepo) RecentEvents(ctx context.Context, reach HostReach, projectID string, from time.Time, limit int) ([]SessionEvent, error) {
	reached, reachArgs := reach.ofRows("sessions")
	args := append([]any{projectID, from.UTC()}, reachArgs...)
	args = append(append(args, args...), limit)
	//nolint:gosec // G202: constant fragments, values bound
	rows, err := r.db.QueryContext(ctx, `
		SELECT s.id, s.host_id, h.hostname, h.primary_alias, e.closed, s.connected_at, s.disconnected_at
		  FROM (SELECT id, 0 AS closed, connected_at AS happened FROM sessions
		         WHERE project_id = ? AND connected_at >= ?`+reached+`
		        UNION ALL
		        SELECT id, 1, disconnected_at FROM sessions
		         WHERE project_id = ? AND connected_at >= ?`+reached+` AND disconnected_at IS NOT NULL
		         ORDER BY happened DESC, closed DESC, id LIMIT ?) e
		  JOIN sessions s ON s.id = e.id
		  LEFT JOIN hosts h ON h.id = s.host_id
		 ORDER BY e.happened DESC, e.closed DESC, e.id`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []SessionEvent{}
	for rows.Next() {
		var e SessionEvent
		var hostname, alias sql.NullString
		var closed int
		var disconnected sql.NullTime
		if err := rows.Scan(&e.SessionID, &e.HostID, &hostname, &alias, &closed, &e.At, &disconnected); err != nil {
			return nil, err
		}
		e.Hostname, e.Alias, e.Closed = hostname.String, alias.String, closed == 1
		if e.Closed {
			e.At = disconnected.Time
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// HourlyCounts counts the project's sessions on hosts in reach opened in each of the
// hours one-hour buckets starting at from, oldest first, empty ones
// included. The last bucket also takes anything later.
func (r *SessionRepo) HourlyCounts(ctx context.Context, reach HostReach, projectID string, from time.Time, hours int) ([]SessionHour, error) {
	out := make([]SessionHour, hours)
	// The bucket comes from comparing connected_at with each bucket's
	// start: date functions differ between SQLite and PostgreSQL.
	var bucket strings.Builder
	args := make([]any, 0, hours+2)
	for i := hours - 1; i >= 0; i-- {
		out[i].Start = from.UTC().Add(time.Duration(i) * time.Hour)
		if i > 0 {
			bucket.WriteString(" WHEN connected_at >= ? THEN " + itoa(i))
			args = append(args, out[i].Start)
		}
	}
	expr := "0"
	if bucket.Len() > 0 {
		expr = "CASE" + bucket.String() + " ELSE 0 END"
	}
	reached, reachArgs := reach.ofRows("sessions")
	args = append(append(args, projectID, from.UTC()), reachArgs...)
	//nolint:gosec // G202: constant fragments, values bound
	rows, err := r.db.QueryContext(ctx, `
		SELECT bucket, COUNT(*) FROM (
			SELECT `+expr+` AS bucket FROM sessions
			 WHERE project_id = ? AND connected_at >= ?`+reached+`) b
		 GROUP BY bucket`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var i, n int
		if err := rows.Scan(&i, &n); err != nil {
			return nil, err
		}
		out[i].Count = n
	}
	return out, rows.Err()
}

// TopHosts returns the limit hosts of the project, in reach, that opened the most
// sessions since from, most first.
func (r *SessionRepo) TopHosts(ctx context.Context, reach HostReach, projectID string, from time.Time, limit int) ([]SessionHost, error) {
	reached, args := reach.ofRows("sessions")
	args = append(append([]any{projectID, from.UTC()}, args...), limit)
	//nolint:gosec // G202: constant fragments, values bound
	rows, err := r.db.QueryContext(ctx, `
		SELECT c.host_id, h.hostname, h.primary_alias, c.n
		  FROM (SELECT host_id, COUNT(*) AS n FROM sessions
		         WHERE project_id = ? AND connected_at >= ?`+reached+`
		         GROUP BY host_id ORDER BY n DESC, host_id LIMIT ?) c
		  LEFT JOIN hosts h ON h.id = c.host_id
		 ORDER BY c.n DESC, c.host_id`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []SessionHost{}
	for rows.Next() {
		var h SessionHost
		var hostname, alias sql.NullString
		if err := rows.Scan(&h.HostID, &hostname, &alias, &h.Count); err != nil {
			return nil, err
		}
		h.Hostname, h.Alias = hostname.String, alias.String
		out = append(out, h)
	}
	return out, rows.Err()
}

// OpenByHost counts the project's sessions on hosts in reach without a disconnect time,
// by host. An open row is not proof of a live link; see
// StampOpenAuditRowsClosed.
func (r *SessionRepo) OpenByHost(ctx context.Context, reach HostReach, projectID string) (map[string]int, error) {
	reached, args := reach.ofRows("sessions")
	//nolint:gosec // G202: constant fragments, values bound
	rows, err := r.db.QueryContext(ctx, `
		SELECT host_id, COUNT(*) FROM sessions
		 WHERE project_id = ? AND disconnected_at IS NULL`+reached+` GROUP BY host_id`, append([]any{projectID}, args...)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}
