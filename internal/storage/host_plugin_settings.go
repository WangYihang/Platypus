package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// HostPluginSettings are the settings of a plugin on a host
// (docs/design/plugin-secrets.md). Settings names secrets by id and never has
// their values.
type HostPluginSettings struct {
	HostID        string
	PluginID      string
	Settings      json.RawMessage
	SchemaVersion int
	MayDo         PluginMayDo
	UpdatedBy     string
	UpdatedAt     time.Time
}

// PluginMayDo is whose plugin it is and what it can do on a host.
type PluginMayDo struct {
	PublisherKeyID string                         `json:"publisher_key_id"`
	Granted        []string                       `json:"granted"`
	Scopes         []pluginbundle.CapabilityScope `json:"scopes"`
}

type HostPluginSettingsRepo struct{ db *Pool }

func (db *DB) HostPluginSettings() *HostPluginSettingsRepo {
	return &HostPluginSettingsRepo{db: db.Pool}
}

const hostPluginSettingsSelect = `
	SELECT s.host_id, s.plugin_id, s.settings, s.schema_version, s.may_do, s.updated_by, s.updated_at
	  FROM host_plugin_settings s `

// Save stores the settings in the place of those that the plugin had there.
func (r *HostPluginSettingsRepo) Save(ctx context.Context, in *HostPluginSettings) error {
	mayDo, err := json.Marshal(in.MayDo)
	if err != nil {
		return err
	}
	_, err = checkedExec(ctx, r.db, `
		INSERT INTO host_plugin_settings (host_id, plugin_id, settings, schema_version, may_do, updated_by, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(host_id, plugin_id) DO UPDATE SET
			settings       = excluded.settings,
			schema_version = excluded.schema_version,
			may_do         = excluded.may_do,
			updated_by     = excluded.updated_by,
			updated_at     = excluded.updated_at`,
		in.HostID, in.PluginID, string(in.Settings), in.SchemaVersion, string(mayDo), in.UpdatedBy, in.UpdatedAt.UnixMilli())
	return err
}

// Get returns nil without settings.
func (r *HostPluginSettingsRepo) Get(ctx context.Context, hostID, pluginID string) (*HostPluginSettings, error) {
	s, err := scanHostPluginSettings(r.db.QueryRowContext(ctx, hostPluginSettingsSelect+`WHERE s.host_id = ? AND s.plugin_id = ?`, hostID, pluginID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return s, err
}

// OfHost lists the settings of the plugins of a host.
func (r *HostPluginSettingsRepo) OfHost(ctx context.Context, hostID string) ([]*HostPluginSettings, error) {
	return r.list(ctx, `WHERE s.host_id = ? ORDER BY s.plugin_id`, hostID)
}

// WithSecrets lists the settings in a project that name a secret.
func (r *HostPluginSettingsRepo) WithSecrets(ctx context.Context, projectID string) ([]*HostPluginSettings, error) {
	return r.list(ctx, `JOIN hosts h ON h.id = s.host_id WHERE h.project_id = ? AND s.settings LIKE '%$secret%' ORDER BY s.host_id, s.plugin_id`, projectID)
}

func (r *HostPluginSettingsRepo) list(ctx context.Context, where, arg string) ([]*HostPluginSettings, error) {
	rows, err := r.db.QueryContext(ctx, hostPluginSettingsSelect+where, arg)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*HostPluginSettings
	for rows.Next() {
		s, err := scanHostPluginSettings(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// Delete removes the settings of a plugin that is gone from the host.
func (r *HostPluginSettingsRepo) Delete(ctx context.Context, hostID, pluginID string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM host_plugin_settings WHERE host_id = ? AND plugin_id = ?`, hostID, pluginID)
	return err
}

func scanHostPluginSettings(row rowScanner) (*HostPluginSettings, error) {
	var (
		s               HostPluginSettings
		settings, mayDo string
		at              int64
	)
	if err := row.Scan(&s.HostID, &s.PluginID, &settings, &s.SchemaVersion, &mayDo, &s.UpdatedBy, &at); err != nil {
		return nil, err
	}
	s.Settings, s.UpdatedAt = json.RawMessage(settings), time.UnixMilli(at).UTC()
	return &s, json.Unmarshal([]byte(mayDo), &s.MayDo)
}
