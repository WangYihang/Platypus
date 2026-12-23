// Package plugin (server-side) caches the marketplace index repo
// (com.platypus.platypus-plugins-style git tree) into SQLite so the
// operator UI can browse / search without round-tripping to GitHub
// per click, and so the per-agent install flow can fetch the
// matching wasm + signature URLs deterministically.
//
// The cache is one-direction: the index repo is the source of truth,
// the catalog is a denormalised SELECT-friendly mirror. Refreshes
// happen on a periodic worker (RefreshLoop) plus on explicit
// operator-triggered refresh via the REST endpoint.
//
// The "index format" the catalog expects is the JSON file the index
// repo's CI generates from the per-plugin manifests; see
// docs/plugins/AUTHORS.md (Marketplace section) for the contract.
// Format is simple enough that the server doesn't need a
// platypus-plugins SDK — encoding/json + this struct set is
// sufficient.
package plugin

import (
	"context"
	"database/sql"
	b64 "encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// base64Std is a tiny alias kept readable at the call site —
// `base64Std.DecodeString` reads cleaner than spelling out
// `base64.StdEncoding.DecodeString` inline in the Refresh loop.
var base64Std = b64.StdEncoding

// IndexEntry is the per-version row the index.json publishes. One
// plugin contributes one entry per published version.
type IndexEntry struct {
	PluginID       string   `json:"plugin_id"`
	Version        string   `json:"version"`
	Name           string   `json:"name"`
	Author         string   `json:"author,omitempty"`
	License        string   `json:"license,omitempty"`
	Homepage       string   `json:"homepage,omitempty"`
	Description    string   `json:"description,omitempty"`
	LatestVersion  string   `json:"latest_version"`
	PublisherKeyID string   `json:"publisher_key_id"`
	WasmURL        string   `json:"wasm_url"`
	SignatureURL   string   `json:"signature_url"`
	ManifestURL    string   `json:"manifest_url,omitempty"`
	WasmSHA256Hex  string   `json:"wasm_sha256_hex"`
	Capabilities   []string `json:"capabilities"`
	Tags           []string `json:"tags,omitempty"`

	// PublisherPubkeyB64 is the base64 of the publisher's minisign
	// .pub file. Optional in the index format for backward compat;
	// when absent the install_marketplace REST endpoint refuses to
	// install (the agent can't verify the signature without it).
	PublisherPubkeyB64 string `json:"publisher_pubkey_b64,omitempty"`
}

// Index is the top-level shape of index.json.
type Index struct {
	GeneratedAt int64        `json:"generated_at_unix"`
	Plugins     []IndexEntry `json:"plugins"`
}

// Catalog wraps the SQLite tables. Constructed once at server
// startup with the live *sql.DB from internal/storage. Methods are
// goroutine-safe (sqlite handles its own locking).
type Catalog struct {
	db         *sql.DB
	indexURL   string
	httpClient *http.Client
	now        func() time.Time
	// systemKey is the key file of the server's system bundle.
	systemKey []byte
}

// New constructs a Catalog. indexURL points at the public index.json;
// empty means "no index configured": Refresh then clears the cache.
func New(db *sql.DB, indexURL string) *Catalog {
	return &Catalog{
		db:         db,
		indexURL:   indexURL,
		httpClient: &http.Client{},
		now:        time.Now,
	}
}

// WithHTTPClient makes Refresh fetch the index with client.
func (c *Catalog) WithHTTPClient(client *http.Client) *Catalog {
	c.httpClient = client
	return c
}

// WithSystemKey lets the index list built-in ids signed with key, the key
// file of the server's system bundle (pluginbundle.MaySignID).
func (c *Catalog) WithSystemKey(key []byte) *Catalog {
	c.systemKey = key
	return c
}

// Configured says whether there is an index to refresh from.
func (c *Catalog) Configured() bool { return c.indexURL != "" }

// RefreshLoop runs Refresh on a kick-start tick and then every
// `interval` until ctx is cancelled. Errors are logged via the
// recordRefresh status row (`marketplace_refresh_status` table) so
// the operator UI can surface them via GET /marketplace/status —
// the loop never propagates an error up that would kill the
// goroutine. A wedged upstream index doesn't take the worker down.
//
// With no indexURL, or interval 0 (no periodic refresh), it only drops
// what another index listed and returns, so callers run it always: the
// replica that takes over from one with the previous index cleans up.
//
// Spawned by main.go alongside the rest of the per-process workers;
// the operator's manual REST POST /marketplace/refresh path keeps
// working independently for "I just published, I want it now".
func (c *Catalog) RefreshLoop(ctx context.Context, interval time.Duration) {
	if c.indexURL == "" || interval <= 0 {
		if err := c.DropOthers(ctx); err != nil {
			log.L.Warn("plugin catalog", "error", err.Error())
		}
		return
	}
	// Kick-start: do one refresh immediately so a fresh server boot
	// has the catalog populated before the first operator hits the
	// Marketplace tab. Errors are non-fatal — the loop keeps ticking.
	c.refreshAlone(ctx)

	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			// Per-tick errors are recorded via Refresh's
			// recordRefresh call; nothing to do here besides
			// continue ticking.
			c.refreshAlone(ctx)
		}
	}
}

// refreshAlone refreshes with nobody to tell: the status row says how it
// went, and the log why the database refused.
func (c *Catalog) refreshAlone(ctx context.Context) {
	if _, err := c.Refresh(ctx); errors.Is(err, ErrStore) {
		log.L.Warn("plugin catalog", "error", err.Error())
	}
}

// ErrStore is a refresh that failed at the server's own database. The
// status row of the catalog says no more than that.
var ErrStore = errors.New("the server could not store the plugin catalog")

// DropOthers forgets what an index other than indexURL listed, and its
// status: every reader of the shared database, on each replica, trusts the
// keys of the versions it finds there. The versions indexURL listed stay,
// also while it cannot be fetched. With no indexURL nothing stays.
func (c *Catalog) DropOthers(ctx context.Context) error {
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%w: begin tx: %w", ErrStore, err)
	}
	defer func() { _ = tx.Rollback() }()
	// The versions do not name their index. They are of the one index
	// with a status, as no other keeps one.
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM marketplace_plugin_versions
		 WHERE EXISTS (SELECT 1 FROM marketplace_index_refreshes WHERE index_url <> ?)
		    OR NOT EXISTS (SELECT 1 FROM marketplace_index_refreshes WHERE index_url = ?)`, c.indexURL, c.indexURL); err != nil {
		return fmt.Errorf("%w: drop other versions: %w", ErrStore, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM marketplace_index_refreshes WHERE index_url <> ?`, c.indexURL); err != nil {
		return fmt.Errorf("%w: drop other indexes: %w", ErrStore, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%w: commit: %w", ErrStore, err)
	}
	return nil
}

// Refresh fetches indexURL and replaces every cached row. The whole
// refresh runs in a single transaction so a partial failure leaves
// the previous catalog intact, unless it was another index's
// (DropOthers). Returns the number of plugin-version rows landed.
func (c *Catalog) Refresh(ctx context.Context) (int, error) {
	if err := c.DropOthers(ctx); err != nil || c.indexURL == "" {
		return 0, err
	}
	idx, err := c.fetchIndex(ctx)
	status := "ok"
	errMsg := ""
	if err != nil {
		status = errorBucket(err)
		errMsg = err.Error()
		_ = c.recordRefresh(ctx, c.db, status, errMsg, 0)
		return 0, err
	}

	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		_ = c.recordRefresh(ctx, c.db, "db_error", ErrStore.Error(), 0)
		return 0, fmt.Errorf("%w: begin tx: %w", ErrStore, err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `DELETE FROM marketplace_plugin_versions`); err != nil {
		_ = c.recordRefresh(ctx, c.db, "db_error", ErrStore.Error(), 0)
		return 0, fmt.Errorf("%w: clear: %w", ErrStore, err)
	}
	stmt, err := tx.PrepareContext(ctx, insertSQL)
	if err != nil {
		_ = c.recordRefresh(ctx, c.db, "db_error", ErrStore.Error(), 0)
		return 0, fmt.Errorf("%w: prepare: %w", ErrStore, err)
	}
	defer stmt.Close()

	for _, e := range idx.Plugins {
		caps, _ := json.Marshal(e.Capabilities)
		tags, _ := json.Marshal(e.Tags)
		if _, err := stmt.ExecContext(ctx,
			e.PluginID, e.Version, e.Name, e.Author, e.License, webURL(e.Homepage),
			e.Description, e.LatestVersion, e.PublisherKeyID,
			e.WasmURL, e.SignatureURL, e.ManifestURL, e.WasmSHA256Hex,
			string(caps), string(tags), c.now().Unix(),
			e.pubkey(),
		); err != nil {
			_ = c.recordRefresh(ctx, c.db, "db_error", ErrStore.Error(), 0)
			return 0, fmt.Errorf("%w: insert %s/%s: %w",
				ErrStore, e.PluginID, e.Version, err)
		}
	}
	// In the same transaction: DropOthers tells by the status whose the
	// versions are.
	if err := c.recordRefresh(ctx, tx, status, errMsg, len(idx.Plugins)); err != nil {
		return 0, fmt.Errorf("%w: record refresh: %w", ErrStore, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("%w: commit: %w", ErrStore, err)
	}
	return len(idx.Plugins), nil
}

// pubkey is the publisher's .pub file, which the index has as base64 for
// JSON. Empty/invalid → empty BLOB (NOT nil — SQLite rejects nil against
// the NOT NULL column even with a DEFAULT). Legacy index files keep
// working: install_marketplace names the missing key.
func (e *IndexEntry) pubkey() []byte {
	key, err := base64Std.DecodeString(e.PublisherPubkeyB64)
	if err != nil || key == nil {
		return []byte{}
	}
	return key
}

// reservedID reports, and logs, that e has an id its key may not sign
// (pluginbundle.MaySignID).
func (c *Catalog) reservedID(e IndexEntry) bool {
	if !strings.HasPrefix(e.PluginID, pluginbundle.ReservedIDPrefix) {
		return false // whatever the key: an install says what is wrong with it
	}
	pk, _, err := pluginbundle.LoadPublicKeyFromBytes(e.pubkey())
	if err == nil && pluginbundle.MaySignID(e.PluginID, pk, c.systemKey) {
		return false
	}
	log.L.Warn("plugin catalog: entry ignored: its id is reserved for the plugins that come with Platypus",
		"plugin", e.PluginID, "version", e.Version)
	return true
}

const insertSQL = `INSERT INTO marketplace_plugin_versions
    (plugin_id, version, name, author, license, homepage, description,
     latest_version, publisher_key_id, wasm_url, signature_url,
     manifest_url, wasm_sha256_hex, capabilities_json, tags_json,
     fetched_at_unix, publisher_pubkey)
    VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`

// fetchIndex reads + parses the JSON. Separated so tests can
// substitute the http.Client. Supports both http(s):// and file://
// URLs — the latter is how the dev-mode publisher container hands the
// server an index without standing up a separate HTTP server inside
// the compose stack.
func (c *Catalog) fetchIndex(ctx context.Context) (*Index, error) {
	ctx, cancel := context.WithTimeout(ctx, indexTimeout)
	defer cancel()
	body, err := readURLBytes(ctx, c.httpClient, c.indexURL)
	if err != nil {
		return nil, err
	}
	var idx Index
	if err := json.Unmarshal(body, &idx); err != nil {
		return nil, fmt.Errorf("index parse: %w", err)
	}
	idx.Plugins = slices.DeleteFunc(idx.Plugins, c.reservedID)
	return &idx, nil
}

// webURL is u when it is a web address, else "": the UI links to it.
func webURL(u string) string {
	if strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://") {
		return u
	}
	return ""
}

// readURLBytes reads the index at url, the operator's own setting: a
// file for file://, everything else through the http.Client.
func readURLBytes(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	if strings.HasPrefix(url, "file://") {
		f, err := os.Open(strings.TrimPrefix(url, "file://"))
		if err != nil {
			return nil, err
		}
		defer func() { _ = f.Close() }()
		return readBounded(f)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch: HTTP %d", resp.StatusCode)
	}
	return readBounded(resp.Body)
}

const (
	indexTimeout = 30 * time.Second
	// maxIndexBytes is room for tens of thousands of plugin versions.
	maxIndexBytes = 16 << 20
)

// readBounded reads an index of at most maxIndexBytes.
func readBounded(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxIndexBytes+1))
	if err == nil && len(b) > maxIndexBytes {
		return nil, fmt.Errorf("the index is larger than %d bytes", maxIndexBytes)
	}
	return b, err
}

// errorBucket maps low-level errors to the small set of buckets the
// refresh row records. Coarse on purpose — the UI cares about
// "what kind of failure?" not "which line of which file?".
func errorBucket(err error) string {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "HTTP "):
		return "http_error"
	case strings.Contains(msg, "index parse"):
		return "parse_error"
	default:
		return "fetch_error"
	}
}

// recordRefresh upserts the one-row-per-index status in db: the
// transaction that stores the versions, or, for a failed refresh, which
// leaves them as they are, the database itself, best-effort.
func (c *Catalog) recordRefresh(ctx context.Context, db interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}, status, errMsg string, count int) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO marketplace_index_refreshes
		    (index_url, last_fetched_unix, last_status, last_error, plugin_count)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(index_url) DO UPDATE SET
		    last_fetched_unix = excluded.last_fetched_unix,
		    last_status       = excluded.last_status,
		    last_error        = excluded.last_error,
		    plugin_count      = excluded.plugin_count`,
		c.indexURL, c.now().Unix(), status, errMsg, count)
	return err
}
