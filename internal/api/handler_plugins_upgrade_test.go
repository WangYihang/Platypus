package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gin-gonic/gin"

	corepkg "github.com/WangYihang/Platypus/internal/core/plugin"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The upgrade routes over one agent that runs com.example.x
// 1.0.0 (reads /etc) and a marketplace whose 2.0.0 reads /home too.

const (
	upgradeTestPlugin = "com.example.x"
	ownTestPlugin     = "com.platypus.sys-own" // comes with the server, as 1.0.1
)

// upgradeManifest is pub's com.example.x@version reading paths.
func upgradeManifest(pub testPublisher, version, paths string) []byte {
	return []byte(strings.Replace(string(pub.manifest(upgradeTestPlugin, version)),
		"  log: {}", "  log: {}\n  fs.read: { paths: ["+paths+"] }", 1))
}

type upgradeRouteEnv struct {
	a       *pluginsTestAgent
	srv     *httptest.Server
	h       *AgentPluginsHandler
	pub     testPublisher
	pushed  chan string
	project string
}

func newUpgradeRouteEnv(t *testing.T) *upgradeRouteEnv {
	t.Helper()
	pub := newTestPublisher(t)
	installed, err := pluginbundle.ParseManifest(upgradeManifest(pub, "1.0.0", "/etc"))
	if err != nil {
		t.Fatal(err)
	}
	e := &upgradeRouteEnv{pub: pub, pushed: make(chan string, 4)}
	e.a = setupPluginsListAgent(t, "agent-upgrade", func(req *v2pb.PluginMgmtRequest, stream io.ReadWriteCloser) {
		if req.GetList() != nil {
			_ = link.WriteFrame(stream, &v2pb.PluginMgmtResponse{Result: &v2pb.PluginMgmtResponse_List{List: &v2pb.PluginListResponse{
				Plugins: []*v2pb.PluginInfo{{
					Id: upgradeTestPlugin, Version: "1.0.0", Enabled: true, PublisherKeyId: pub.KeyID,
					Capabilities: []string{"log", "fs.read"}, DeclaredScopes: pluginbundle.ScopesToProto(installed.CapabilityScopes()),
				}},
			}}})
			return
		}
		e.pushed <- req.GetInstall().GetVersion()
		for range 3 {
			var c v2pb.PluginInstallChunk
			_ = link.ReadFrame(stream, &c)
		}
		_ = link.WriteFrame(stream, &v2pb.PluginInstallProgress{Phase: v2pb.PluginInstallProgress_PHASE_INSTALLED})
	})
	e.project = e.a.fixture.ProjectID

	wasm := []byte("WASM")
	sum := sha256.Sum256(wasm)
	rows := map[string]MarketplaceRow{}
	files := stubFetcher{}
	for version, paths := range map[string]string{"1.0.0": "/etc", "2.0.0": "/etc, /home"} {
		base := "https://example.test/" + version
		rows[version] = MarketplaceRow{
			PluginID: upgradeTestPlugin, Version: version, PublisherKeyID: pub.KeyID, PublisherPubkey: []byte(pub.Pubkey),
			WasmURL: base + "/x.wasm", SignatureURL: base + "/x.wasm.minisig", ManifestURL: base + "/plugin.yaml",
			WasmSHA256Hex: hex.EncodeToString(sum[:]),
		}
		files[base+"/x.wasm"] = wasm
		files[base+"/x.wasm.minisig"] = pub.sign(t, upgradeManifest(pub, version, paths), wasm)
		files[base+"/plugin.yaml"] = upgradeManifest(pub, version, paths)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := NewAgentPluginsHandler(e.a.svc).WithMarketplace(
		CatalogFunc(func(_ context.Context, id, ver string) (MarketplaceRow, bool, error) {
			row, ok := rows[ver]
			return row, ok && id == upgradeTestPlugin, nil
		}), files)
	e.h = h
	e.a.fixture.RBAC.WithServer(nil, fstest.MapFS{ownTestPlugin + "/1.0.1/plugin.yaml": {}})
	RegisterV1AgentPluginRoutes(r, h, e.a.fixture.RBAC)
	RegisterV1MarketplaceRoutes(r, NewMarketplaceHandler(corepkg.New(e.a.fixture.DB.Pool, "")), e.a.fixture.RBAC)
	e.srv = httptest.NewServer(r)
	t.Cleanup(e.srv.Close)
	return e
}

// do sends body to path (relative to the server) as the project admin.
func (e *upgradeRouteEnv) do(t *testing.T, method, path, body string) (int, []byte) {
	t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+e.a.fixture.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

func (e *upgradeRouteEnv) plugin(suffix string) string {
	return e.a.fixture.URL("/plugins/" + upgradeTestPlugin + suffix)
}

// The preview reports the widening; the upgrade without approval is a
// 409 carrying the same change, and with its digest it installs.
func TestPluginUpgradeRoutes_ApprovalFlow(t *testing.T) {
	e := newUpgradeRouteEnv(t)

	status, raw := e.do(t, http.MethodPost, e.plugin("/upgrade_preview"), `{"version":"2.0.0"}`)
	var preview operations.PluginUpgradePreview
	if status != http.StatusOK || json.Unmarshal(raw, &preview) != nil {
		t.Fatalf("preview %d: %s", status, raw)
	}
	ch := preview.ScopeChange
	if !preview.NeedsApproval || preview.Direction != "upgrade" || preview.FromVersion != "1.0.0" ||
		ch == nil || !ch.Widens || len(ch.Widened) != 1 || ch.Digest == "" || !preview.Publisher.Allowed {
		t.Fatalf("preview %s", raw)
	}

	status, raw = e.do(t, http.MethodPost, e.plugin("/upgrade"), `{"version":"2.0.0"}`)
	var refused scopeChangeJSON
	_ = json.Unmarshal(raw, &refused)
	if status != http.StatusConflict || string(refused.Code) != operations.CodeScopeChangeNeedsApproval ||
		refused.PluginID != upgradeTestPlugin || refused.Version != "2.0.0" ||
		refused.ScopeChange == nil || refused.ScopeChange.Digest != ch.Digest {
		t.Fatalf("unapproved upgrade %d: %s", status, raw)
	}
	select {
	case v := <-e.pushed:
		t.Fatalf("unapproved upgrade pushed %s", v)
	default:
	}

	status, raw = e.do(t, http.MethodPost, e.plugin("/upgrade"),
		`{"version":"2.0.0","confirm_scope_change":true,"scope_digest":"`+ch.Digest+`"}`)
	var done pluginUpgradeResponse
	if status != http.StatusOK || json.Unmarshal(raw, &done) != nil {
		t.Fatalf("approved upgrade %d: %s", status, raw)
	}
	if done.Status != "installed" || done.FromVersion != "1.0.0" || done.ScopeChange == nil || <-e.pushed != "2.0.0" {
		t.Fatalf("approved upgrade %s", raw)
	}

	// A digest of another change approves nothing.
	status, raw = e.do(t, http.MethodPost, e.plugin("/upgrade"),
		`{"version":"2.0.0","confirm_scope_change":true,"scope_digest":"00"}`)
	if status != http.StatusConflict {
		t.Fatalf("stale digest %d: %s", status, raw)
	}

	// The same version is a reinstall; an unknown one is missing.
	status, raw = e.do(t, http.MethodPost, e.plugin("/upgrade_preview"), `{"version":"1.0.0"}`)
	if status != http.StatusOK || !strings.Contains(string(raw), `"direction":"reinstall"`) {
		t.Fatalf("reinstall preview %d: %s", status, raw)
	}
	if status, raw = e.do(t, http.MethodPost, e.plugin("/upgrade_preview"), `{"version":"9.9.9"}`); status != http.StatusNotFound {
		t.Fatalf("unknown version %d: %s", status, raw)
	}
}

// The bulk upgrade reports needs_approval per agent; approving needs
// the digest of the change.
func TestPluginUpgradeRoutes_Bulk(t *testing.T) {
	e := newUpgradeRouteEnv(t)
	path := "/api/v1/projects/" + e.project + "/agents/bulk/upgrade_plugin"
	body := `{"agent_ids":["agent-upgrade"],"plugin_id":"com.example.x","version":"2.0.0"`

	status, raw := e.do(t, http.MethodPost, path, body+`}`)
	var got bulkInstallResponse
	if status != http.StatusOK || json.Unmarshal(raw, &got) != nil || len(got.Results) != 1 {
		t.Fatalf("bulk %d: %s", status, raw)
	}
	row := got.Results[0]
	if row.Status != "needs_approval" || row.Code != operations.CodeScopeChangeNeedsApproval ||
		row.FromVersion != "1.0.0" || row.ScopeChange == nil || row.ScopeChange.Digest == "" {
		t.Fatalf("bulk row %s", raw)
	}

	if status, raw = e.do(t, http.MethodPost, path, body+`,"confirm_scope_change":true}`); status != http.StatusBadRequest {
		t.Fatalf("confirm without digest %d: %s", status, raw)
	}

	status, raw = e.do(t, http.MethodPost, path, body+`,"confirm_scope_change":true,"scope_digest":"`+row.ScopeChange.Digest+`"}`)
	if status != http.StatusOK || !strings.Contains(string(raw), `"status":"installed"`) || <-e.pushed != "2.0.0" {
		t.Fatalf("approved bulk %d: %s", status, raw)
	}
}

// The updates of a project come from the snapshot a live list wrote.
func TestPluginUpgradeRoutes_Updates(t *testing.T) {
	e := newUpgradeRouteEnv(t)
	if status, raw := e.do(t, http.MethodGet, e.a.fixture.URL("/plugins"), ""); status != http.StatusOK {
		t.Fatalf("list %d: %s", status, raw)
	}
	status, raw := e.do(t, http.MethodGet, "/api/v1/projects/"+e.project+"/plugins/updates", "")
	var got operations.PluginUpdates
	if status != http.StatusOK || json.Unmarshal(raw, &got) != nil {
		t.Fatalf("updates %d: %s", status, raw)
	}
	if len(got.Plugins) != 1 {
		t.Fatalf("updates %s", raw)
	}
	p := got.Plugins[0]
	if p.PluginID != upgradeTestPlugin || p.PublisherKeyID != e.pub.KeyID || len(p.Installed) != 1 ||
		p.Installed[0].Version != "1.0.0" || p.Installed[0].Hosts != 1 {
		t.Fatalf("updates %s", raw)
	}
	if err := e.a.fixture.DB.HostPlugins().ReplaceReported(t.Context(), e.a.fixture.HostID(t), []storage.ReportedPlugin{
		{PluginID: ownTestPlugin, Version: "1.0.0", PublisherKeyID: pluginbundle.SystemPublisherKeyID()},
	}, time.Now()); err != nil {
		t.Fatal(err)
	}
	status, raw = e.do(t, http.MethodGet, "/api/v1/projects/"+e.project+"/plugins/updates", "")
	if status != http.StatusOK || json.Unmarshal(raw, &got) != nil || len(got.Plugins) != 1 ||
		got.Plugins[0].LatestVersion != "1.0.1" || got.Plugins[0].HostsBehind != 1 {
		t.Fatalf("of the server %d: %s", status, raw)
	}
	if status, _ := e.do(t, http.MethodGet, "/api/v1/projects/"+e.project+"/plugins/updates?cursor=junk", ""); status != http.StatusBadRequest {
		t.Fatalf("bad cursor %d", status)
	}
}
