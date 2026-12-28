package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

func newTestDB(t *testing.T) *storage.Pool {
	t.Helper()
	return storagetest.OpenDB(t).Pool
}

func TestCatalog_RefreshPopulatesAndSearchFinds(t *testing.T) {
	db := newTestDB(t)

	idx := Index{
		GeneratedAt: 1700000000,
		Plugins: []IndexEntry{
			{PluginID: "com.example.alpha", Version: "1.0.0", Name: "Alpha",
				Description: "Watches disk usage", LatestVersion: "1.0.0", PublisherKeyID: "AAA",
				WasmURL: "https://example/a.wasm", SignatureURL: "https://example/a.sig",
				WasmSHA256Hex: "deadbeef", Capabilities: []string{"fs.read"},
			},
			{PluginID: "com.example.beta", Version: "2.0.0", Name: "Beta Tool",
				LatestVersion: "2.0.0", PublisherKeyID: "BBB",
				WasmURL: "https://example/b.wasm", SignatureURL: "https://example/b.sig",
				WasmSHA256Hex: "cafebabe", Capabilities: []string{"exec"},
				Tags:         []string{"network", "diagnostics"},
				Translations: map[string]pluginbundle.ManifestText{"zh": {Name: "网络诊断"}},
			},
			// Older version of beta — should not appear in default Search.
			{PluginID: "com.example.beta", Version: "1.5.0", Name: "Beta Tool",
				LatestVersion: "2.0.0", PublisherKeyID: "BBB",
				WasmURL: "https://example/b-1.5.wasm", SignatureURL: "https://example/b-1.5.sig",
				WasmSHA256Hex: "cafebabe", Capabilities: []string{"exec"},
			},
		},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(idx)
	}))
	defer srv.Close()

	cat := New(db, srv.URL)
	cat.now = func() time.Time { return time.Unix(1700000100, 0) }

	n, err := cat.Refresh(context.Background())
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if n != 3 {
		t.Errorf("inserted = %d, want 3", n)
	}

	// What the index leaves out is stored as empty, not as null.
	var tags, translations string
	if err := db.QueryRowContext(t.Context(), `SELECT tags_json, translations_json FROM marketplace_plugin_versions WHERE plugin_id = ?`,
		"com.example.alpha").Scan(&tags, &translations); err != nil || tags != "[]" || translations != "{}" {
		t.Errorf("stored tags %q and translations %q, %v", tags, translations, err)
	}

	// Search returns 2 results (latest of each plugin id).
	rows, err := cat.Search(context.Background(), "")
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(rows) != 2 {
		t.Errorf("search empty = %d rows, want 2", len(rows))
	}
	// A translation is stored and found; its keys are no text of the plugin.
	if found, err := cat.Search(t.Context(), "诊断"); err != nil || len(found) != 1 || found[0].Translations["zh"].Name != "网络诊断" {
		t.Errorf("search in Chinese = %+v, %v", found, err)
	}
	if found, err := cat.Search(t.Context(), "zh"); err != nil || len(found) != 0 {
		t.Errorf("search for a key = %+v, %v", found, err)
	}
	// Sorted by name: "Alpha" before "Beta Tool".
	if rows[0].PluginID != "com.example.alpha" {
		t.Errorf("first row = %s, want alpha", rows[0].PluginID)
	}

	// Filtered search.
	rows, _ = cat.Search(context.Background(), "Beta")
	if len(rows) != 1 || rows[0].PluginID != "com.example.beta" {
		t.Errorf("filtered = %+v", rows)
	}
	if len(rows[0].Capabilities) != 1 || rows[0].Capabilities[0] != "exec" {
		t.Errorf("capabilities decode = %+v", rows[0].Capabilities)
	}
	if len(rows[0].Tags) != 2 {
		t.Errorf("tags decode = %+v", rows[0].Tags)
	}
	// The query also matches the id and the description.
	for q, want := range map[string]string{"example.alpha": "com.example.alpha", "DISK usage": "com.example.alpha"} {
		if rows, _ := cat.Search(context.Background(), q); len(rows) != 1 || rows[0].PluginID != want {
			t.Errorf("search %q = %+v, want %s", q, rows, want)
		}
	}

	// Versions returns both rows for beta, newest-first.
	versions, _ := cat.Versions(context.Background(), "com.example.beta")
	if len(versions) != 2 {
		t.Fatalf("versions = %d, want 2", len(versions))
	}
	if versions[0].Version != "2.0.0" || versions[1].Version != "1.5.0" {
		t.Errorf("versions order = %+v", versions)
	}

	// Get specific version.
	got, ok, err := cat.Get(context.Background(), "com.example.alpha", "1.0.0")
	if err != nil || !ok {
		t.Fatalf("get: ok=%v err=%v", ok, err)
	}
	if got.Name != "Alpha" {
		t.Errorf("name = %q", got.Name)
	}

	// Refresh status row exists.
	rs, ok, err := cat.LastRefresh(context.Background())
	if err != nil || !ok {
		t.Fatalf("last refresh: %v / %v", err, ok)
	}
	if rs.PluginCount != 3 || rs.LastStatus != "ok" {
		t.Errorf("refresh row = %+v", rs)
	}
}

func TestCatalog_RefreshHTTPErrorRecorded(t *testing.T) {
	db := newTestDB(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	cat := New(db, srv.URL)
	cat.now = func() time.Time { return time.Unix(1700000200, 0) }

	if _, err := cat.Refresh(context.Background()); err == nil {
		t.Fatalf("expected refresh error")
	}
	rs, ok, err := cat.LastRefresh(context.Background())
	if err != nil || !ok {
		t.Fatalf("last refresh: %v / %v", err, ok)
	}
	if rs.LastStatus != "http_error" {
		t.Errorf("status = %q, want http_error", rs.LastStatus)
	}
}

func TestCatalog_EmptyIndexURLNoOps(t *testing.T) {
	db := newTestDB(t)
	cat := New(db, "")
	if cat.Configured() {
		t.Error("configured without an index URL")
	}
	n, err := cat.Refresh(context.Background())
	if err != nil || n != 0 {
		t.Errorf("empty index URL: n=%d err=%v", n, err)
	}
}

// RefreshLoop refreshes at once, then every interval, and ends with its
// context.
func TestCatalog_RefreshLoop_TicksAndExits(t *testing.T) {
	db := newTestDB(t)

	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_ = json.NewEncoder(w).Encode(Index{GeneratedAt: 1, Plugins: nil})
	}))
	defer srv.Close()

	cat := New(db, srv.URL)
	cat.now = func() time.Time { return time.Unix(1700000200, 0) }

	ctx, cancel := context.WithCancel(context.Background())
	loopDone := make(chan struct{})
	go func() {
		cat.RefreshLoop(ctx, 5*time.Millisecond)
		close(loopDone)
	}()

	// Wait for the loop to land at least 3 hits (initial + 2 ticks).
	deadline := time.Now().Add(time.Second)
	for hits.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if got := hits.Load(); got < 3 {
		cancel()
		<-loopDone
		t.Fatalf("hits = %d, want >= 3 within 1 s", got)
	}

	cancel()
	select {
	case <-loopDone:
	case <-time.After(500 * time.Millisecond):
		t.Fatalf("RefreshLoop did not exit after ctx cancel")
	}
}

// TestCatalog_RefreshLoop_EmptyURLReturnsImmediately: with no index
// URL the worker should not spin a goroutine forever — it returns
// immediately so callers can spawn it unconditionally.
func TestCatalog_RefreshLoop_EmptyURLReturnsImmediately(t *testing.T) {
	db := newTestDB(t)
	cat := New(db, "")
	done := make(chan struct{})
	go func() {
		cat.RefreshLoop(context.Background(), 10*time.Millisecond)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
		t.Fatalf("RefreshLoop with empty URL should return immediately")
	}
}

// TestCatalog_RefreshLoop_TolerantOfTransientError: the worker must
// keep ticking even when an upstream refresh fails (HTTP 5xx, parse
// error, etc.). We start with a server that always 500s, observe
// multiple failed attempts, then cancel.
func TestCatalog_RefreshLoop_TolerantOfTransientError(t *testing.T) {
	db := newTestDB(t)

	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	cat := New(db, srv.URL)
	cat.now = func() time.Time { return time.Unix(1700000200, 0) }

	ctx, cancel := context.WithCancel(context.Background())
	loopDone := make(chan struct{})
	go func() {
		cat.RefreshLoop(ctx, 5*time.Millisecond)
		close(loopDone)
	}()

	deadline := time.Now().Add(500 * time.Millisecond)
	for hits.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	cancel()
	<-loopDone

	if got := hits.Load(); got < 3 {
		t.Errorf("expected >= 3 hits despite 500s, got %d", got)
	}
}

// An index above the limit is refused and the catalog kept; a homepage
// that is not a web address is dropped.
func TestCatalog_RefreshBounds(t *testing.T) {
	db := newTestDB(t)
	body := []byte(`{"plugins":[{"plugin_id":"example.a","version":"1","homepage":"mailto:a@a.example"},{"plugin_id":"example.b","version":"1","homepage":"https://b.example"}]}`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
	defer srv.Close()
	cat := New(db, srv.URL)
	if n, err := cat.Refresh(t.Context()); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	body = append(make([]byte, 0, maxIndexBytes+1), body...)
	for len(body) <= maxIndexBytes {
		body = append(body, ' ')
	}
	if _, err := cat.Refresh(t.Context()); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("a too large index: %v", err)
	}
	for id, want := range map[string]string{"example.a": "", "example.b": "https://b.example"} {
		if row, ok, err := cat.Get(t.Context(), id, "1"); err != nil || !ok || row.Homepage != want {
			t.Errorf("%s: homepage %q (%v, %v), want %q", id, row.Homepage, ok, err, want)
		}
	}
}

// Who asks while the index is being fetched waits for that one.
func TestCatalog_RefreshOnceAtATime(t *testing.T) {
	var once sync.Once
	asking, answer := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		once.Do(func() { close(asking) })
		<-answer
		_ = json.NewEncoder(w).Encode(Index{GeneratedAt: 1, Plugins: []IndexEntry{}})
	}))
	defer srv.Close()
	cat := New(newTestDB(t), srv.URL)
	errs := make(chan error, 2)
	go func() {
		_, err := cat.Refresh(t.Context())
		errs <- err
	}()
	<-asking
	waiting := cat.running.DoChan(srv.URL, func() (any, error) { return 0, errors.New("a second one ran") })
	close(answer)
	if err := <-errs; err != nil {
		t.Error(err)
	}
	if got := <-waiting; got.Err != nil {
		t.Error(got.Err)
	}
}
