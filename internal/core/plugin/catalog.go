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
	"cmp"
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

	"github.com/jedisct1/go-minisign"

	agentplugin "github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/pluginindex"
)

// base64Std is a tiny alias kept readable at the call site —
// `base64Std.DecodeString` reads cleaner than spelling out
// `base64.StdEncoding.DecodeString` inline in the Refresh loop.
var base64Std = b64.StdEncoding

// IndexEntry is one plugin version in an index, Index the whole file.
type (
	IndexEntry = pluginindex.Entry
	Index      = pluginindex.Index
)

// Catalog wraps the SQLite tables. Constructed once at server
// startup with the live *sql.DB from internal/storage. Methods are
// goroutine-safe (sqlite handles its own locking).
type Catalog struct {
	db         *sql.DB
	httpClient *http.Client
	now        func() time.Time
	// own is the index that the operator set. Without one, official is
	// used while useOfficial says so.
	own, official string
	useOfficial   func() bool
	// indexKey signs indexes.
	indexKey minisign.PublicKey
	// systemKey is the key file of the server's system bundle.
	systemKey []byte
}

// New constructs a Catalog. indexURL points at the public index.json;
// empty means "no index configured": Refresh then clears the cache.
func New(db *sql.DB, indexURL string) *Catalog {
	return &Catalog{
		db:         db,
		own:        indexURL,
		httpClient: &http.Client{},
		now:        time.Now,
		indexKey:   pluginindex.SystemKey(),
	}
}

// WithOfficial offers the official index at url, "" for none, to a server
// without an index of its own; use says whether an admin turned it on. It is
// asked each time, so the answer may change.
func (c *Catalog) WithOfficial(url string, use func() bool) *Catalog {
	if c.own == "" && url != "" {
		c.official, c.useOfficial = url, use
	}
	return c
}

// index is the address of the index in use, "" for none.
func (c *Catalog) index() string {
	if c.official != "" && c.useOfficial() {
		return c.official
	}
	return c.own
}

// Official says whether the official index can be turned on here, and
// whether it is.
func (c *Catalog) Official() (available, used bool) {
	return c.official != "", c.official != "" && c.useOfficial()
}

// WithHTTPClient makes Refresh fetch the index with client.
func (c *Catalog) WithHTTPClient(client *http.Client) *Catalog {
	c.httpClient = client
	return c
}

// WithSystemKey lets the index list built-in ids signed with key, the key
// file of the server's system bundle (plugin.MaySignID).
func (c *Catalog) WithSystemKey(key []byte) *Catalog {
	c.systemKey = key
	return c
}

// Configured says whether there is an index to refresh from.
func (c *Catalog) Configured() bool { return c.index() != "" }

// RefreshLoop runs Refresh on a kick-start tick and then every
// `interval` until ctx is cancelled. Errors are logged via the
// recordRefresh status row (`marketplace_refresh_status` table) so
// the operator UI can surface them via GET /marketplace/status —
// the loop never propagates an error up that would kill the
// goroutine. A wedged upstream index doesn't take the worker down.
//
// With no index that could be used, or interval 0 (no periodic refresh), it
// only drops what another index listed and returns, so callers run it
// always: the replica that takes over from one with the previous index
// cleans up. The official index is asked once a day at most.
//
// Spawned by main.go alongside the rest of the per-process workers;
// the operator's manual REST POST /marketplace/refresh path keeps
// working independently for "I just published, I want it now".
func (c *Catalog) RefreshLoop(ctx context.Context, interval time.Duration) {
	if (c.own == "" && c.official == "") || interval <= 0 {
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
	if _, official := c.Official(); official {
		rs, ok, err := c.LastRefresh(ctx)
		if err == nil && ok && rs.IndexURL == c.official && rs.LastStatus == "ok" && c.now().Sub(time.Unix(rs.LastFetchedUnix, 0)) < officialInterval {
			return
		}
	}
	if _, err := c.Refresh(ctx); errors.Is(err, ErrStore) {
		log.L.Warn("plugin catalog", "error", err.Error())
	}
}

// officialInterval is how often a server asks for the official index.
const officialInterval = 24 * time.Hour

// ErrOlder is a signed index made before one that was accepted from the same
// address: somebody may be hiding a newer one.
var ErrOlder = errors.New("the plugin index is older than the one this server already has")

// ErrStore is a refresh that failed at the server's own database. The
// status row of the catalog says no more than that.
var ErrStore = errors.New("the server could not store the plugin catalog")

const (
	ofOthers = ` WHERE EXISTS (SELECT 1 FROM marketplace_index_refreshes WHERE index_url <> ?)
	    OR NOT EXISTS (SELECT 1 FROM marketplace_index_refreshes WHERE index_url = ?)`
	dropOtherVersions  = `DELETE FROM marketplace_plugin_versions` + ofOthers
	dropOtherWithdrawn = `DELETE FROM marketplace_withdrawn` + ofOthers
)

// DropOthers forgets what an index other than the one in use listed, and its
// status: every reader of the shared database, on each replica, trusts the
// keys of the versions it finds there. The versions the index in use listed
// stay, also while it cannot be fetched. With no index nothing stays.
func (c *Catalog) DropOthers(ctx context.Context) error {
	return c.dropOthers(ctx, c.index())
}

func (c *Catalog) dropOthers(ctx context.Context, url string) error {
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%w: begin tx: %w", ErrStore, err)
	}
	defer func() { _ = tx.Rollback() }()
	// The versions do not name their index. They are of the one index
	// with a status, as no other keeps one.
	for _, drop := range []string{dropOtherVersions, dropOtherWithdrawn} {
		if _, err := tx.ExecContext(ctx, drop, url, url); err != nil {
			return fmt.Errorf("%w: drop other versions: %w", ErrStore, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM marketplace_index_refreshes WHERE index_url <> ?`, url); err != nil {
		return fmt.Errorf("%w: drop other indexes: %w", ErrStore, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%w: commit: %w", ErrStore, err)
	}
	return nil
}

// Refresh fetches the index in use and replaces every cached row. The whole
// refresh runs in a single transaction so a partial failure leaves
// the previous catalog intact, unless it was another index's
// (DropOthers). Returns the number of plugin-version rows landed.
func (c *Catalog) Refresh(ctx context.Context) (int, error) {
	url := c.index()
	if err := c.dropOthers(ctx, url); err != nil || url == "" {
		return 0, err
	}
	idx, signed, err := c.fetchIndex(ctx, url)
	if err == nil {
		err = c.store(ctx, url, idx, signed)
	}
	if err != nil {
		msg := err.Error()
		if errors.Is(err, ErrStore) {
			msg = ErrStore.Error()
		}
		_ = c.recordRefresh(ctx, c.db, url, errorBucket(err), msg, 0)
		return 0, err
	}
	if c.index() != url {
		// Turned off or on while it was fetched.
		return 0, c.DropOthers(ctx)
	}
	return len(idx.Plugins), nil
}

// store replaces the versions, the withdrawn ones and the status, all or
// nothing.
func (c *Catalog) store(ctx context.Context, url string, idx *Index, signed bool) error {
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%w: begin tx: %w", ErrStore, err)
	}
	defer func() { _ = tx.Rollback() }()
	if signed {
		if err := acceptSigned(ctx, tx, url, idx.GeneratedAt); err != nil {
			return err
		}
	}
	if err := c.insert(ctx, tx, idx); err != nil {
		return fmt.Errorf("%w: %w", ErrStore, err)
	}
	// In the same transaction: DropOthers tells by the status whose the
	// versions are.
	if err := c.recordRefresh(ctx, tx, url, "ok", "", len(idx.Plugins)); err != nil {
		return fmt.Errorf("%w: record refresh: %w", ErrStore, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%w: commit: %w", ErrStore, err)
	}
	return nil
}

// acceptSigned remembers when the signed index from url was made, or
// refuses it with ErrOlder. One statement, so that of two replicas at once
// the older index never wins.
func acceptSigned(ctx context.Context, tx *sql.Tx, url string, madeAt int64) error {
	res, err := tx.ExecContext(ctx, `
		INSERT INTO marketplace_signed_indexes (index_url, generated_at_unix) VALUES (?, ?)
		ON CONFLICT(index_url) DO UPDATE SET generated_at_unix = excluded.generated_at_unix
		 WHERE marketplace_signed_indexes.generated_at_unix <= excluded.generated_at_unix`, url, madeAt)
	if err != nil {
		return fmt.Errorf("%w: signed index: %w", ErrStore, err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("%w: signed index: %w", ErrStore, err)
	} else if n == 0 {
		return ErrOlder
	}
	return nil
}

func (c *Catalog) insert(ctx context.Context, tx *sql.Tx, idx *Index) error {
	for _, clearAll := range []string{`DELETE FROM marketplace_plugin_versions`, `DELETE FROM marketplace_withdrawn`} {
		if _, err := tx.ExecContext(ctx, clearAll); err != nil {
			return fmt.Errorf("clear: %w", err)
		}
	}
	stmt, err := tx.PrepareContext(ctx, insertSQL)
	if err != nil {
		return fmt.Errorf("prepare: %w", err)
	}
	defer func() { _ = stmt.Close() }()
	withdrawn := map[[2]string]bool{}
	for _, w := range idx.Withdrawn {
		withdrawn[[2]string{w.PluginID, w.Version}] = true
	}
	for _, e := range idx.Plugins {
		if withdrawn[[2]string{e.PluginID, e.Version}] {
			continue // an index of one's own may list it still
		}
		caps, _ := json.Marshal(e.Capabilities)
		tags, _ := json.Marshal(e.Tags)
		if _, err := stmt.ExecContext(ctx,
			e.PluginID, e.Version, e.Name, e.Author, e.License, webURL(e.Homepage),
			e.Description, e.LatestVersion, e.PublisherKeyID,
			e.WasmURL, e.SignatureURL, e.ManifestURL, e.WasmSHA256Hex, e.ManifestSHA256Hex,
			string(caps), string(tags), c.now().Unix(),
			pubkeyOf(e),
		); err != nil {
			return fmt.Errorf("insert %s/%s: %w", e.PluginID, e.Version, err)
		}
	}
	for _, w := range idx.Withdrawn {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO marketplace_withdrawn (plugin_id, version, reason) VALUES (?, ?, ?)
			ON CONFLICT(plugin_id, version) DO NOTHING`, w.PluginID, w.Version, cmp.Or(w.Reason, "no reason given")); err != nil {
			return fmt.Errorf("insert withdrawn %s/%s: %w", w.PluginID, w.Version, err)
		}
	}
	return nil
}

// pubkeyOf is the publisher's .pub file, which the index has as base64 for
// JSON. Empty/invalid → empty BLOB (NOT nil — SQLite rejects nil against
// the NOT NULL column even with a DEFAULT). Legacy index files keep
// working: install_marketplace names the missing key.
func pubkeyOf(e IndexEntry) []byte {
	key, err := base64Std.DecodeString(e.PublisherPubkeyB64)
	if err != nil || key == nil {
		return []byte{}
	}
	return key
}

// reservedID reports, and logs, that e has an id its key may not sign
// (plugin.MaySignID).
func (c *Catalog) reservedID(e IndexEntry) bool {
	if !strings.HasPrefix(e.PluginID, agentplugin.ReservedIDPrefix) {
		return false // whatever the key: an install says what is wrong with it
	}
	pk, _, err := agentplugin.LoadPublicKeyFromBytes(pubkeyOf(e))
	if err == nil && agentplugin.MaySignID(e.PluginID, pk, c.systemKey) {
		return false
	}
	log.L.Warn("plugin catalog: entry ignored: its id is reserved for the plugins that come with Platypus",
		"plugin", e.PluginID, "version", e.Version)
	return true
}

const insertSQL = `INSERT INTO marketplace_plugin_versions
    (plugin_id, version, name, author, license, homepage, description,
     latest_version, publisher_key_id, wasm_url, signature_url,
     manifest_url, wasm_sha256_hex, manifest_sha256_hex, capabilities_json, tags_json,
     fetched_at_unix, publisher_pubkey)
    VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`

// fetchIndex reads the index at url and its signature, and says whether it
// is signed. An index of the operator's own may have no signature, unless
// one from the same address had. Supports both http(s):// and file://
// URLs — the latter is how the dev-mode publisher container hands the
// server an index without standing up a separate HTTP server inside
// the compose stack.
func (c *Catalog) fetchIndex(ctx context.Context, url string) (*Index, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, indexTimeout)
	defer cancel()
	body, err := readURLBytes(ctx, c.httpClient, url)
	if err != nil {
		return nil, false, err
	}
	sig, err := c.fetchSignature(ctx, url)
	if err != nil {
		return nil, false, fmt.Errorf("signature of the index: %w", err)
	}
	idx := &Index{}
	if sig != nil {
		idx, err = pluginindex.Verify(c.indexKey, body, sig)
	} else if err = c.mayBeUnsigned(ctx, url); err == nil {
		if err = json.Unmarshal(body, idx); err != nil {
			err = fmt.Errorf("index parse: %w", err)
		}
	}
	if err != nil {
		return nil, false, err
	}
	idx.Resolve(url)
	idx.Plugins = slices.DeleteFunc(idx.Plugins, c.reservedID)
	idx.Withdrawn = slices.DeleteFunc(idx.Withdrawn, func(w pluginindex.Withdrawn) bool {
		return strings.HasPrefix(w.PluginID, agentplugin.ReservedIDPrefix)
	})
	return idx, sig != nil, nil
}

// fetchSignature returns nil when there is no signature beside the index at
// url: no file, or something else than a minisign file, as from a server
// that has an answer for every address.
func (c *Catalog) fetchSignature(ctx context.Context, url string) ([]byte, error) {
	at, err := pluginindex.SignatureURL(url)
	if err != nil {
		return nil, err
	}
	sig, err := readURLBytes(ctx, c.httpClient, at)
	var status httpError
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, nil
	case errors.As(err, &status) && status >= 400 && status < 500:
		return nil, nil
	case err != nil:
		return nil, err
	case !strings.HasPrefix(string(sig), "untrusted comment:"):
		return nil, nil
	}
	return sig, nil
}

// mayBeUnsigned refuses the official index and one that was signed before.
func (c *Catalog) mayBeUnsigned(ctx context.Context, url string) error {
	if url == c.official {
		return fmt.Errorf("%w: it has no signature", pluginindex.ErrSignature)
	}
	var n int
	if err := c.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM marketplace_signed_indexes WHERE index_url = ?`, url).Scan(&n); err != nil {
		return fmt.Errorf("%w: signed index: %w", ErrStore, err)
	}
	if n > 0 {
		return fmt.Errorf("%w: it was signed before and is not any more", pluginindex.ErrSignature)
	}
	return nil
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
		return nil, httpError(resp.StatusCode)
	}
	return readBounded(resp.Body)
}

// httpError is an answer other than 200.
type httpError int

func (e httpError) Error() string { return fmt.Sprintf("fetch: HTTP %d", int(e)) }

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
	var status httpError
	switch {
	case errors.Is(err, ErrStore):
		return "db_error"
	case errors.Is(err, pluginindex.ErrSignature):
		return "signature_error"
	case errors.Is(err, ErrOlder):
		return "older_index"
	case errors.As(err, &status):
		return "http_error"
	case strings.HasPrefix(err.Error(), "index parse"), strings.HasPrefix(err.Error(), "plugin index:"):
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
}, url, status, errMsg string, count int) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO marketplace_index_refreshes
		    (index_url, last_fetched_unix, last_status, last_error, plugin_count)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(index_url) DO UPDATE SET
		    last_fetched_unix = excluded.last_fetched_unix,
		    last_status       = excluded.last_status,
		    last_error        = excluded.last_error,
		    plugin_count      = excluded.plugin_count`,
		url, c.now().Unix(), status, errMsg, count)
	return err
}
