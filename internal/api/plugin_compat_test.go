package api

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	agentplugin "github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/plugincompat/wasmtest"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// pagingWasm imports host_fs_listdir_page (#403), which agents built
// before #403 lack.
func pagingWasm() []byte {
	return wasmtest.Module(wasmtest.Funcs("platypus", "host_log", "host_fs_listdir_page")...)
}

func currentAdvertisement() *plugincompat.Advertisement {
	a := agentplugin.Advertisement()
	return &a
}

type logCapture struct {
	mu    sync.Mutex
	lines []string
}

func (l *logCapture) warnf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
}

func (l *logCapture) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.lines)
}

func compatTestDB(t *testing.T, agentID string) *storage.DB {
	t.Helper()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	admin := seedUserForAPITest(t, db, "compat-admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "compat", admin)
	if _, err := db.Hosts().Upsert(context.Background(), &storage.HostIdentity{
		ProjectID: proj.ID, MachineID: "m1", Fingerprint: "fp1", Hostname: "h1",
		SeenAt: time.Now(), AgentID: agentID, InitialApproval: storage.HostApprovalApproved,
	}); err != nil {
		t.Fatal(err)
	}
	return db
}

// The full #406 story on the reconciler: a legacy agent keeps the
// version it has while the staged one needs host_fs_listdir_page; the
// refusal is recorded and logged once; after the agent re-advertises,
// the next reconcile installs the new version and clears the record.
func TestReconcile_HoldsBackIncompatibleVersionUntilAgentAdvertises(t *testing.T) {
	const (
		agentID  = "agent-compat"
		pluginID = "com.example.compat"
	)
	ctx := context.Background()
	db := compatTestDB(t, agentID)

	root := filepath.Join(t.TempDir(), "system-plugins")
	stagePublisherKey(t, root)
	stageBundle(t, root, pluginID, "1.1.0", nil)
	stageWasm(t, root, pluginID, "1.1.0", pagingWasm())
	bundle := os.DirFS(root)
	specs := specsOf(pluginID)
	logs := &logCapture{}
	cache := plugincompat.NewCache()
	gateFor := func() *pluginGate {
		g := newPluginGate(ctx, db, agentID)
		g.warnf, g.reqs = logs.warnf, cache
		return g
	}

	// 1. Legacy agent with 1.0.0 installed: nothing is pushed.
	for i := 0; i < 3; i++ {
		sess := &fakeSession{installedVersions: map[string]string{pluginID: "1.0.0"}}
		if err := reconcileSystemPlugins(ctx, sess, agentID, specs, "linux", "amd64", bundle, gateFor()); err != nil {
			t.Fatalf("reconcile: %v", err)
		}
		if len(sess.calls) != 1 || sess.calls[0].op != "list" {
			t.Fatalf("round %d: calls = %+v; want list only (keep 1.0.0)", i, sess.calls)
		}
	}
	blocks, err := db.PluginInstallBlocks().ListByAgent(ctx, agentID)
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 1 || blocks[0].PluginID != pluginID || blocks[0].Version != "1.1.0" ||
		blocks[0].Reason != "needs agent upgrade: missing host_fs_listdir_page" ||
		blocks[0].Source != storage.BlockSourceReconcile {
		t.Fatalf("blocks = %+v", blocks)
	}
	if n := logs.count(); n != 1 {
		t.Fatalf("logged %d times over 3 reconciles; want once: %q", n, logs.lines)
	}
	if !strings.Contains(logs.lines[0], "keeping 1.0.0") {
		t.Fatalf("log = %q", logs.lines[0])
	}

	// 2. The agent upgrades and re-advertises: 1.1.0 goes out.
	if err := db.Hosts().SetAgentSupport(ctx, agentID, currentAdvertisement()); err != nil {
		t.Fatal(err)
	}
	sess := &fakeSession{installedVersions: map[string]string{pluginID: "1.0.0"}}
	if err := reconcileSystemPlugins(ctx, sess, agentID, specs, "linux", "amd64", bundle, gateFor()); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	// The last list refreshes the installed-plugin snapshot (#475).
	if len(sess.calls) != 3 || sess.calls[1].op != "install" || sess.calls[1].pluginID != pluginID || sess.calls[2].op != "list" {
		t.Fatalf("calls = %+v; want list + install + list", sess.calls)
	}
	if blocks, _ := db.PluginInstallBlocks().ListByAgent(ctx, agentID); len(blocks) != 0 {
		t.Fatalf("block not cleared after install: %+v", blocks)
	}
}

// A legacy agent with nothing installed gets nothing, and the record
// says so; the staged wasm is parsed once however often it reconciles.
func TestReconcile_IncompatibleFreshInstallAndCache(t *testing.T) {
	const (
		agentID  = "agent-fresh"
		pluginID = "com.example.fresh"
	)
	ctx := context.Background()
	db := compatTestDB(t, agentID)
	root := filepath.Join(t.TempDir(), "system-plugins")
	stagePublisherKey(t, root)
	stageBundle(t, root, pluginID, "2.0.0", nil)
	stageWasm(t, root, pluginID, "2.0.0", pagingWasm())
	// Read and verified once, as the agent link does at boot.
	catalog, err := loadSystemPluginCatalog(os.DirFS(root))
	if err != nil {
		t.Fatal(err)
	}
	logs := &logCapture{}
	cache := plugincompat.NewCache()
	run := func() *fakeSession {
		g := newPluginGate(ctx, db, agentID)
		g.warnf, g.reqs, g.catalog = logs.warnf, cache, catalog
		sess := &fakeSession{}
		if err := reconcileSystemPlugins(ctx, sess, agentID, specsOf(pluginID), "linux", "amd64", os.DirFS(root), g); err != nil {
			t.Fatal(err)
		}
		return sess
	}
	if s := run(); len(s.calls) != 1 {
		t.Fatalf("calls = %+v", s.calls)
	}
	// Cached per (plugin, version): a broken file on disk is not read
	// again, so the verdict stands.
	if err := os.WriteFile(filepath.Join(root, pluginID, "2.0.0", "plugin.wasm"), []byte("garbage"), 0o644); err != nil {
		t.Fatal(err)
	}
	if s := run(); len(s.calls) != 1 {
		t.Fatalf("second run re-read the wasm: calls = %+v", s.calls)
	}
	blocks, _ := db.PluginInstallBlocks().ListByAgent(ctx, agentID)
	if len(blocks) != 1 || !strings.Contains(logs.lines[0], "(not installed)") || logs.count() != 1 {
		t.Fatalf("blocks = %+v logs = %q", blocks, logs.lines)
	}
}

func setupCompatPluginsAgent(t *testing.T, agentID string, installs *atomic.Int32) (*pluginsTestAgent, *httptest.Server) {
	t.Helper()
	a := setupPluginsAgent(t, agentID, func(req *v2pb.PluginMgmtRequest, stream io.ReadWriteCloser) {
		if req.GetInstall() == nil {
			return
		}
		installs.Add(1)
		for i := 0; i < 3; i++ {
			var c v2pb.PluginInstallChunk
			_ = link.ReadFrame(stream, &c)
		}
		_ = link.WriteFrame(stream, &v2pb.PluginInstallProgress{Phase: v2pb.PluginInstallProgress_PHASE_INSTALLED})
	})
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterV1AgentPluginRoutes(r, NewAgentPluginsHandler(a.svc), a.fixture.RBAC)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return a, srv
}

func TestAgentPluginsV1_InstallRefusesIncompatibleBuild(t *testing.T) {
	var installs atomic.Int32
	a, srv := setupCompatPluginsAgent(t, "agent-plug-compat", &installs)
	pub := newTestPublisher(t)
	pub.trust(t, a.fixture.DB)
	body := `{"plugin_id":"com.example.paged","version":"1.0.3",` +
		`"publisher_pubkey":` + jsonString(pub.Pubkey) + `,"manifest_b64":"` + b64(string(pub.manifest("com.example.paged", "1.0.3"))) + `",` +
		`"wasm_b64":"` + base64.StdEncoding.EncodeToString(pagingWasm()) + `",` +
		`"signature_b64":"` + b64(string(pub.sign(t, pub.manifest("com.example.paged", "1.0.3"), pagingWasm()))) + `"}`

	resp := a.authed(t, http.MethodPost, srv.URL, "/plugins", body)
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("legacy agent: status = %d body = %s", resp.StatusCode, raw)
	}
	var got incompatibleJSON
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Code != "needs_agent_upgrade" ||
		got.Error != "com.example.paged@1.0.3: needs agent upgrade: missing host_fs_listdir_page" ||
		len(got.Missing) != 1 || got.Missing[0] != "host_fs_listdir_page" {
		t.Fatalf("body = %+v", got)
	}
	if installs.Load() != 0 {
		t.Fatal("refused install reached the agent")
	}

	// Same build, agent now advertises support: it goes through.
	if err := a.fixture.DB.Hosts().SetAgentSupport(context.Background(), a.fixture.AgentID, currentAdvertisement()); err != nil {
		t.Fatal(err)
	}
	resp = a.authed(t, http.MethodPost, srv.URL, "/plugins", body)
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || installs.Load() != 1 {
		t.Fatalf("advertising agent: status = %d body = %s installs = %d", resp.StatusCode, raw, installs.Load())
	}
}

func TestAgentPluginsV1_InstallSystemRefusesIncompatibleBuild(t *testing.T) {
	var installs atomic.Int32
	a := setupPluginsAgent(t, "agent-sys-compat", func(req *v2pb.PluginMgmtRequest, _ io.ReadWriteCloser) {
		if req.GetInstall() != nil {
			installs.Add(1)
		}
	})
	root := filepath.Join(t.TempDir(), "system-plugins")
	stagePublisherKey(t, root)
	stageBundle(t, root, "com.example.sys-paged", "3.0.0", nil)
	stageWasm(t, root, "com.example.sys-paged", "3.0.0", pagingWasm())
	bundlePublisher(t).trust(t, a.fixture.DB)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := NewAgentPluginsHandler(a.svc).WithSystemBundle(os.DirFS(root))
	RegisterV1AgentPluginRoutes(r, h, a.fixture.RBAC)
	srv := httptest.NewServer(r)
	defer srv.Close()

	resp := a.authed(t, http.MethodPost, srv.URL, "/plugins/install_system",
		`{"plugin_id":"com.example.sys-paged","version":"3.0.0"}`)
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(raw), "missing host_fs_listdir_page") {
		t.Fatalf("status = %d body = %s", resp.StatusCode, raw)
	}
	if installs.Load() != 0 {
		t.Fatal("refused install reached the agent")
	}
}

func TestAgentPluginsV1_Compat(t *testing.T) {
	var installs atomic.Int32
	a, srv := setupCompatPluginsAgent(t, "agent-compat-view", &installs)
	ctx := context.Background()
	if _, err := a.fixture.DB.PluginInstallBlocks().Record(ctx, storage.PluginInstallBlock{
		AgentID: a.fixture.AgentID, PluginID: "com.platypus.sys-info", Version: "2.0.3",
		Reason: "needs agent upgrade: missing host_fs_listdir_page", Missing: []string{"host_fs_listdir_page"},
		Source: storage.BlockSourceReconcile,
	}, time.Now()); err != nil {
		t.Fatal(err)
	}
	resp := a.authed(t, http.MethodGet, srv.URL, "/plugin_compat", "")
	var got pluginCompatJSON
	_ = json.NewDecoder(resp.Body).Decode(&got)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !got.AgentSupport.Legacy || len(got.Blocks) != 1 ||
		got.Blocks[0].Version != "2.0.3" || got.Blocks[0].Missing[0] != "host_fs_listdir_page" {
		t.Fatalf("status = %d body = %+v", resp.StatusCode, got)
	}
	for _, f := range got.AgentSupport.HostFunctions {
		if f == "host_fs_listdir_page" {
			t.Fatal("legacy default lists host_fs_listdir_page")
		}
	}

	_ = a.fixture.DB.Hosts().SetAgentSupport(ctx, a.fixture.AgentID, currentAdvertisement())
	resp = a.authed(t, http.MethodGet, srv.URL, "/plugin_compat", "")
	got = pluginCompatJSON{}
	_ = json.NewDecoder(resp.Body).Decode(&got)
	resp.Body.Close()
	if got.AgentSupport.Legacy || len(got.AgentSupport.Features) == 0 {
		t.Fatalf("advertising agent: %+v", got.AgentSupport)
	}
}

func TestInstallFromMarketplace_RefusesIncompatibleBuild(t *testing.T) {
	wasm := pagingWasm()
	sum := sha256.Sum256(wasm)
	pub := newTestPublisher(t)
	row := MarketplaceRow{
		PluginID: "com.example.mkt", Version: "1.2.0", PublisherPubkey: []byte(pub.Pubkey),
		WasmURL: "https://e/x.wasm", SignatureURL: "https://e/x.sig", ManifestURL: "https://e/plugin.yaml",
		WasmSHA256Hex: hex.EncodeToString(sum[:]),
	}
	a := setupPluginsAgent(t, "agent-mkt-compat", func(req *v2pb.PluginMgmtRequest, _ io.ReadWriteCloser) {
		if req.GetInstall() != nil {
			t.Errorf("refused install reached the agent")
		}
	})
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := NewAgentPluginsHandler(a.svc).WithMarketplace(
		CatalogFunc(func(context.Context, string, string) (MarketplaceRow, bool, error) { return row, true, nil }),
		stubFetcher{row.ManifestURL: pub.manifest("com.example.mkt", "1.2.0"), row.WasmURL: wasm, row.SignatureURL: pub.sign(t, pub.manifest("com.example.mkt", "1.2.0"), wasm)},
	)
	RegisterV1AgentPluginRoutes(r, h, a.fixture.RBAC)
	srv := httptest.NewServer(r)
	defer srv.Close()
	resp := a.authed(t, http.MethodPost, srv.URL, "/plugins/install_marketplace",
		`{"plugin_id":"com.example.mkt","version":"1.2.0"}`)
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(raw), `"code":"needs_agent_upgrade"`) {
		t.Fatalf("status = %d body = %s", resp.StatusCode, raw)
	}
}

// The enroll request's advertisement lands on the host row; an agent
// that sends none is stored as legacy.
func TestUpsertHostFromEnroll_StoresAgentSupport(t *testing.T) {
	ctx := context.Background()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	admin := seedUserForAPITest(t, db, "enr-admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "enr", admin)

	red := &enrollment.RedeemResult{ProjectID: proj.ID, AgentID: "agent-new"}
	req := &v2pb.EnrollRequest{Hostname: "h", MachineId: "m-new", AgentSupport: agentplugin.AdvertisementProto()}
	if err := operations.UpsertEnrolledHost(ctx, db, red, req, storage.HostApprovalApproved); err != nil {
		t.Fatal(err)
	}
	h, _ := db.Hosts().GetByAgentID(ctx, "agent-new")
	if h.AgentSupport == nil || !plugincompat.Resolve(h.AgentSupport).HostFunctions["host_fs_listdir_page"] {
		t.Fatalf("agent support = %+v", h.AgentSupport)
	}

	red = &enrollment.RedeemResult{ProjectID: proj.ID, AgentID: "agent-old"}
	if err := operations.UpsertEnrolledHost(ctx, db, red, &v2pb.EnrollRequest{Hostname: "o", MachineId: "m-old"}, storage.HostApprovalApproved); err != nil {
		t.Fatal(err)
	}
	h, _ = db.Hosts().GetByAgentID(ctx, "agent-old")
	if h.AgentSupport != nil || !plugincompat.Resolve(h.AgentSupport).Legacy {
		t.Fatalf("legacy agent support = %+v", h.AgentSupport)
	}
}
