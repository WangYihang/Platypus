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

// HourlyCounts counts the project's sessions opened in each of the
// hours one-hour buckets starting at from, oldest first, empty ones
// included. The last bucket also takes anything later.
func (r *SessionRepo) HourlyCounts(ctx context.Context, projectID string, from time.Time, hours int) ([]SessionHour, error) {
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
	args = append(args, projectID, from.UTC())
	rows, err := r.db.QueryContext(ctx, `
		SELECT bucket, COUNT(*) FROM (
			SELECT `+expr+` AS bucket FROM sessions
			 WHERE project_id = ? AND connected_at >= ?) b
		 GROUP BY bucket`, args...) //nolint:gosec // G202: expr holds constant fragments and integers, values bound via args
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

// TopHosts returns the limit hosts of the project that opened the most
// sessions since from, most first.
func (r *SessionRepo) TopHosts(ctx context.Context, projectID string, from time.Time, limit int) ([]SessionHost, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT c.host_id, h.hostname, h.primary_alias, c.n
		  FROM (SELECT host_id, COUNT(*) AS n FROM sessions
		         WHERE project_id = ? AND connected_at >= ?
		         GROUP BY host_id ORDER BY n DESC, host_id LIMIT ?) c
		  LEFT JOIN hosts h ON h.id = c.host_id
		 ORDER BY c.n DESC, c.host_id`, projectID, from.UTC(), limit)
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

// OpenByHost counts the project's sessions without a disconnect time,
// by host. An open row is not proof of a live link; see
// StampOpenAuditRowsClosed.
func (r *SessionRepo) OpenByHost(ctx context.Context, projectID string) (map[string]int, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT host_id, COUNT(*) FROM sessions
		 WHERE project_id = ? AND disconnected_at IS NULL GROUP BY host_id`, projectID)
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
