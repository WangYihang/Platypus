package api

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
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

// proofPluginRequest is what the server sends sys-home-proof's
// write_proof (the plugin's side of the contract).
type proofPluginRequest struct {
	Token     string `json:"token"`
	IssuedAt  string `json:"issued_at"`
	WrittenAt string `json:"written_at"`
	HostID    string `json:"host_id"`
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
	var seen []proofPluginRequest
	svc := fakePluginAgent(t, agentID, func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		var req proofPluginRequest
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
