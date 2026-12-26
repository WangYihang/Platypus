package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// The installed-plugin snapshot: what each agent last reported
// installed, kept in host_plugins so the fleet's available updates can
// be listed without asking every agent. A cache only: the server
// decides grants and scope changes on a live list from the agent.

// ReportedPlugin is one plugin as an agent reports it installed.
type ReportedPlugin struct {
	PluginID       string
	Version        string
	PublisherKeyID string
	Granted        []string
	// Scopes is the installed manifest's declared scopes; nil when the
	// agent did not report them.
	Scopes      []pluginbundle.CapabilityScope
	Enabled     bool
	InstalledAt time.Time
}

// PluginVersionCount is how many hosts of a project run one version of
// a plugin signed by one key.
type PluginVersionCount struct {
	PluginID       string
	PublisherKeyID string
	Version        string
	Hosts          int
	// Online is how many of Hosts are online.
	Online int
}

// ReplaceReported writes hostID's reported plugin list: each plugin is
// upserted installed, and every other row of the host still installed
// is marked removed. The rows' config and schema version are kept.
//
// These are two statements and no transaction, which would wait for every other
// write of the database: thousands of hosts that connect at once would do
// so. They concern the rows of one host only. In between, what was removed
// still counts as installed, and if the second one fails, until the host connects again.
func (r *HostPluginRepo) ReplaceReported(ctx context.Context, hostID string, plugins []ReportedPlugin, now time.Time) error {
	if hostID == "" {
		return errors.New("host_plugins: host_id required")
	}
	if err := upsertReported(ctx, r.db, hostID, plugins, now); err != nil {
		return err
	}
	ids := make([]string, 0, len(plugins))
	for _, p := range plugins {
		ids = append(ids, p.PluginID)
	}
	q := `UPDATE host_plugins SET state = 'removed', updated_at = ?, last_error = NULL
	       WHERE host_id = ? AND state = 'installed'`
	args := []any{now.UTC(), hostID}
	if len(ids) > 0 {
		ph, in := inList(ids)
		q += ` AND plugin_id NOT IN (` + ph + `)` //nolint:gosec // G202: placeholders only
		args = append(args, in...)
	}
	_, err := r.db.ExecContext(ctx, q, args...)
	return err
}

// RecordReported upserts one reported plugin of hostID, leaving the
// host's other rows alone.
func (r *HostPluginRepo) RecordReported(ctx context.Context, hostID string, p ReportedPlugin, now time.Time) error {
	if hostID == "" {
		return errors.New("host_plugins: host_id required")
	}
	return upsertReported(ctx, r.db, hostID, []ReportedPlugin{p}, now)
}

// reportedAtOnce is how many plugins go in one statement.
const reportedAtOnce = 1000

// upsertReported stores plugins, of one that is there twice the last. With a
// statement for each, a busy server would hold the write lock for minutes.
func upsertReported(ctx context.Context, tx execer, hostID string, plugins []ReportedPlugin, now time.Time) error {
	last := make(map[string]int, len(plugins))
	for i, p := range plugins {
		last[p.PluginID] = i
	}
	var args []any
	for i, p := range plugins {
		if last[p.PluginID] != i {
			continue
		}
		row, err := reportedValues(hostID, p, now)
		if err != nil {
			return err
		}
		args = append(args, row...)
	}
	const row = `, (?, ?, ?, ?, 'installed', ?, ?, ?, ?, ?, ?)`
	const values = 10
	for some := range slices.Chunk(args, reportedAtOnce*values) {
		//nolint:gosec // G202: placeholders only
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO host_plugins (
				host_id, plugin_id, version, granted_capabilities, state,
				installed_at, updated_at, publisher_key_id, declared_scopes,
				enabled, reported_at_unix
			) VALUES `+strings.Repeat(row, len(some)/values)[2:]+`
			ON CONFLICT(host_id, plugin_id) DO UPDATE SET
				version              = excluded.version,
				granted_capabilities = excluded.granted_capabilities,
				state                = 'installed',
				installed_at         = excluded.installed_at,
				updated_at           = excluded.updated_at,
				last_error           = NULL,
				publisher_key_id     = excluded.publisher_key_id,
				declared_scopes      = excluded.declared_scopes,
				enabled              = excluded.enabled,
				reported_at_unix     = excluded.reported_at_unix`, some...); err != nil {
			return err
		}
	}
	return nil
}

func reportedValues(hostID string, p ReportedPlugin, now time.Time) ([]any, error) {
	if p.PluginID == "" {
		return nil, errors.New("host_plugins: plugin_id required")
	}
	caps, err := encodeStringSlice(p.Granted)
	if err != nil {
		return nil, err
	}
	scopes := ""
	if len(p.Scopes) > 0 {
		b, err := json.Marshal(p.Scopes)
		if err != nil {
			return nil, err
		}
		scopes = string(b)
	}
	var installedAt any
	if !p.InstalledAt.IsZero() {
		installedAt = p.InstalledAt.UTC()
	} else {
		installedAt = now.UTC()
	}
	enabled := 0
	if p.Enabled {
		enabled = 1
	}
	return []any{
		hostID, p.PluginID, p.Version, caps,
		installedAt, now.UTC(), strings.ToLower(p.PublisherKeyID), scopes,
		enabled, now.Unix(),
	}, nil
}

// SetEnabled records that a plugin of hostID was enabled or disabled.
// A plugin with no row is left alone.
func (r *HostPluginRepo) SetEnabled(ctx context.Context, hostID, pluginID string, enabled bool, now time.Time) error {
	v := 0
	if enabled {
		v = 1
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE host_plugins SET enabled = ?, updated_at = ?
		 WHERE host_id = ? AND plugin_id = ?`, v, now.UTC(), hostID, pluginID)
	return err
}

// ReportedByHost is hostID's installed plugins as last reported, by
// plugin id.
func (r *HostPluginRepo) ReportedByHost(ctx context.Context, hostID string) ([]ReportedPlugin, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT plugin_id, version, publisher_key_id, granted_capabilities,
		       declared_scopes, enabled, installed_at
		  FROM host_plugins
		 WHERE host_id = ? AND state = 'installed'
		 ORDER BY plugin_id`, hostID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []ReportedPlugin{}
	for rows.Next() {
		p, err := scanReported(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// scanReported reads one row of ReportedByHost.
func scanReported(row rowScanner) (ReportedPlugin, error) {
	var (
		p       ReportedPlugin
		caps    sql.NullString
		scopes  string
		enabled int64
		at      sql.NullTime
		err     error
	)
	if err = row.Scan(&p.PluginID, &p.Version, &p.PublisherKeyID, &caps, &scopes, &enabled, &at); err != nil {
		return p, err
	}
	if caps.Valid && caps.String != "" {
		if p.Granted, err = decodeStringSlice(caps.String); err != nil {
			return p, err
		}
	}
	if scopes != "" {
		if err = json.Unmarshal([]byte(scopes), &p.Scopes); err != nil {
			return p, err
		}
	}
	p.Enabled = enabled == 1
	if at.Valid {
		p.InstalledAt = at.Time
	}
	return p, nil
}

// ProjectPluginIDs pages the ids of the plugins installed on a project's
// hosts (archived hosts left out), in id order.
func (r *HostPluginRepo) ProjectPluginIDs(ctx context.Context, reach HostReach, projectID string, opts PageOpts) ([]string, string, error) {
	reached, reachArgs := reach.where("h.project_id", "h.id")
	q := `SELECT DISTINCT hp.plugin_id
	        FROM host_plugins hp JOIN hosts h ON h.id = hp.host_id
	       WHERE h.project_id = ? AND h.archived_at IS NULL AND hp.state = 'installed'` + reached
	args := append([]any{projectID}, reachArgs...)
	if opts.Cursor != "" {
		key, err := decodeCursor(opts.Cursor, 1)
		if err != nil {
			return nil, "", err
		}
		q += ` AND hp.plugin_id > ?`
		args = append(args, key[0])
	}
	q += ` ORDER BY hp.plugin_id`
	return queryPage(ctx, r.db, q, args, opts.Size(),
		func(s rowScanner) (string, error) {
			var id string
			err := s.Scan(&id)
			return id, err
		},
		func(id string) []string { return []string{id} })
}

// projectPluginVersionsSelect has whether host h is online for %s.
const (
	projectPluginVersionsSelect = `
		SELECT hp.plugin_id, hp.publisher_key_id, hp.version, COUNT(*),
		       COUNT(CASE WHEN %s THEN 1 END)
		  FROM host_plugins hp JOIN hosts h ON h.id = hp.host_id
		 WHERE h.project_id = ? AND h.archived_at IS NULL AND hp.state = 'installed'
		   AND hp.plugin_id IN (`
	projectPluginVersionsGroup = `
		 GROUP BY hp.plugin_id, hp.publisher_key_id, hp.version
		 ORDER BY hp.plugin_id, hp.publisher_key_id, hp.version`
)

// ProjectPluginVersions counts a project's hosts (archived ones left
// out) by the version and publisher key of each of pluginIDs they run.
// Those online, with a window from onlineAfter, are also counted alone. Ordered by plugin
// id, key id, version.
func (r *HostPluginRepo) ProjectPluginVersions(ctx context.Context, reach HostReach, projectID string, pluginIDs []string, onlineAfter time.Time) ([]PluginVersionCount, error) {
	if len(pluginIDs) == 0 {
		return []PluginVersionCount{}, nil
	}
	ph, in := inList(pluginIDs)
	reached, reachArgs := reach.where("h.project_id", "h.id")
	q := fmt.Sprintf(projectPluginVersionsSelect, r.of.heard(ctx).onlineSQL("h")) + ph + ")" + reached + projectPluginVersionsGroup //nolint:gosec // G202: placeholders only
	rows, err := r.db.QueryContext(ctx, q,
		slices.Concat([]any{onlineAfter.UTC(), projectID}, in, reachArgs)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []PluginVersionCount{}
	for rows.Next() {
		var v PluginVersionCount
		if err := rows.Scan(&v.PluginID, &v.PublisherKeyID, &v.Version, &v.Hosts, &v.Online); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// PluginHost is a host that runs a plugin.
type PluginHost struct{ ID, AgentID, Name string }

// ProjectPluginHosts are at most limit hosts of a project, by agent id
// (archived hosts and hosts without an agent left out), that run pluginID
// signed by keyID at one of versions.
func (r *HostPluginRepo) ProjectPluginHosts(ctx context.Context, reach HostReach, projectID, pluginID, keyID string, versions []string, limit int) ([]PluginHost, error) {
	if len(versions) == 0 || limit <= 0 {
		return []PluginHost{}, nil
	}
	ph, in := inList(versions)
	const sel = `SELECT h.id, h.agent_id, COALESCE(NULLIF(h.primary_alias, ''), h.hostname, '')
	        FROM host_plugins hp JOIN hosts h ON h.id = hp.host_id
	       WHERE h.project_id = ? AND h.archived_at IS NULL AND h.agent_id IS NOT NULL AND h.agent_id <> ''
	         AND hp.state = 'installed' AND hp.plugin_id = ? AND hp.publisher_key_id = ?
	         AND hp.version IN (`
	reached, reachArgs := reach.where("h.project_id", "h.id")
	q := sel + ph + `)` + reached + ` ORDER BY h.agent_id LIMIT ?` //nolint:gosec // G202: placeholders only, values bound via args
	args := slices.Concat([]any{projectID, pluginID, keyID}, in, reachArgs, []any{limit})
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []PluginHost{}
	for rows.Next() {
		var h PluginHost
		if err := rows.Scan(&h.ID, &h.AgentID, &h.Name); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
