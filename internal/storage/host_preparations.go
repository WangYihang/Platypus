package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

// Kinds of a HostPreparation.
const (
	PreparationFirst   = "first"
	PreparationUpgrade = "upgrade"
)

const (
	// PreparationsKept is how many rounds of a host are kept.
	PreparationsKept = 5
	// PreparationStale is how old a round that is not over may be to count
	// as running. Its writer renews it more often.
	PreparationStale = 30 * time.Second
	// attemptsKept is how many attempts of a plugin a round keeps.
	attemptsKept = 5
)

// HostPreparation is a round in which the server installs plugins on a host.
// All times are Unix milliseconds of the server, 0 for not yet.
type HostPreparation struct {
	ID, HostID, ProjectID, Kind string
	// Writer is the link of the agent that writes the round. Another link
	// takes it over (Take).
	Writer                        string
	StartedAt, UpdatedAt, EndedAt int64
	// Total, Done and Failed count plugins. Count sets them.
	Total, Done, Failed int
	// Seq goes up with every change of a plugin, over all rounds of the host.
	Seq int64
	// HostName is there in Recent only.
	HostName string
	PreparationBody
}

// PreparationBody is what no query looks at.
type PreparationBody struct {
	// ResumedAt is when the round last began or went on, and EarlierMS how
	// long it ran before.
	ResumedAt int64 `json:"resumed_at"`
	EarlierMS int64 `json:"earlier_ms,omitempty"`
	// Plugins are the attempts, in their order. Those of the first attempt
	// are there from the beginning.
	Plugins []PreparedPlugin `json:"plugins"`
}

// PreparedPlugin is one attempt to install a plugin.
type PreparedPlugin struct {
	Seq     int64  `json:"seq"`
	ID      string `json:"id"`
	Version string `json:"version"`
	Group   string `json:"group"`
	Bytes   int64  `json:"bytes"`
	Attempt int    `json:"attempt"`
	// ReceivedAt is when the agent had every byte.
	StartedAt  int64 `json:"started_at,omitempty"`
	ReceivedAt int64 `json:"received_at,omitempty"`
	EndedAt    int64 `json:"ended_at,omitempty"`
	// Code is set if it failed, and Error says more, if there is more.
	Code  string `json:"code,omitempty"`
	Error string `json:"error,omitempty"`
	// Moot: the plugin does not count any more. It was removed, or installed
	// otherwise.
	Moot bool `json:"moot,omitempty"`
}

// Installed says that the attempt succeeded.
func (a *PreparedPlugin) Installed() bool { return a.EndedAt > 0 && a.Code == "" }

// Last are the last attempts of the plugins that count, in the order in which
// the plugins came first.
func (p *HostPreparation) Last() []*PreparedPlugin {
	at := map[string]int{}
	var out []*PreparedPlugin
	for i := range p.Plugins {
		a := &p.Plugins[i]
		if n, ok := at[a.ID]; ok {
			out[n] = a
			continue
		}
		at[a.ID] = len(out)
		out = append(out, a)
	}
	return slices.DeleteFunc(out, func(a *PreparedPlugin) bool { return a.Moot })
}

// Count sets the counts from the plugins.
func (p *HostPreparation) Count() {
	last := p.Last()
	p.Total, p.Done, p.Failed = len(last), 0, 0
	for _, a := range last {
		switch {
		case a.Installed():
			p.Done++
		case a.Code != "":
			p.Failed++
		}
	}
}

// Trim forgets all but the newest attempts of each plugin.
func (p *HostPreparation) Trim() {
	n := map[string]int{}
	for i := range slices.Backward(p.Plugins) {
		n[p.Plugins[i].ID]++
		if n[p.Plugins[i].ID] > attemptsKept {
			p.Plugins[i].ID = ""
		}
	}
	p.Plugins = slices.DeleteFunc(p.Plugins, func(a PreparedPlugin) bool { return a.ID == "" })
}

// Running says that the round is not over and is being written.
func (p *HostPreparation) Running(now time.Time) bool {
	return p.EndedAt == 0 && now.Sub(time.UnixMilli(p.UpdatedAt)) < PreparationStale
}

// HostPreparationsRepo stores the rounds.
type HostPreparationsRepo struct{ db *sql.DB }

// HostPreparations returns the repo handle.
func (db *DB) HostPreparations() *HostPreparationsRepo { return &HostPreparationsRepo{db: db.DB} }

const (
	preparationHead    = "id, host_id, project_id, kind, writer, started_at, updated_at, ended_at, total, done, failed, seq"
	preparationColumns = preparationHead + ", body"
	preparationNamed   = preparationHead + ", (SELECT COALESCE(NULLIF(primary_alias, ''), hostname, '') FROM hosts WHERE id = host_id)"
)

// Save writes p, and reports whether p.Writer still has the round.
func (r *HostPreparationsRepo) Save(ctx context.Context, p *HostPreparation) (bool, error) {
	body, err := json.Marshal(p.PreparationBody)
	if err != nil {
		return false, err
	}
	res, err := r.db.ExecContext(ctx, `INSERT INTO host_preparations (`+preparationColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET updated_at = excluded.updated_at, ended_at = excluded.ended_at, total = excluded.total,
			done = excluded.done, failed = excluded.failed, seq = excluded.seq, body = excluded.body
		WHERE host_preparations.writer = excluded.writer`,
		p.ID, p.HostID, p.ProjectID, p.Kind, p.Writer, p.StartedAt, p.UpdatedAt, p.EndedAt, p.Total, p.Done, p.Failed, p.Seq, string(body))
	if err != nil {
		return false, fmt.Errorf("host_preparations: save: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// Take makes writer the one that writes a round.
func (r *HostPreparationsRepo) Take(ctx context.Context, id, writer string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE host_preparations SET writer = ? WHERE id = ?`, writer, id)
	return err
}

// Prune forgets all but the newest rounds of a host.
func (r *HostPreparationsRepo) Prune(ctx context.Context, hostID string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM host_preparations WHERE host_id = ? AND id NOT IN (
		SELECT id FROM host_preparations WHERE host_id = ? ORDER BY started_at DESC, id DESC LIMIT ?)`, hostID, hostID, PreparationsKept)
	return err
}

// List returns the rounds of a host, the newest first.
func (r *HostPreparationsRepo) List(ctx context.Context, hostID string) ([]*HostPreparation, error) {
	return r.query(ctx, preparationColumns, `host_id = ? ORDER BY started_at DESC, id DESC LIMIT ?`, hostID, PreparationsKept)
}

// Latest returns the newest round of a host, or nil.
func (r *HostPreparationsRepo) Latest(ctx context.Context, hostID string) (*HostPreparation, error) {
	out, err := r.query(ctx, preparationColumns, `host_id = ? ORDER BY started_at DESC, id DESC LIMIT 1`, hostID)
	if err != nil || len(out) == 0 {
		return nil, err
	}
	return out[0], nil
}

// newestOfHost keeps the newest round of each host.
const newestOfHost = `NOT EXISTS (SELECT 1 FROM host_preparations n WHERE n.host_id = host_preparations.host_id
	AND (n.started_at > host_preparations.started_at OR (n.started_at = host_preparations.started_at AND n.id > host_preparations.id)))`

// Current returns the newest rounds of these hosts, by host, that run or have
// a plugin that failed. They have no plugins.
func (r *HostPreparationsRepo) Current(ctx context.Context, hostIDs []string, now time.Time) (map[string]*HostPreparation, error) {
	out := map[string]*HostPreparation{}
	if len(hostIDs) == 0 {
		return out, nil
	}
	in, args := inList(hostIDs)
	rows, err := r.query(ctx, preparationHead, `host_id IN (`+in+`) AND ((ended_at = 0 AND updated_at > ?) OR (ended_at > 0 AND failed > 0)) AND `+newestOfHost,
		append(args, now.Add(-PreparationStale).UnixMilli())...)
	for _, p := range rows {
		out[p.HostID] = p
	}
	return out, err
}

// Recent returns the newest round of each host of a project that reach has,
// the last written first, and at most limit. They have no plugins.
func (r *HostPreparationsRepo) Recent(ctx context.Context, reach HostReach, projectID string, limit int) ([]*HostPreparation, error) {
	reached, args := reach.ofRows("host_preparations")
	return r.query(ctx, preparationNamed, `project_id = ? AND host_id IN (SELECT id FROM hosts WHERE archived_at IS NULL AND approval_status = 'approved')`+
		reached+` AND `+newestOfHost+` ORDER BY updated_at DESC, id DESC LIMIT ?`, append(append([]any{projectID}, args...), limit)...)
}

// Settle says that a plugin that failed was installed on or removed from the
// host otherwise.
func (r *HostPreparationsRepo) Settle(ctx context.Context, hostID, pluginID string) error {
	p, err := r.Latest(ctx, hostID)
	if err != nil || p == nil || p.EndedAt == 0 {
		return err
	}
	i := slices.IndexFunc(p.Last(), func(a *PreparedPlugin) bool { return a.ID == pluginID && a.Code != "" })
	if i < 0 {
		return nil
	}
	p.Last()[i].Moot = true
	p.Count()
	_, err = r.Save(ctx, p)
	return err
}

func (r *HostPreparationsRepo) query(ctx context.Context, columns, where string, args ...any) ([]*HostPreparation, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+columns+` FROM host_preparations WHERE `+where, args...) //nolint:gosec // G202: constant fragments, values bound
	if err != nil {
		return nil, fmt.Errorf("host_preparations: list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []*HostPreparation
	for rows.Next() {
		var (
			p    HostPreparation
			body string
		)
		to := []any{
			&p.ID, &p.HostID, &p.ProjectID, &p.Kind, &p.Writer, &p.StartedAt, &p.UpdatedAt, &p.EndedAt,
			&p.Total, &p.Done, &p.Failed, &p.Seq,
		}
		switch columns {
		case preparationColumns:
			to = append(to, &body)
		case preparationNamed:
			to = append(to, &p.HostName)
		}
		if err := rows.Scan(to...); err != nil {
			return nil, fmt.Errorf("host_preparations: scan: %w", err)
		}
		if body != "" {
			err = errors.Join(err, json.Unmarshal([]byte(body), &p.PreparationBody))
		}
		out = append(out, &p)
	}
	return out, errors.Join(err, rows.Err())
}
