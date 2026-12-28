package plugin

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/pkg/version"
)

// PluginRow is the SELECT-friendly shape returned by Search / Get.
// Differs from IndexEntry only in that capabilities + tags are
// already-decoded slices instead of raw JSON strings.
type PluginRow struct {
	PluginID       string `json:"plugin_id"`
	Version        string `json:"version"`
	Name           string `json:"name"`
	Author         string `json:"author"`
	License        string `json:"license"`
	Homepage       string `json:"homepage"`
	Description    string `json:"description"`
	LatestVersion  string `json:"latest_version"`
	PublisherKeyID string `json:"publisher_key_id"`
	WasmURL        string `json:"wasm_url"`
	SignatureURL   string `json:"signature_url"`
	ManifestURL    string `json:"manifest_url,omitempty"`
	WasmSHA256Hex  string `json:"wasm_sha256_hex"`
	// ManifestSHA256Hex is empty when the index does not give it.
	ManifestSHA256Hex string   `json:"manifest_sha256_hex,omitempty"`
	Capabilities      []string `json:"capabilities" extensions:"x-nullable"`
	Tags              []string `json:"tags,omitempty"`
	FetchedAtUnix     int64    `json:"fetched_at_unix"`
	// Translations of the name and the description are by language code, such
	// as zh.
	Translations map[string]pluginbundle.ManifestText `json:"translations,omitempty"`

	// ConfigSchema, ConfigDefaults, ConfigSecretFields, and
	// ConfigSchemaVersion surface the manifest's config block so the
	// web UI can make a form of it. All four are absent for plugins
	// without a config block. The server does not check a
	// configuration against the schema.
	ConfigSchema        json.RawMessage `json:"config_schema,omitempty" swaggertype:"object"`
	ConfigDefaults      json.RawMessage `json:"config_defaults,omitempty" swaggertype:"object"`
	ConfigSecretFields  []string        `json:"config_secret_fields,omitempty"`
	ConfigSchemaVersion int             `json:"config_schema_version,omitempty"`

	// PublisherPubkey is the minisign public key the agent verifies the wasm
	// with. Empty for old index files, which cannot be installed. Never on the
	// wire.
	PublisherPubkey []byte `json:"-"`
}

// Search returns the latest version of every plugin whose name, id or
// description contains q (case-insensitive), in any language. q="" returns everything. Result is
// sorted by name for deterministic UI rendering.
func (c *Catalog) Search(ctx context.Context, q string) ([]PluginRow, error) {
	rows, err := c.db.QueryContext(ctx, `
		SELECT plugin_id, version, name, author, license, homepage,
		       description, latest_version, publisher_key_id,
		       wasm_url, signature_url, manifest_url, wasm_sha256_hex, manifest_sha256_hex,
		       capabilities_json, tags_json, fetched_at_unix,
		       publisher_pubkey, translations_json
		  FROM marketplace_plugin_versions
		 WHERE version = latest_version
		 ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out, err := collectRows(rows)
	q = strings.ToLower(q)
	return slices.DeleteFunc(out, func(r PluginRow) bool { return !r.contains(q) }), err
}

// contains reports whether the lower-case q is in a text of r.
func (r *PluginRow) contains(q string) bool {
	texts := []string{r.Name, r.PluginID, r.Description}
	for _, t := range r.Translations {
		texts = append(texts, t.Name, t.Description)
	}
	return slices.ContainsFunc(texts, func(s string) bool { return strings.Contains(strings.ToLower(s), q) })
}

// Versions returns every cached version of one plugin id, sorted
// newest first by semantic versioning.
func (c *Catalog) Versions(ctx context.Context, pluginID string) ([]PluginRow, error) {
	rows, err := c.db.QueryContext(ctx, `
		SELECT plugin_id, version, name, author, license, homepage,
		       description, latest_version, publisher_key_id,
		       wasm_url, signature_url, manifest_url, wasm_sha256_hex, manifest_sha256_hex,
		       capabilities_json, tags_json, fetched_at_unix,
		       publisher_pubkey, translations_json
		  FROM marketplace_plugin_versions
		 WHERE plugin_id = ?`, pluginID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out, err := collectRows(rows)
	slices.SortFunc(out, func(a, b PluginRow) int { return version.Compare(b.Version, a.Version) })
	return out, err
}

// Get returns one specific (plugin_id, version). The (false, nil)
// "no such row" case is the common one for an operator pasting a
// stale link.
func (c *Catalog) Get(ctx context.Context, pluginID, version string) (PluginRow, bool, error) {
	row := c.db.QueryRowContext(ctx, `
		SELECT plugin_id, version, name, author, license, homepage,
		       description, latest_version, publisher_key_id,
		       wasm_url, signature_url, manifest_url, wasm_sha256_hex, manifest_sha256_hex,
		       capabilities_json, tags_json, fetched_at_unix,
		       publisher_pubkey, translations_json
		  FROM marketplace_plugin_versions
		 WHERE plugin_id = ? AND version = ?`, pluginID, version)
	r, err := scanRow(row.Scan)
	if err == sql.ErrNoRows {
		return PluginRow{}, false, nil
	}
	if err != nil {
		return PluginRow{}, false, err
	}
	return r, true, nil
}

// Withdrawn are the versions of pluginID that the index has withdrawn, with
// the reasons.
func (c *Catalog) Withdrawn(ctx context.Context, pluginID string) (map[string]string, error) {
	rows, err := c.db.QueryContext(ctx, `SELECT version, reason FROM marketplace_withdrawn WHERE plugin_id = ?`, pluginID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var version, reason string
		if err := rows.Scan(&version, &reason); err != nil {
			return nil, err
		}
		out[version] = reason
	}
	return out, rows.Err()
}

// LastRefresh is the single-row "when did the catalog sync last?"
// readout the operator UI shows in the Marketplace tab header.
type RefreshStatus struct {
	IndexURL        string `json:"index_url"`
	LastFetchedUnix int64  `json:"last_fetched_unix"`
	LastStatus      string `json:"last_status"`
	LastError       string `json:"last_error,omitempty"`
	PluginCount     int    `json:"plugin_count"`
	// SignedAt is when the signed index that is in use was made, 0 when the
	// index has no signature.
	SignedAt int64 `json:"signed_at_unix,omitempty"`
}

func (c *Catalog) LastRefresh(ctx context.Context) (RefreshStatus, bool, error) {
	row := c.db.QueryRowContext(ctx, `
		SELECT index_url, last_fetched_unix, last_status, last_error, plugin_count, COALESCE(generated_at_unix, 0)
		  FROM marketplace_index_refreshes LEFT JOIN marketplace_signed_indexes USING (index_url)
		 ORDER BY last_fetched_unix DESC
		 LIMIT 1`)
	var rs RefreshStatus
	err := row.Scan(&rs.IndexURL, &rs.LastFetchedUnix, &rs.LastStatus, &rs.LastError, &rs.PluginCount, &rs.SignedAt)
	if err == sql.ErrNoRows {
		return RefreshStatus{}, false, nil
	}
	if err != nil {
		return RefreshStatus{}, false, err
	}
	return rs, true, nil
}

// scanRow / collectRows centralise the SELECT field mapping +
// capabilities/tags JSON unmarshal so each per-query function
// stays a few lines.
func scanRow(scan func(...any) error) (PluginRow, error) {
	var (
		r        PluginRow
		capsJSON string
		tagsJSON string

		translationsJSON string
	)
	if err := scan(
		&r.PluginID, &r.Version, &r.Name, &r.Author, &r.License, &r.Homepage,
		&r.Description, &r.LatestVersion, &r.PublisherKeyID,
		&r.WasmURL, &r.SignatureURL, &r.ManifestURL, &r.WasmSHA256Hex, &r.ManifestSHA256Hex,
		&capsJSON, &tagsJSON, &r.FetchedAtUnix,
		&r.PublisherPubkey, &translationsJSON,
	); err != nil {
		return PluginRow{}, err
	}
	if strings.TrimSpace(capsJSON) != "" {
		_ = json.Unmarshal([]byte(capsJSON), &r.Capabilities)
	}
	if strings.TrimSpace(tagsJSON) != "" {
		_ = json.Unmarshal([]byte(tagsJSON), &r.Tags)
	}
	_ = json.Unmarshal([]byte(translationsJSON), &r.Translations)
	return r, nil
}

func collectRows(rows *sql.Rows) ([]PluginRow, error) {
	var out []PluginRow
	for rows.Next() {
		r, err := scanRow(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
