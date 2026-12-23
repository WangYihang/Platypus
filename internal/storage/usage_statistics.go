package storage

import (
	"context"
	"slices"
	"time"
)

// UsageFacts is what the usage statistics are made from (#576).
type UsageFacts struct {
	// Hosts counts the approved hosts seen since.
	Hosts int
	// Systems are their systems, "os/arch", each once.
	Systems []string
	// AgentVersions are the versions of their agents, each once.
	AgentVersions []string

	AlertChannels, Inspections, Recordings, MCP bool
}

// UsageFacts reads what happened since then, over all projects.
func (db *DB) UsageFacts(ctx context.Context, since time.Time) (*UsageFacts, error) {
	since = since.UTC()
	f := &UsageFacts{}
	rows, err := db.QueryContext(ctx, `
		SELECT COALESCE(os, ''), COALESCE(arch, ''), COALESCE(build_version, ''), COUNT(*) FROM hosts
		WHERE approval_status = 'approved' AND archived_at IS NULL AND last_seen_at >= ?
		GROUP BY 1, 2, 3 ORDER BY 1, 2, 3`, since)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var os, arch, version string
		var n int
		if err := rows.Scan(&os, &arch, &version, &n); err != nil {
			return nil, err
		}
		f.Hosts += n
		f.Systems = append(f.Systems, os+"/"+arch)
		f.AgentVersions = append(f.AgentVersions, version)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	f.Systems = unique(f.Systems)
	f.AgentVersions = unique(f.AgentVersions)

	for _, q := range []struct {
		into  *bool
		query string
		args  []any
	}{
		{&f.AlertChannels, `SELECT 1 FROM alert_channels WHERE enabled = 1`, nil},
		{&f.Inspections, `SELECT 1 FROM inspection_runs WHERE started_at >= ?`, []any{since.UnixMilli()}},
		{&f.Recordings, `SELECT 1 FROM terminal_recordings WHERE started_at >= ?`, []any{since}},
		{&f.MCP, `SELECT 1 FROM auth_tokens WHERE COALESCE(mcp_client, '') <> '' AND last_used_at >= ?`, []any{since}},
	} {
		if *q.into, err = db.any(ctx, q.query, q.args...); err != nil {
			return nil, err
		}
	}
	return f, nil
}

// HasHost reports whether any project has an approved host.
func (db *DB) HasHost(ctx context.Context) (bool, error) {
	return db.any(ctx, `SELECT 1 FROM hosts WHERE approval_status = 'approved'`)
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

func unique(s []string) []string {
	slices.Sort(s)
	return slices.Compact(s)
}
