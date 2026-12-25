package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// PluginInstallBlock records that the server refused to put a plugin
// version on an agent because the agent cannot run it. See
// migration 000038.
type PluginInstallBlock struct {
	AgentID   string
	PluginID  string
	Version   string
	Reason    string
	Missing   []string
	Source    string
	CreatedAt int64 // unix ms
	UpdatedAt int64 // unix ms
}

// Plugin install block sources.
const (
	BlockSourceReconcile   = "reconcile"
	BlockSourceManual      = "manual"
	BlockSourceMarketplace = "marketplace"
	BlockSourceSystem      = "system"
)

// PluginInstallBlocks returns the repo.
func (db *DB) PluginInstallBlocks() *PluginInstallBlockRepo {
	return &PluginInstallBlockRepo{db: db.DB}
}

// PluginInstallBlockRepo persists plugin_install_blocks.
type PluginInstallBlockRepo struct{ db *sql.DB }

// Record upserts the block for (agent, plugin). It returns true when
// the row is new or its version or reason changed, i.e. when the
// caller should log it; a repeat of the same refusal returns false.
func (r *PluginInstallBlockRepo) Record(ctx context.Context, b PluginInstallBlock, now time.Time) (bool, error) {
	if b.AgentID == "" || b.PluginID == "" {
		return false, errors.New("plugin_install_blocks: agent_id and plugin_id required")
	}
	missing, err := json.Marshal(nonNilStrings(b.Missing))
	if err != nil {
		return false, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	var curVersion, curReason string
	err = tx.QueryRowContext(ctx,
		`SELECT version, reason FROM plugin_install_blocks WHERE agent_id = ? AND plugin_id = ?`,
		b.AgentID, b.PluginID).Scan(&curVersion, &curReason)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return false, err
	}
	changed := errors.Is(err, sql.ErrNoRows) || curVersion != b.Version || curReason != b.Reason
	ms := now.UnixMilli()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO plugin_install_blocks
		  (agent_id, plugin_id, version, reason, missing, source, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(agent_id, plugin_id) DO UPDATE SET
		  version    = excluded.version,
		  reason     = excluded.reason,
		  missing    = excluded.missing,
		  source     = excluded.source,
		  created_at = CASE WHEN plugin_install_blocks.version = excluded.version
		                    THEN plugin_install_blocks.created_at ELSE excluded.created_at END,
		  updated_at = excluded.updated_at`,
		b.AgentID, b.PluginID, b.Version, b.Reason, string(missing), b.Source, ms, ms,
	); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return changed, nil
}

// Clear deletes the block for (agent, plugin), if any. It returns true
// when a row was deleted.
func (r *PluginInstallBlockRepo) Clear(ctx context.Context, agentID, pluginID string) (bool, error) {
	res, err := r.db.ExecContext(ctx,
		`DELETE FROM plugin_install_blocks WHERE agent_id = ? AND plugin_id = ?`, agentID, pluginID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// DeleteMany deletes the blocks for (agent, plugin) across every
// pluginID in one statement, and returns how many rows were removed.
// Empty pluginIDs is a no-op. Used by the connect-time reconciler to
// clear stale refusals without a DELETE per installed plugin.
func (r *PluginInstallBlockRepo) DeleteMany(ctx context.Context, agentID string, pluginIDs []string) (int64, error) {
	if agentID == "" || len(pluginIDs) == 0 {
		return 0, nil
	}
	placeholders := make([]string, len(pluginIDs))
	args := make([]any, 0, len(pluginIDs)+1)
	args = append(args, agentID)
	for i, id := range pluginIDs {
		placeholders[i] = "?"
		args = append(args, id)
	}
	//nolint:gosec // G202: literal fragments + "?" placeholders, values bound via args
	q := `DELETE FROM plugin_install_blocks WHERE agent_id = ? AND plugin_id IN (` +
		strings.Join(placeholders, ",") + `)`
	res, err := r.db.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ListByAgent returns the agent's blocks ordered by plugin id.
func (r *PluginInstallBlockRepo) ListByAgent(ctx context.Context, agentID string) ([]PluginInstallBlock, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT agent_id, plugin_id, version, reason, missing, source, created_at, updated_at
		  FROM plugin_install_blocks WHERE agent_id = ? ORDER BY plugin_id`, agentID)
	if err != nil {
		return nil, err
	}
	return scanBlocks(rows)
}

// All returns the blocks of every agent.
func (r *PluginInstallBlockRepo) All(ctx context.Context) ([]PluginInstallBlock, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT agent_id, plugin_id, version, reason, missing, source, created_at, updated_at FROM plugin_install_blocks`)
	if err != nil {
		return nil, err
	}
	return scanBlocks(rows)
}

// ListByProject returns the blocks of every live (not archived) host
// in the project, ordered by agent then plugin id. Blocks of agents
// with no host row in the project are left out.
func (r *PluginInstallBlockRepo) ListByProject(ctx context.Context, reach HostReach, projectID string) ([]PluginInstallBlock, error) {
	reached, args := reach.where("h.project_id", "h.id")
	//nolint:gosec // G202: constant fragments, values bound
	rows, err := r.db.QueryContext(ctx, `
		SELECT b.agent_id, b.plugin_id, b.version, b.reason, b.missing, b.source, b.created_at, b.updated_at
		  FROM plugin_install_blocks b
		  JOIN hosts h ON h.agent_id = b.agent_id
		 WHERE h.project_id = ? AND h.archived_at IS NULL`+reached+`
		 ORDER BY b.agent_id, b.plugin_id`, append([]any{projectID}, args...)...)
	if err != nil {
		return nil, err
	}
	return scanBlocks(rows)
}

func scanBlocks(rows *sql.Rows) ([]PluginInstallBlock, error) {
	defer func() { _ = rows.Close() }()
	out := []PluginInstallBlock{}
	for rows.Next() {
		var (
			b       PluginInstallBlock
			missing string
		)
		if err := rows.Scan(&b.AgentID, &b.PluginID, &b.Version, &b.Reason, &missing,
			&b.Source, &b.CreatedAt, &b.UpdatedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(missing), &b.Missing); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
