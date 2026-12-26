package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/api"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/ops"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

func openObsDB(t *testing.T, dataDir string) *storage.DB {
	t.Helper()
	cfg := config.Options{DataDir: dataDir}
	db, err := storage.Open(cfg.DBPath())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// probeEngine mounts the readiness probes on a fresh public engine,
// with the ops listener off.
func probeEngine(t *testing.T, dataDir string, db *storage.DB) http.Handler {
	t.Helper()
	rest := api.CreateRESTfulAPIServer()
	cfg := &config.Options{DataDir: dataDir, MetricsListen: ""}
	_, addr, err := SetupObservability(t.Context(), cfg, db, rest, core.NewAgentLinkService(), nil)
	if err != nil {
		t.Fatalf("SetupObservability: %v", err)
	}
	if addr != nil {
		t.Fatalf("ops listener started at %v with --metrics-listen empty", addr)
	}
	return rest
}

func getReport(t *testing.T, h http.Handler, path string) (int, ops.Report) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	var rep ops.Report
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatalf("%s: decode %q: %v", path, rec.Body.String(), err)
	}
	return rec.Code, rep
}

func TestProbesOnPublicListener(t *testing.T) {
	dir := t.TempDir()
	h := probeEngine(t, dir, openObsDB(t, dir))

	for _, p := range []string{"/livez", "/healthz"} {
		if code, rep := getReport(t, h, p); code != http.StatusOK || rep.Status != ops.StatusOK {
			t.Errorf("%s = %d %+v; want 200 ok", p, code, rep)
		}
	}
	code, rep := getReport(t, h, "/readyz")
	if code != http.StatusOK || rep.Status != ops.StatusOK {
		t.Fatalf("/readyz = %d %+v; want 200 ok", code, rep)
	}
	for _, name := range []string{"database", "migrations", "data_dir"} {
		if rep.Checks[name].Status != ops.StatusOK {
			t.Errorf("check %s = %+v; want ok", name, rep.Checks[name])
		}
	}
}

func TestReadyzFailsWhenDatabaseClosed(t *testing.T) {
	dir := t.TempDir()
	db := openObsDB(t, dir)
	h := probeEngine(t, dir, db)
	_ = db.Close()

	code, rep := getReport(t, h, "/readyz")
	if code != http.StatusServiceUnavailable || rep.Status != ops.StatusFail {
		t.Fatalf("/readyz = %d %+v; want 503 fail", code, rep)
	}
	if c := rep.Checks["database"]; c.Status != ops.StatusFail || c.Error == "" {
		t.Errorf("database check = %+v; want fail with a reason", c)
	}
	// Liveness does not depend on the database.
	if code, _ := getReport(t, h, "/livez"); code != http.StatusOK {
		t.Errorf("/livez = %d with the DB down; want 200", code)
	}
}

func TestReadyzFailsWhenDataDirNotWritable(t *testing.T) {
	dir := t.TempDir()
	db := openObsDB(t, dir)
	// A data dir that is gone (a lost volume) cannot take new files,
	// whoever runs the test (root ignores permission bits).
	gone := filepath.Join(dir, "missing")
	h := probeEngine(t, gone, db)

	code, rep := getReport(t, h, "/readyz")
	if code != http.StatusServiceUnavailable {
		t.Fatalf("/readyz = %d %+v; want 503", code, rep)
	}
	c := rep.Checks["data_dir"]
	if c.Status != ops.StatusFail {
		t.Errorf("data_dir check = %+v; want fail", c)
	}
	if strings.Contains(c.Error, dir) {
		t.Errorf("data_dir error %q leaks the path", c.Error)
	}
	if rep.Checks["database"].Status != ops.StatusOK {
		t.Errorf("database check = %+v; want ok", rep.Checks["database"])
	}
}

// A schema ahead of this binary is fine while the migrations ahead are
// additive (a rolling upgrade, #438); a contract migration that needs a
// newer server fails readiness.
func TestReadyzSchemaAhead(t *testing.T) {
	dir := t.TempDir()
	db := openObsDB(t, dir)
	if _, err := db.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES (999998, 0)`); err != nil {
		t.Fatal(err)
	}
	h := probeEngine(t, dir, db)
	if code, rep := getReport(t, h, "/readyz"); code != http.StatusOK {
		t.Fatalf("/readyz with an expand-only schema ahead = %d %+v; want 200", code, rep)
	}
	if _, err := db.Exec(`INSERT INTO schema_contracts(version, requires) VALUES (999999, 999999)`); err != nil {
		t.Fatal(err)
	}
	code, rep := getReport(t, h, "/readyz")
	if code != http.StatusServiceUnavailable || rep.Checks["migrations"].Status != ops.StatusFail {
		t.Fatalf("/readyz = %d %+v; want 503 with migrations failing", code, rep)
	}
}

func TestOpsListenerServesMetricsAndProbes(t *testing.T) {
	dir := t.TempDir()
	db := openObsDB(t, dir)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cfg := &config.Options{DataDir: dir, MetricsListen: "127.0.0.1:0"}
	_, addr, err := SetupObservability(ctx, cfg, db, api.CreateRESTfulAPIServer(), core.NewAgentLinkService(), nil)
	if err != nil || addr == nil {
		t.Fatalf("SetupObservability = %v, %v; want a listener", addr, err)
	}
	base := "http://" + addr.String()

	body := httpGet(t, base+"/metrics", http.StatusOK)
	for _, family := range []string{
		"platypus_build_info", "platypus_agents_connected",
		"platypus_resumable_jobs", "platypus_db_schema_version", "platypus_db_file_size_bytes",
		"platypus_agent_link_connects_total", "go_sql_open_connections", "go_goroutines",
		"process_cpu_seconds_total",
	} {
		if !strings.Contains(body, "\n"+family) && !strings.HasPrefix(body, family) {
			t.Errorf("/metrics lacks %s", family)
		}
	}
	httpGet(t, base+"/livez", http.StatusOK)
	httpGet(t, base+"/readyz", http.StatusOK)
}

func TestOpsListenerOff(t *testing.T) {
	for _, v := range []string{"", "off"} {
		cfg := config.Options{MetricsListen: v}
		if got := cfg.MetricsAddr(); got != "" {
			t.Errorf("MetricsAddr(%q) = %q; want disabled", v, got)
		}
	}
}

func httpGet(t *testing.T, url string, want int) string {
	t.Helper()
	resp, err := http.Get(url) //nolint:gosec,noctx // test-local URL
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("GET %s = %d; want %d: %s", url, resp.StatusCode, want, b)
	}
	return string(b)
}

// A server that can no longer save stays ready and says so. One that starts
// then is not ready.
func TestReadyzWhenNothingCanBeSaved(t *testing.T) {
	dir := t.TempDir()
	db := openObsDB(t, dir)
	db.LimitConnections(1)
	running := probeEngine(t, dir, db)
	check := func(h http.Handler, code int, status string) {
		t.Helper()
		got, rep := getReport(t, h, "/readyz")
		if got != code || rep.Status != status || rep.Checks["database_writes"].Status != status || rep.Checks["database"].Status != ops.StatusOK {
			t.Errorf("/readyz = %d %+v; want %d %s", got, rep, code, status)
		}
	}
	check(running, http.StatusOK, ops.StatusOK)
	if _, err := db.ExecContext(t.Context(), `PRAGMA query_only = ON`); err != nil {
		t.Fatal(err)
	}
	check(probeEngine(t, dir, db), http.StatusServiceUnavailable, ops.StatusFail)
	check(running, http.StatusOK, ops.StatusDegraded)
}
