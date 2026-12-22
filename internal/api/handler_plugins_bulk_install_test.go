package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// bulkInstallServer serves the plugin routes for one connected agent
// (answered by onMgmt) and one seeded, never connected agent in the
// same project.
func bulkInstallServer(t *testing.T, onMgmt func(*v2pb.PluginMgmtRequest, io.ReadWriteCloser)) (*pluginsTestAgent, *httptest.Server) {
	t.Helper()
	a := setupPluginsAgent(t, "agent-bulk-on", onMgmt)
	if _, err := a.fixture.DB.Hosts().Upsert(context.Background(), &storage.HostIdentity{
		ProjectID: a.fixture.ProjectID, MachineID: "m-off", Fingerprint: "fp-off", Hostname: "off",
		OS: "linux", SeenAt: time.Now().UTC(), AgentID: "agent-bulk-off",
	}); err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	registerPluginsRoute(r, a)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return a, srv
}

func postBulkInstall(t *testing.T, a *pluginsTestAgent, srv *httptest.Server, body string) (int, []byte) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/projects/"+a.fixture.ProjectID+"/agents/bulk/install_plugin", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+a.fixture.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

// An inline build is decoded once and installed on every agent; the
// agent that is not connected is reported offline, in request order.
func TestBulkInstallPlugin_Inline(t *testing.T) {
	gotWasm := make(chan string, 1)
	a, srv := bulkInstallServer(t, func(req *v2pb.PluginMgmtRequest, stream io.ReadWriteCloser) {
		if req.GetInstall().GetPluginId() != "com.example.x" {
			t.Errorf("install request %+v", req.GetInstall())
		}
		for i := 0; i < 3; i++ {
			var c v2pb.PluginInstallChunk
			_ = link.ReadFrame(stream, &c)
			if c.GetKind() == v2pb.PluginInstallChunk_KIND_WASM {
				gotWasm <- string(c.GetData())
			}
		}
		_ = link.WriteFrame(stream, &v2pb.PluginInstallProgress{Phase: v2pb.PluginInstallProgress_PHASE_INSTALLED})
	})
	pub := newTestPublisher(t)
	pub.trust(t, a.fixture.DB)
	body := bulkInlineBody(t, pub, []string{"agent-bulk-on", "agent-bulk-off"})
	status, raw := postBulkInstall(t, a, srv, body)
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, raw)
	}
	var got bulkInstallResponse
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.PluginID != "com.example.x" || len(got.Results) != 2 {
		t.Fatalf("response %+v", got)
	}
	if r := got.Results[0]; r.AgentID != "agent-bulk-on" || r.Status != "installed" || len(r.Progress) != 1 {
		t.Errorf("online agent: %+v", r)
	}
	if r := got.Results[1]; r.AgentID != "agent-bulk-off" || r.Status != "offline" {
		t.Errorf("offline agent: %+v", r)
	}
	if w := <-gotWasm; w != "WASM" {
		t.Errorf("agent got wasm %q", w)
	}
}

// bulkInlineBody is an inline bulk install of com.example.x@1.0.0
// signed by pub.
func bulkInlineBody(t *testing.T, pub testPublisher, agentIDs []string) string {
	t.Helper()
	b64 := func(s []byte) string { return base64.StdEncoding.EncodeToString(s) }
	body, _ := json.Marshal(map[string]any{
		"agent_ids": agentIDs, "selector": "tag:env=prod",
		"source": "inline", "plugin_id": "com.example.x", "version": "1.0.0", "granted_capabilities": []string{"log"},
		"publisher_pubkey": pub.Pubkey, "manifest_b64": b64(pub.manifest("com.example.x", "1.0.0")),
		"wasm_b64": b64([]byte("WASM")), "signature_b64": b64(pub.sign(t, pub.manifest("com.example.x", "1.0.0"), []byte("WASM"))),
	})
	return string(body)
}

// A build signed by a key the server does not trust is refused once,
// as publisherRefusedJSON, before any agent gets it (#475).
func TestBulkInstallPlugin_UntrustedPublisherRefusedOnce(t *testing.T) {
	a, srv := bulkInstallServer(t, func(*v2pb.PluginMgmtRequest, io.ReadWriteCloser) {
		t.Error("no install may reach the agent")
	})
	pub := newTestPublisher(t)
	status, raw := postBulkInstall(t, a, srv, bulkInlineBody(t, pub, []string{"agent-bulk-on", "agent-bulk-off"}))
	var got publisherRefusedJSON
	_ = json.Unmarshal(raw, &got)
	if status != http.StatusConflict || got.Code != "publisher_not_trusted" || got.KeyID != pub.KeyID ||
		got.PluginID != "com.example.x" || got.Version != "1.0.0" {
		t.Fatalf("status %d: %s", status, raw)
	}
}

// Bad bodies are refused before any agent is reached: an unknown
// source, an inline source without its artefacts, and a marketplace
// source on a server without a catalog.
func TestBulkInstallPlugin_BadRequests(t *testing.T) {
	a, srv := bulkInstallServer(t, func(*v2pb.PluginMgmtRequest, io.ReadWriteCloser) {
		t.Error("no install may reach the agent")
	})
	for name, tc := range map[string]struct {
		body string
		want int
		msg  string
	}{
		"unknown source": {`{"agent_ids":["agent-bulk-on"],"source":"ftp","plugin_id":"p","version":"1"}`, http.StatusBadRequest, "oneof"},
		"inline without artefacts": {`{"agent_ids":["agent-bulk-on"],"source":"inline","plugin_id":"p","version":"1"}`,
			http.StatusBadRequest, "inline source needs"},
		"no catalog": {`{"agent_ids":["agent-bulk-on"],"source":"marketplace","plugin_id":"p","version":"1"}`,
			http.StatusServiceUnavailable, "marketplace catalog not configured"},
		"agent of no project": {`{"agent_ids":["agent-bulk-on","nope"],"source":"marketplace","plugin_id":"p","version":"1"}`,
			http.StatusForbidden, "agent nope not in project"},
	} {
		status, raw := postBulkInstall(t, a, srv, tc.body)
		if status != tc.want || !strings.Contains(string(raw), tc.msg) {
			t.Errorf("%s: %d %s, want %d containing %q", name, status, raw, tc.want, tc.msg)
		}
	}
}
