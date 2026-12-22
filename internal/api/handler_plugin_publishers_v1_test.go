package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	agentplugin "github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The publisher trust list over REST (#475): admin:settings lists,
// trusts and untrusts keys; anyone else is refused.
func TestPluginPublishersRoutes(t *testing.T) {
	f := newAgentRouteFixture(t, "agent-publishers")
	viewer := seedUserForAPITest(t, f.DB, "publisher-viewer", user.RoleViewer)
	viewerTok := mintSessionForTest(t, f.DB, viewer)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterV1PluginPublisherRoutes(r, f.RBAC)
	srv := httptest.NewServer(r)
	defer srv.Close()

	do := func(tok, method, path, body string) (int, []byte) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+"/api/v1/plugins/publishers"+path, strings.NewReader(body))
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, raw
	}
	pub := newTestPublisher(t)
	trustBody := `{"pubkey":` + jsonString(pub.Pubkey) + `,"name":"Acme"}`

	if code, _ := do("", http.MethodGet, "", ""); code != http.StatusUnauthorized {
		t.Errorf("anonymous list: %d", code)
	}
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "", ""},
		{http.MethodPut, "/" + pub.KeyID, trustBody},
		{http.MethodPut, "/" + pub.KeyID, `{`},
		{http.MethodDelete, "/" + pub.KeyID, ""},
	} {
		if code, raw := do(viewerTok, c.method, c.path, c.body); code != http.StatusForbidden {
			t.Errorf("viewer %s %s: %d %s", c.method, c.path, code, raw)
		}
	}

	if code, raw := do(f.Token, http.MethodPut, "/"+pub.KeyID, `{}`); code != http.StatusBadRequest {
		t.Errorf("no pubkey: %d %s", code, raw)
	}
	if code, raw := do(f.Token, http.MethodPut, "/0000000000000000", trustBody); code != http.StatusBadRequest {
		t.Errorf("wrong key id: %d %s", code, raw)
	}
	code, raw := do(f.Token, http.MethodPut, "/"+pub.KeyID, trustBody)
	var trusted operations.PluginPublisherView
	_ = json.Unmarshal(raw, &trusted)
	if code != http.StatusOK || trusted.KeyID != pub.KeyID || trusted.Name != "Acme" || trusted.Status != "trusted" {
		t.Fatalf("trust: %d %s", code, raw)
	}

	code, raw = do(f.Token, http.MethodGet, "", "")
	var list pluginPublishersJSON
	_ = json.Unmarshal(raw, &list)
	if code != http.StatusOK || len(list.Publishers) != 2 ||
		list.Publishers[0].KeyID != agentplugin.SystemPublisherKeyID() || list.Publishers[0].Status != "system" ||
		list.Publishers[1].KeyID != pub.KeyID || list.Publishers[1].Status != "trusted" {
		t.Fatalf("list: %d %s", code, raw)
	}
	code, raw = do(f.Token, http.MethodGet, "?limit=1", "")
	var first pluginPublishersJSON
	_ = json.Unmarshal(raw, &first)
	if code != http.StatusOK || len(first.Publishers) != 1 || first.NextCursor == "" {
		t.Fatalf("page 1: %d %s", code, raw)
	}
	code, raw = do(f.Token, http.MethodGet, "?limit=1&cursor="+first.NextCursor, "")
	var second pluginPublishersJSON
	_ = json.Unmarshal(raw, &second)
	if code != http.StatusOK || len(second.Publishers) != 1 || second.Publishers[0].KeyID != pub.KeyID || second.NextCursor != "" {
		t.Fatalf("page 2: %d %s", code, raw)
	}
	if code, raw := do(f.Token, http.MethodGet, "?limit=x", ""); code != http.StatusBadRequest {
		t.Errorf("bad limit: %d %s", code, raw)
	}

	if code, raw := do(f.Token, http.MethodDelete, "/"+pub.KeyID, ""); code != http.StatusNoContent {
		t.Errorf("untrust: %d %s", code, raw)
	}
	if code, raw := do(f.Token, http.MethodDelete, "/ffffffffffffffff", ""); code != http.StatusNotFound {
		t.Errorf("untrust unknown: %d %s", code, raw)
	}
}

// A single install signed by an untrusted key answers 409 with the
// key id, before the agent sees anything.
func TestAgentPluginsV1_InstallRefusesUntrustedPublisher(t *testing.T) {
	a := setupPluginsAgent(t, "agent-plug-untrusted", func(*v2pb.PluginMgmtRequest, io.ReadWriteCloser) {
		t.Error("refused install reached the agent")
	})
	gin.SetMode(gin.TestMode)
	r := gin.New()
	registerPluginsRoute(r, a)
	srv := httptest.NewServer(r)
	defer srv.Close()

	pub := newTestPublisher(t)
	body := `{"plugin_id":"com.example.foo","version":"1.0.0",` +
		`"publisher_pubkey":` + jsonString(pub.Pubkey) + `,` +
		`"manifest_b64":"` + b64(string(pub.manifest("com.example.foo", "1.0.0"))) + `",` +
		`"wasm_b64":"` + b64("wasm") + `","signature_b64":"` + b64(string(pub.sign(t, pub.manifest("com.example.foo", "1.0.0"), []byte("wasm")))) + `"}`
	resp := a.authed(t, http.MethodPost, srv.URL, "/plugins", body)
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var got publisherRefusedJSON
	_ = json.Unmarshal(raw, &got)
	if resp.StatusCode != http.StatusConflict || got.Code != "publisher_not_trusted" || got.KeyID != pub.KeyID ||
		got.PluginID != "com.example.foo" || !strings.Contains(got.Error, pub.KeyID) {
		t.Fatalf("status = %d body = %s", resp.StatusCode, raw)
	}
}
