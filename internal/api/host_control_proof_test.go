package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func seedHostWithAgentForProof(
	t *testing.T, db *storage.DB, proj *storage.Project, name, agentID string,
) *storage.Host {
	t.Helper()
	host, err := db.Hosts().Upsert(context.Background(), &storage.HostIdentity{
		ProjectID:   proj.ID,
		MachineID:   "m-" + name,
		Fingerprint: "fp-" + name,
		Hostname:    name,
		OS:          "linux",
		SeenAt:      time.Now().UTC(),
		AgentID:     agentID,
	})
	if err != nil {
		t.Fatalf("seed host %s: %v", name, err)
	}
	return host
}

func TestNewHomeProofToken(t *testing.T) {
	a, err := newHomeProofToken()
	if err != nil {
		t.Fatalf("newHomeProofToken: %v", err)
	}
	b, err := newHomeProofToken()
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 43 {
		t.Fatalf("token length = %d; want 43 (32 bytes base64url without padding)", len(a))
	}
	if strings.ContainsAny(a, "=+/") {
		t.Fatalf("token %q is not raw base64url", a)
	}
	if a == b {
		t.Fatalf("two generated tokens matched: %q", a)
	}
}

func TestWriteHostControlProof_StableTokenRetryAndAutoHook(t *testing.T) {
	_, db := hostsTestSetup(t)
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	const agentID = "agent-proof"
	host := seedHostWithAgentForProof(t, db, proj, "alpha", agentID)

	var mu sync.Mutex
	var requests []pluginWriteProofRequest
	var fail atomic.Bool
	svc := fakePluginAgent(t, agentID, func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		if pc.GetPluginId() != SysHomeProofPluginID || pc.GetMethod() != sysHomeProofMethod {
			return &v2pb.PluginCallResponse{Error: "unexpected plugin call"}
		}
		var req pluginWriteProofRequest
		if err := json.Unmarshal(pc.GetPayload(), &req); err != nil {
			return &v2pb.PluginCallResponse{Error: "bad payload"}
		}
		mu.Lock()
		requests = append(requests, req)
		mu.Unlock()
		if fail.Load() {
			return &v2pb.PluginCallResponse{Error: "write_proof: boom"}
		}
		return pluginResp(map[string]any{
			"path":          "/home/alice/.platypus/proof.json",
			"bytes_written": 120,
			"status":        "written",
		})
	})

	ctx := context.Background()
	first, err := writeHostControlProof(ctx, svc, db, host)
	if err != nil {
		t.Fatalf("write#1: %v", err)
	}
	if len(first.Token) != 43 || first.IssuedAt == "" || first.WrittenAt == "" ||
		first.Path != "/home/alice/.platypus/proof.json" || first.LastError != "" {
		t.Fatalf("first proof = %+v", first)
	}
	if _, err := time.Parse(time.RFC3339, first.IssuedAt); err != nil {
		t.Fatalf("issued_at %q: %v", first.IssuedAt, err)
	}
	second, err := writeHostControlProof(ctx, svc, db, host)
	if err != nil {
		t.Fatalf("write#2: %v", err)
	}
	if second.Token != first.Token || second.IssuedAt != first.IssuedAt {
		t.Fatalf("token/issued_at changed across writes: %+v -> %+v", first, second)
	}

	mu.Lock()
	if len(requests) != 2 {
		t.Fatalf("plugin calls = %d; want 2", len(requests))
	}
	for i, req := range requests {
		if req.Token != first.Token || req.IssuedAt != first.IssuedAt ||
			req.WrittenAt == "" || req.HostID != host.ID {
			t.Fatalf("request[%d] = %+v", i, req)
		}
	}
	mu.Unlock()

	// Failure records last_error, keeps the token, and the next write
	// clears it after retrying with the same token.
	fail.Store(true)
	failed, err := writeHostControlProof(ctx, svc, db, host)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("write#3 err = %v; want boom", err)
	}
	if failed.Token != first.Token || !strings.Contains(failed.LastError, "boom") {
		t.Fatalf("failed proof = %+v", failed)
	}
	stored, err := db.HostControlProofs().Get(ctx, host.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Token != first.Token || !strings.Contains(stored.LastError, "boom") {
		t.Fatalf("stored failure = %+v", stored)
	}

	fail.Store(false)
	h := &AgentLinkHandler{svc: svc, db: db}
	h.writeHostControlProofForAgent(agentID, host.ProjectID)
	recovered, err := db.HostControlProofs().Get(ctx, host.ID)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Token != first.Token || recovered.LastError != "" || recovered.WrittenAt == "" {
		t.Fatalf("after auto-hook retry = %+v", recovered)
	}
	mu.Lock()
	if len(requests) != 4 {
		t.Fatalf("plugin calls after auto hook = %d; want 4", len(requests))
	}
	mu.Unlock()

	// Wrong project id skips the write.
	h.writeHostControlProofForAgent(agentID, "other-project")
	mu.Lock()
	if len(requests) != 4 {
		t.Fatalf("wrong-project auto hook called plugin: %d calls", len(requests))
	}
	mu.Unlock()
}

func TestHostControlProof_GetRotateAndCrossProject(t *testing.T) {
	r, db := hostsTestSetup(t)
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	stag := seedProjectForAPITest(t, db, "stag", admin)
	host := seedHostForSecurityTest(t, db, proj, "alpha")
	tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)
	base := "/api/v1/projects/" + proj.ID + "/hosts/" + host.ID + "/control-proof"

	// Before any token is issued: 200 with empty fields.
	w := probeReqWithPath(r, "GET", base, tok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("GET empty status=%d body=%s", w.Code, w.Body.String())
	}
	var initial hostControlProofResponse
	if err := json.NewDecoder(w.Body).Decode(&initial); err != nil {
		t.Fatal(err)
	}
	if initial.HostID != host.ID || initial.ProjectID != proj.ID || initial.Token != "" {
		t.Fatalf("initial = %+v", initial)
	}

	// Rotate with no live agent service still persists a token.
	w = probeReqWithPath(r, "POST", base+"/rotate", tok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("rotate status=%d body=%s", w.Code, w.Body.String())
	}
	var rotated hostControlProofResponse
	if err := json.NewDecoder(w.Body).Decode(&rotated); err != nil {
		t.Fatal(err)
	}
	if len(rotated.Token) != 43 || rotated.IssuedAt == "" ||
		rotated.WrittenAt != "" || rotated.Path != "" {
		t.Fatalf("rotated = %+v", rotated)
	}

	w = probeReqWithPath(r, "GET", base, tok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("GET status=%d", w.Code)
	}
	var fetched hostControlProofResponse
	if err := json.NewDecoder(w.Body).Decode(&fetched); err != nil {
		t.Fatal(err)
	}
	if fetched.Token != rotated.Token || fetched.IssuedAt != rotated.IssuedAt {
		t.Fatalf("fetched = %+v; rotated = %+v", fetched, rotated)
	}

	// Cross-project isolation.
	other := "/api/v1/projects/" + stag.ID + "/hosts/" + host.ID + "/control-proof"
	if w := probeReqWithPath(r, "GET", other, tok, nil); w.Code != http.StatusNotFound {
		t.Fatalf("cross-project GET status=%d; want 404", w.Code)
	}
	if w := probeReqWithPath(r, "POST", other+"/rotate", tok, nil); w.Code != http.StatusNotFound {
		t.Fatalf("cross-project rotate status=%d; want 404", w.Code)
	}
}

func TestRotateHostControlProof_WritesImmediatelyWhenConnected(t *testing.T) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	const agentID = "agent-rotate"
	host := seedHostWithAgentForProof(t, db, proj, "alpha", agentID)
	tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)

	var mu sync.Mutex
	var seen []pluginWriteProofRequest
	svc := fakePluginAgent(t, agentID, func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		var req pluginWriteProofRequest
		_ = json.Unmarshal(pc.GetPayload(), &req)
		mu.Lock()
		seen = append(seen, req)
		mu.Unlock()
		return pluginResp(map[string]any{
			"path":          "/home/bob/.platypus/proof.json",
			"bytes_written": 110,
			"status":        "written",
		})
	})
	r := hostsRouterWithHandler(t, db, NewHostsHandler(db).WithAgentLinks(svc))
	base := "/api/v1/projects/" + proj.ID + "/hosts/" + host.ID + "/control-proof"

	w := probeReqWithPath(r, "POST", base+"/rotate", tok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("rotate status=%d body=%s", w.Code, w.Body.String())
	}
	var resp hostControlProofResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Token) != 43 || resp.WrittenAt == "" || resp.LastError != "" ||
		resp.Path != "/home/bob/.platypus/proof.json" {
		t.Fatalf("rotate response = %+v", resp)
	}
	mu.Lock()
	if len(seen) != 1 {
		t.Fatalf("plugin calls = %d; want 1", len(seen))
	}
	req := seen[0]
	mu.Unlock()
	if req.Token != resp.Token || req.IssuedAt != resp.IssuedAt ||
		req.WrittenAt != resp.WrittenAt || req.HostID != host.ID {
		t.Fatalf("plugin request = %+v; response = %+v", req, resp)
	}
	stored, err := db.HostControlProofs().Get(context.Background(), host.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Token != resp.Token || stored.WrittenAt != resp.WrittenAt || stored.LastError != "" {
		t.Fatalf("stored = %+v", stored)
	}

	// An offline agent still persists the rotated token, but is not
	// called and does not get a spurious last_error.
	offlineHost := seedHostWithAgentForProof(t, db, proj, "beta", "agent-offline")
	offlineBase := "/api/v1/projects/" + proj.ID + "/hosts/" + offlineHost.ID + "/control-proof"
	w = probeReqWithPath(r, "POST", offlineBase+"/rotate", tok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("offline rotate status=%d body=%s", w.Code, w.Body.String())
	}
	var offlineResp hostControlProofResponse
	if err := json.NewDecoder(w.Body).Decode(&offlineResp); err != nil {
		t.Fatal(err)
	}
	if len(offlineResp.Token) != 43 || offlineResp.WrittenAt != "" || offlineResp.LastError != "" {
		t.Fatalf("offline rotate = %+v", offlineResp)
	}
	mu.Lock()
	if len(seen) != 1 {
		t.Fatalf("offline rotate called plugin: %d calls", len(seen))
	}
	mu.Unlock()
}
