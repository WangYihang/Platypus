package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// install_marketplace: with a row, a publisher key and an agent that installs
// it works; without the publisher key (an old index) it answers 502 and opens
// no stream to the agent. The install on the agent is tested in
// TestAgentPluginsV1_Install.

// stubFetcher is an in-memory ArtefactFetcher keyed by URL.
type stubFetcher map[string][]byte

func (s stubFetcher) Fetch(_ context.Context, url string) ([]byte, error) {
	if b, ok := s[url]; ok {
		return b, nil
	}
	return nil, http.ErrServerClosed // arbitrary non-nil error
}

func TestInstallFromMarketplace_HappyPath(t *testing.T) {
	wasm := []byte("FAKE-WASM-BYTES")
	// The key the index lists for the row is trusted implicitly:
	// nothing stored, unknown publishers not allowed.
	pub := newTestPublisher(t)
	manifest := pub.manifest("com.example.x", "1.0.0")
	sig := pub.sign(t, manifest, wasm)
	wasmHash := sha256.Sum256(wasm)

	catalogRow := MarketplaceRow{
		PluginID:        "com.example.x",
		Version:         "1.0.0",
		PublisherKeyID:  pub.KeyID,
		PublisherPubkey: []byte(pub.Pubkey),
		WasmURL:         "https://example.test/x.wasm",
		SignatureURL:    "https://example.test/x.wasm.minisig",
		ManifestURL:     "https://example.test/plugin.yaml",
		WasmSHA256Hex:   hex.EncodeToString(wasmHash[:]),
	}

	a := setupPluginsAgent(t, "agent-mkt-happy",
		func(req *v2pb.PluginMgmtRequest, stream io.ReadWriteCloser) {
			install := req.GetInstall()
			if install == nil {
				t.Errorf("expected install op")
				return
			}
			if string(install.GetPublisherPubkey()) != string(catalogRow.PublisherPubkey) {
				t.Errorf("publisher pubkey not threaded through: got %q",
					install.GetPublisherPubkey())
			}
			if install.GetPluginId() != "com.example.x" {
				t.Errorf("plugin_id = %q", install.GetPluginId())
			}
			// Drain the three install chunks the handler pushes.
			for i := 0; i < 3; i++ {
				var c v2pb.PluginInstallChunk
				_ = link.ReadFrame(stream, &c)
			}
			// Emit a terminal PHASE_INSTALLED so the handler renders
			// status="installed".
			_ = link.WriteFrame(stream, &v2pb.PluginInstallProgress{
				Phase: v2pb.PluginInstallProgress_PHASE_INSTALLED,
			})
		},
	)

	files := stubFetcher{catalogRow.ManifestURL: manifest, catalogRow.WasmURL: wasm, catalogRow.SignatureURL: sig}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := NewAgentPluginsHandler(a.svc).WithMarketplace(
		CatalogFunc(func(_ context.Context, id, ver string) (MarketplaceRow, bool, error) {
			if id == catalogRow.PluginID && ver == catalogRow.Version {
				return catalogRow, true, nil
			}
			return MarketplaceRow{}, false, nil
		}),
		files,
	)
	RegisterV1AgentPluginRoutes(r, h, a.fixture.RBAC)
	srv := httptest.NewServer(r)
	defer srv.Close()

	// What the dialog shows names the files, and only those are installed.
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/marketplace/plugins/com.example.x/versions/1.0.0", nil)
	req.Header.Set("Authorization", "Bearer "+a.fixture.Token)
	view, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer view.Body.Close()
	var shown marketplaceBuildInfo
	if err := json.NewDecoder(view.Body).Decode(&shown); err != nil || shown.BundleInfo == nil || len(shown.Capabilities) == 0 {
		t.Fatalf("shown = %+v, %v", shown, err)
	}
	install := func(sha256 string) *http.Response {
		return a.authed(t, http.MethodPost, srv.URL, "/plugins/install_marketplace",
			`{"plugin_id":"com.example.x","version":"1.0.0","granted_capabilities":["log"],"build_sha256":"`+sha256+`"}`)
	}
	files[catalogRow.ManifestURL] = append(slices.Clone(manifest), '\n')
	files[catalogRow.SignatureURL] = pub.sign(t, files[catalogRow.ManifestURL], wasm)
	refused := install(shown.BuildSHA256)
	defer refused.Body.Close()
	if b, _ := io.ReadAll(refused.Body); refused.StatusCode != http.StatusConflict || !strings.Contains(string(b), `"build_changed"`) {
		t.Fatalf("other files: %d %s", refused.StatusCode, b)
	}
	files[catalogRow.ManifestURL], files[catalogRow.SignatureURL] = manifest, sig
	resp := install(shown.BuildSHA256)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, body = %s", resp.StatusCode, b)
	}

	var got installResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Status != "installed" {
		t.Errorf("status = %q, want installed", got.Status)
	}
}

func TestInstallFromMarketplace_NoPublisherKeyReturns502(t *testing.T) {
	a := setupPluginsAgent(t, "agent-mkt-nokey",
		func(_ *v2pb.PluginMgmtRequest, _ io.ReadWriteCloser) {
			t.Errorf("agent should not receive any mgmt op when pubkey is missing")
		},
	)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := NewAgentPluginsHandler(a.svc).WithMarketplace(
		CatalogFunc(func(_ context.Context, id, ver string) (MarketplaceRow, bool, error) {
			return MarketplaceRow{
				PluginID:     id,
				Version:      ver,
				WasmURL:      "https://example/wasm",
				SignatureURL: "https://example/sig",
				ManifestURL:  "https://example/manifest",
				// PublisherPubkey deliberately empty.
			}, true, nil
		}),
		stubFetcher{
			"https://example/wasm":     []byte("ignored"),
			"https://example/sig":      []byte("ignored"),
			"https://example/manifest": []byte("ignored"),
		},
	)
	RegisterV1AgentPluginRoutes(r, h, a.fixture.RBAC)
	srv := httptest.NewServer(r)
	defer srv.Close()

	body := `{"plugin_id":"com.example.x","version":"1.0.0"}`
	resp := a.authed(t, http.MethodPost, srv.URL, "/plugins/install_marketplace", body)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		b, _ := io.ReadAll(resp.Body)
		t.Errorf("status = %d, want 502; body = %s", resp.StatusCode, b)
	}
}

func TestInstallFromMarketplace_NoCatalogReturns503(t *testing.T) {
	a := setupPluginsAgent(t, "agent-mkt-nocat",
		func(_ *v2pb.PluginMgmtRequest, _ io.ReadWriteCloser) {
			t.Errorf("agent should not receive any mgmt op when catalog is unwired")
		},
	)
	// No WithMarketplace decoration → catalog + fetcher are nil.
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := NewAgentPluginsHandler(a.svc)
	RegisterV1AgentPluginRoutes(r, h, a.fixture.RBAC)
	srv := httptest.NewServer(r)
	defer srv.Close()

	body := `{"plugin_id":"com.example.x","version":"1.0.0"}`
	resp := a.authed(t, http.MethodPost, srv.URL, "/plugins/install_marketplace", body)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		b, _ := io.ReadAll(resp.Body)
		t.Errorf("status = %d, want 503; body = %s", resp.StatusCode, b)
	}
}
