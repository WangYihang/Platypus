package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

// AuthSourceState is how far one log of a host was read (#445). The log
// "log" is the journal together with the text logs.
type AuthSourceState struct {
	Source string `json:"-"`
	// WatermarkUs is the time of the newest event read, by the server's
	// clock at most: the next collection starts a little before it.
	WatermarkUs int64 `json:"-"`
	// ReadAtUnix is when the log was read last.
	ReadAtUnix int64 `json:"-"`
	// PrunedBeforeUnix: events before it were deleted by the retention
	// settings.
	PrunedBeforeUnix int64 `json:"-"`

	// CompleteFromUnix is since when every event of the log was read,
	// but for Gaps; nil when the log does not say.
	CompleteFromUnix *int64 `json:"complete_from_unix,omitempty"`
	// Statuses are what the collector said about each file or journal.
	Statuses []AuthSourceStatus `json:"statuses,omitempty"`
	Gaps     []AuthGap          `json:"gaps,omitempty"`
	// Sessions are who was logged in, for utmp.
	Sessions          []*AuthEvent `json:"sessions,omitempty"`
	SessionsTruncated bool         `json:"sessions_truncated,omitempty"`
}

// AuthSourceStatus is the collector's word on one source.
type AuthSourceStatus struct {
	Source    string `json:"source"`
	Path      string `json:"path"`
	Available bool   `json:"available"`
	Reason    string `json:"reason"`
	// CoversFromTs is the time of the oldest entry the log still has.
	CoversFromTs *int64 `json:"covers_from_ts"`
}

// AuthGap is a stretch of a log that a collection did not get to.
type AuthGap struct {
	FromUnix int64 `json:"from_unix"`
	ToUnix   int64 `json:"to_unix"`
	// Cursor is where to go on; "" when that is no longer possible and
	// the gap stays.
	Cursor string `json:"cursor,omitempty"`
	// OthersCursor is where to go on with everything but failed logins,
	// which are read before those; "" when that is done or not possible.
	OthersCursor string `json:"others_cursor,omitempty"`
	Reason       string `json:"reason"`
	// Statuses are of the sources that were finished before the stop.
	Statuses []AuthSourceStatus `json:"statuses,omitempty"`
}

// SaveSource replaces the state of one log of a host.
func (r *AuthEventRepo) SaveSource(ctx context.Context, hostID, projectID string, s *AuthSourceState) error {
	payload, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO host_auth_sources (host_id, source, project_id, watermark_us, read_at_unix, payload)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (host_id, source) DO UPDATE SET
			project_id = excluded.project_id, watermark_us = excluded.watermark_us,
			read_at_unix = excluded.read_at_unix, payload = excluded.payload`,
		hostID, s.Source, projectID, s.WatermarkUs, s.ReadAtUnix, string(payload))
	if err != nil {
		return fmt.Errorf("host_auth_sources: save %s: %w", s.Source, err)
	}
	return nil
}

// Sources returns how far each log of a host was read, by source.
func (r *AuthEventRepo) Sources(ctx context.Context, hostID string) (map[string]*AuthSourceState, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT source, watermark_us, read_at_unix, pruned_before_unix, payload FROM host_auth_sources WHERE host_id = ?`, hostID)
	if err != nil {
		return nil, fmt.Errorf("host_auth_sources: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]*AuthSourceState{}
	for rows.Next() {
		var (
			s       AuthSourceState
			payload string
		)
		if err := rows.Scan(&s.Source, &s.WatermarkUs, &s.ReadAtUnix, &s.PrunedBeforeUnix, &payload); err != nil {
			return nil, fmt.Errorf("host_auth_sources: %w", err)
		}
		if err := json.Unmarshal([]byte(payload), &s); err != nil {
			return nil, fmt.Errorf("host_auth_sources: %s of %s: %w", s.Source, hostID, err)
		}
		out[s.Source] = &s
	}
	return out, rows.Err()
}

// AuthDayCount is how often a kind of event happened on a day.
type AuthDayCount struct {
	// Day is the number of days since 1970, in UTC.
	Day   int64
	Kind  string
	Count int64
}

// AuthTally is a name or address and how often it failed to log in.
type AuthTally struct {
	Value  string
	Count  int64
	LastUs int64
}

// AuthLastLogin is the newest login of a user.
type AuthLastLogin struct {
	User       string
	TsUs       int64
	RemoteIP   string
	RemoteHost string
}

// CountsByDay counts a host's events since sinceUs per day and kind,
// oldest day first. An event in two logs counts once.
func (r *AuthEventRepo) CountsByDay(ctx context.Context, hostID string, sinceUs int64) ([]AuthDayCount, error) {
	return authRows(ctx, r.db, func(rows *sql.Rows, c *AuthDayCount) error { return rows.Scan(&c.Day, &c.Kind, &c.Count) }, `
		SELECT ts_us / 86400000000, kind, SUM(times) FROM host_auth_events
		 WHERE host_id = ? AND ts_us >= ? AND dup_of = ''
		 GROUP BY 1, 2 ORDER BY 1, 2`, hostID, sinceUs)
}

const authFailedWhere = ` FROM host_auth_events
	 WHERE host_id = ? AND kind = 'login_failed' AND ts_us >= ? AND dup_of = ''`

func scanTally(rows *sql.Rows, t *AuthTally) error { return rows.Scan(&t.Value, &t.Count, &t.LastUs) }

// TopFailedRemotes returns the addresses, or host names where there is no
// address, with the most failed logins on a host since sinceUs.
func (r *AuthEventRepo) TopFailedRemotes(ctx context.Context, hostID string, sinceUs int64, limit int) ([]AuthTally, error) {
	return authRows(ctx, r.db, scanTally, `
		SELECT CASE WHEN remote_ip <> '' THEN remote_ip ELSE remote_host END, SUM(times), MAX(ts_us)`+authFailedWhere+`
		   AND (remote_ip <> '' OR remote_host <> '')
		 GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT ?`, hostID, sinceUs, limit)
}

// TopFailedUsers returns the names tried most in failed logins on a host
// since sinceUs. Without private, names that may be passwords are left
// out and only hidden counts the attempts with one.
func (r *AuthEventRepo) TopFailedUsers(ctx context.Context, hostID string, sinceUs int64, limit int, private bool) (top []AuthTally, hidden int64, err error) {
	cond := ` AND username <> ''`
	if !private {
		cond += ` AND name_private = 0`
		if err := r.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(times), 0)`+authFailedWhere+` AND name_private = 1`, hostID, sinceUs).
			Scan(&hidden); err != nil {
			return nil, 0, fmt.Errorf("host_auth_events: hidden names: %w", err)
		}
	}
	top, err = authRows(ctx, r.db, scanTally, `
		SELECT username, SUM(times), MAX(ts_us)`+authFailedWhere+cond+`
		 GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT ?`, hostID, sinceUs, limit)
	return top, hidden, err
}

// LastLogins returns the newest login of each user of a host, newest
// first.
func (r *AuthEventRepo) LastLogins(ctx context.Context, hostID string, limit int) ([]AuthLastLogin, error) {
	return authRows(ctx, r.db, func(rows *sql.Rows, l *AuthLastLogin) error {
		return rows.Scan(&l.User, &l.TsUs, &l.RemoteIP, &l.RemoteHost)
	}, `
		SELECT username, ts_us, remote_ip, remote_host FROM (
			SELECT username, ts_us, remote_ip, remote_host,
			       ROW_NUMBER() OVER (PARTITION BY username ORDER BY ts_us DESC, id DESC) AS nth
			  FROM host_auth_events WHERE host_id = ? AND kind = 'login' AND dup_of = '' AND username <> '') l
		 WHERE nth = 1 ORDER BY ts_us DESC, username LIMIT ?`, hostID, limit)
}

// authRows runs a summary query and scans its rows.
func authRows[T any](ctx context.Context, db *sql.DB, scan func(*sql.Rows, *T) error, query string, args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("host_auth_events: summary: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []T
	for rows.Next() {
		var v T
		if err := scan(rows, &v); err != nil {
			return nil, fmt.Errorf("host_auth_events: summary: %w", err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
