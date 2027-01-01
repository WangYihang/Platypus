package storage

import (
	"context"
	"time"
)

// UsageFacts is what the usage statistics are made from (#578).
type UsageFacts struct {
	// Hosts counts the approved hosts seen since.
	Hosts int
	// Systems are their operating systems, as GOOS, each once.
	Systems []string

	Alerts, Inspections, Desktops, Tunnels, MCP, Relay bool
}

// UsageFacts reads what happened since then, over all projects.
func (db *DB) UsageFacts(ctx context.Context, since time.Time) (*UsageFacts, error) {
	since = since.UTC()
	f := &UsageFacts{}
	const seen = `approval_status = 'approved' AND archived_at IS NULL AND last_seen_at >= ?`
	rows, err := db.QueryContext(ctx, `SELECT COALESCE(os, ''), COUNT(*) FROM hosts WHERE `+seen+` GROUP BY 1 ORDER BY 1`, since)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var os string
		var n int
		if err := rows.Scan(&os, &n); err != nil {
			return nil, err
		}
		f.Hosts += n
		f.Systems = append(f.Systems, os)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// By project, as the index of actions is.
	const done = `SELECT 1 FROM projects p WHERE EXISTS (
		SELECT 1 FROM activities a WHERE a.project_id = p.id AND a.action = ? AND a.at >= ? AND a.outcome = 'success')`
	for _, q := range []struct {
		into  *bool
		query string
		args  []any
	}{
		{&f.Alerts, `SELECT 1 FROM alert_channels WHERE enabled = 1`, nil},
		{&f.Inspections, `SELECT 1 FROM inspection_runs WHERE started_at >= ?`, []any{since.UnixMilli()}},
		{&f.Desktops, done, []any{"desktop.open", since}},
		{&f.Tunnels, done, []any{"tunnel.open", since}},
		{&f.MCP, `SELECT 1 FROM auth_tokens WHERE COALESCE(mcp_client, '') <> '' AND last_used_at >= ?`, []any{since}},
		{&f.Relay, `SELECT 1 FROM host_relay r JOIN hosts ON hosts.id = r.host_id WHERE r.next_agent_id <> '' AND ` + seen, []any{since}},
	} {
		if *q.into, err = db.any(ctx, q.query, q.args...); err != nil {
			return nil, err
		}
	}
	return f, nil
}

// any reports whether query finds a row.
func (db *DB) any(ctx context.Context, query string, args ...any) (bool, error) {
	rows, err := db.QueryContext(ctx, query+" LIMIT 1", args...)
	if err != nil {
		return false, err
	}
	defer func() { _ = rows.Close() }()
	return rows.Next(), rows.Err()
}
