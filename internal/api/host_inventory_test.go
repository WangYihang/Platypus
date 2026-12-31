package api

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func hostsRouterWithHandler(t *testing.T, db *storage.DB, h *HostsHandler) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	cache := optoken.NewCache(64, 30*time.Second)
	rbac := NewRBAC(db, NewTokenVerifier(db, cache))
	r := gin.New()
	RegisterV1HostsRoutes(r, h, rbac)
	return r
}

// fakePluginAgent starts a yamux client session registered under
// agentID and serves every STREAM_TYPE_RPC stream with handle(pc).
func fakePluginAgent(
	t *testing.T, agentID string, handle func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse,
) *core.AgentLinkService {
	t.Helper()
	return fakeRPCAgent(t, agentID, func(req *v2pb.RpcRequest) *v2pb.RpcResponse {
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_PluginCall{PluginCall: handle(req.GetPluginCall())}}
	})
}

// fakeRPCAgent is an agent that answers each call with handle.
func fakeRPCAgent(t *testing.T, agentID string, handle func(*v2pb.RpcRequest) *v2pb.RpcResponse) *core.AgentLinkService {
	t.Helper()
	return fakeStreamAgent(t, agentID, func(_ *v2pb.StreamHeader, stream io.ReadWriteCloser) {
		defer stream.Close()
		var req v2pb.RpcRequest
		if err := link.ReadFrame(stream, &req); err != nil {
			return
		}
		_ = link.WriteFrame(stream, handle(&req))
	})
}

// fakeStreamAgent is an agent that answers each stream with serve.
func fakeStreamAgent(t *testing.T, agentID string, serve func(*v2pb.StreamHeader, io.ReadWriteCloser)) *core.AgentLinkService {
	t.Helper()
	clientConn, serverConn := net.Pipe()
	serverCh := make(chan *link.Session, 1)
	go func() {
		s, err := link.NewServerSession(serverConn)
		if err != nil {
			t.Errorf("server session: %v", err)
			return
		}
		serverCh <- s
	}()
	clientSess, err := link.NewClientSession(clientConn)
	if err != nil {
		t.Fatalf("client session: %v", err)
	}
	serverSess := <-serverCh
	t.Cleanup(func() {
		_ = clientSess.Close()
		_ = serverSess.Close()
	})

	svc := core.NewAgentLinkService()
	svc.Register(agentID, clientSess)

	go func() {
		for {
			hdr, stream, err := serverSess.Accept()
			if err != nil {
				return
			}
			go serve(hdr, stream)
		}
	}()
	return svc
}

func TestHostInventory_EnvAndHistoryGetEndpoints(t *testing.T) {
	r, db := hostsTestSetup(t)
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	stag := seedProjectForAPITest(t, db, "stag", admin)
	host := seedHostForSecurityTest(t, db, proj, "alpha")
	tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)

	// Never collected: 200 with snapshot=null.
	w := probeReqWithPath(r, "GET", "/api/v1/projects/"+proj.ID+"/hosts/"+host.ID+"/env", tok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("env status=%d body=%s", w.Code, w.Body.String())
	}
	var empty operations.HostEnvironmentResult
	if err := json.NewDecoder(w.Body).Decode(&empty); err != nil {
		t.Fatalf("decode env: %v", err)
	}
	if string(empty.Snapshot) != "null" {
		t.Fatalf("snapshot = %s; want null before collection", empty.Snapshot)
	}

	if err := db.EnvSnapshots().Save(context.Background(), &storage.EnvSnapshot{
		HostID: host.ID, ProjectID: proj.ID,
		CollectedAtUnix: 1000, UpdatedAtUnix: 1001,
		Payload: []byte(`{"process_count":1,"processes":[{"pid":7,"environment":{"TOKEN":"raw-secret"}}]}`),
	}); err != nil {
		t.Fatal(err)
	}
	w = probeReqWithPath(r, "GET", "/api/v1/projects/"+proj.ID+"/hosts/"+host.ID+"/env", tok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("env status=%d body=%s", w.Code, w.Body.String())
	}
	var got operations.HostEnvironmentResult
	if err := json.NewDecoder(w.Body).Decode(&got); err != nil {
		t.Fatalf("decode env: %v", err)
	}
	if got.CollectedAtUnix != 1000 || got.UpdatedAtUnix != 1001 {
		t.Fatalf("timestamps = %d/%d", got.CollectedAtUnix, got.UpdatedAtUnix)
	}
	if !strings.Contains(string(got.Snapshot), `"TOKEN":"raw-secret"`) || got.Redaction != inventory.RedactNone {
		t.Fatalf("snapshot did not round-trip raw env: %s (%s)", got.Snapshot, got.Redaction)
	}

	// Cross-project isolation for both endpoints.
	w = probeReqWithPath(r, "GET", "/api/v1/projects/"+stag.ID+"/hosts/"+host.ID+"/env", tok, nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("cross-project env status=%d; want 404", w.Code)
	}
	w = probeReqWithPath(r, "GET", "/api/v1/projects/"+stag.ID+"/hosts/"+host.ID+"/command-history", tok, nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("cross-project history status=%d; want 404", w.Code)
	}

	entries := []*storage.CommandHistoryEntry{
		{Username: "alice", Shell: "zsh", SourcePath: "/home/alice/.zsh_history",
			EntryIndex: 0, LineNo: 1, OccurredAtUnix: 1700000000, Command: "echo one"},
		{Username: "root", Shell: "bash", SourcePath: "/root/.bash_history",
			EntryIndex: 0, LineNo: 1, Command: "echo two"},
	}
	if _, err := db.CommandHistory().UpsertEntries(context.Background(), host.ID, proj.ID, entries, 500); err != nil {
		t.Fatal(err)
	}
	w = probeReqWithPath(r, "GET", "/api/v1/projects/"+proj.ID+"/hosts/"+host.ID+"/command-history?user=alice&limit=10", tok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("history status=%d body=%s", w.Code, w.Body.String())
	}
	var page storage.CommandHistoryPage
	if err := json.NewDecoder(w.Body).Decode(&page); err != nil {
		t.Fatalf("decode history: %v", err)
	}
	if page.Total != 1 || len(page.Entries) != 1 || page.Entries[0].Command != "echo one" {
		t.Fatalf("history page = %+v; want only alice's entry", page)
	}
}

func TestHostInventory_RefreshRequiresLiveAgent(t *testing.T) {
	r, db := hostsTestSetup(t)
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	host := seedHostForSecurityTest(t, db, proj, "alpha")
	tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)

	// No AgentLinkService wired → 503.
	w := probeReqWithPath(r, "POST", "/api/v1/projects/"+proj.ID+"/hosts/"+host.ID+"/env/refresh", tok, nil)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("no-svc refresh status=%d; want 503", w.Code)
	}

	// Wire a live service; host has no agent_id → 404.
	db2, err := storage.Open(":memory:")
	if err != nil {
		t.Fatalf("open db2: %v", err)
	}
	t.Cleanup(func() { _ = db2.Close() })
	admin2 := seedUserForAPITest(t, db2, "admin", user.RoleAdmin)
	proj2 := seedProjectForAPITest(t, db2, "prod2", admin2)
	host2 := seedHostForSecurityTest(t, db2, proj2, "beta")
	h2 := NewHostsHandler(db2).WithAgentLinks(core.NewAgentLinkService())
	r3 := hostsRouterWithHandler(t, db2, h2)
	tok2 := mintBearerForUserID(t, db2, admin2.ID, user.RoleAdmin)
	w = probeReqWithPath(r3, "POST", "/api/v1/projects/"+proj2.ID+"/hosts/"+host2.ID+"/command-history/refresh", tok2, nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("no-agent refresh status=%d body=%s; want 404", w.Code, w.Body.String())
	}
	_ = r
}

// TestHostInventory_RoleBoundaries: viewers read the environment with
// values masked and are refused history and refresh with the missing
// permission named; operators read both; only admins set the policy;
// non-members get nothing.
func TestHostInventory_RoleBoundaries(t *testing.T) {
	r, db := hostsTestSetup(t)
	ctx := context.Background()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	host := seedHostForSecurityTest(t, db, proj, "alpha")
	tokens := map[string]string{}
	for _, role := range []user.Role{user.RoleViewer, user.RoleOperator, user.RoleAdmin} {
		u := seedUserForAPITest(t, db, "p-"+string(role), user.RoleViewer)
		if err := db.Projects().AddMember(ctx, proj.ID, u.ID, role); err != nil {
			t.Fatal(err)
		}
		tokens[string(role)] = mintBearerForUserID(t, db, u.ID, user.RoleViewer)
	}
	outsider := seedUserForAPITest(t, db, "outsider", user.RoleViewer)
	tokens["non-member"] = mintBearerForUserID(t, db, outsider.ID, user.RoleViewer)
	if err := db.EnvSnapshots().Save(ctx, &storage.EnvSnapshot{
		HostID: host.ID, ProjectID: proj.ID, CollectedAtUnix: 1, UpdatedAtUnix: 1,
		Payload: []byte(`{"processes":[{"pid":7,"environment":{"TOKEN":"raw-secret"}}],"files":[]}`),
	}); err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/projects/" + proj.ID
	hostBase := base + "/hosts/" + host.ID
	policy := gin.H{"mode": "masked", "redact_patterns": []string{"*TOKEN*"}}
	cases := []struct {
		method, path string
		body         any
		want         map[string]int
	}{
		{"GET", hostBase + "/env", nil, map[string]int{"viewer": 200, "operator": 200, "admin": 200, "non-member": 403}},
		{"GET", hostBase + "/command-history", nil, map[string]int{"viewer": 403, "operator": 200, "admin": 200, "non-member": 403}},
		{"POST", hostBase + "/env/refresh", nil, map[string]int{"viewer": 403, "operator": 503, "admin": 503, "non-member": 403}},
		{"POST", hostBase + "/command-history/refresh", nil, map[string]int{"viewer": 403, "operator": 503, "admin": 503, "non-member": 403}},
		{"GET", base + "/inventory/policy", nil, map[string]int{"viewer": 200, "operator": 200, "admin": 200, "non-member": 403}},
		{"PUT", base + "/inventory/policy", policy, map[string]int{"viewer": 403, "operator": 403, "admin": 200, "non-member": 403}},
		{"PUT", hostBase + "/inventory/policy", gin.H{"inherit": true}, map[string]int{"viewer": 403, "operator": 403, "admin": 200, "non-member": 403}},
		{"GET", hostBase + "/inventory/status", nil, map[string]int{"viewer": 200, "operator": 200, "admin": 200, "non-member": 403}},
		{"GET", hostBase + "/reports", nil, map[string]int{"viewer": 200, "operator": 200, "admin": 200, "non-member": 403}},
		{"POST", hostBase + "/reports", nil, map[string]int{"viewer": 202, "operator": 202, "admin": 202, "non-member": 403}},
		{"GET", hostBase + "/report/contents", nil, map[string]int{"viewer": 200, "operator": 200, "admin": 200, "non-member": 403}},
		{"GET", base + "/inventory/env/search?name=token", nil, map[string]int{"viewer": 200, "operator": 200, "admin": 200, "non-member": 403}},
		{"GET", base + "/inventory/env/export", nil, map[string]int{"viewer": 200, "operator": 200, "admin": 200, "non-member": 403}},
		{"GET", base + "/inventory/command-history/search", nil, map[string]int{"viewer": 403, "operator": 200, "admin": 200, "non-member": 403}},
		{"GET", base + "/inventory/command-history/export?format=json", nil, map[string]int{"viewer": 403, "operator": 200, "admin": 200, "non-member": 403}},
	}
	for _, tc := range cases {
		for role, want := range tc.want {
			w := probeReqWithPath(r, tc.method, tc.path, tokens[role], tc.body)
			if w.Code != want {
				t.Errorf("%s %s %s: status %d, want %d (%s)", role, tc.method, tc.path, w.Code, want, w.Body.String())
			}
		}
	}

	// The viewer's environment hides values; the denial names the
	// permission it lacks.
	w := probeReqWithPath(r, "GET", hostBase+"/env", tokens["viewer"], nil)
	if strings.Contains(w.Body.String(), "raw-secret") || !strings.Contains(w.Body.String(), `"redaction":"all"`) {
		t.Fatalf("viewer env body: %s", w.Body.String())
	}
	w = probeReqWithPath(r, "GET", hostBase+"/command-history", tokens["viewer"], nil)
	var denied struct{ Error, Permission string }
	if err := json.Unmarshal(w.Body.Bytes(), &denied); err != nil || denied.Permission != "inventory:history" {
		t.Fatalf("viewer history denial body: %s", w.Body.String())
	}
	// The admin's masked policy masks for the operator too.
	w = probeReqWithPath(r, "GET", hostBase+"/env", tokens["operator"], nil)
	if strings.Contains(w.Body.String(), "raw-secret") || !strings.Contains(w.Body.String(), `"redaction":"policy"`) {
		t.Fatalf("operator env under masked policy: %s", w.Body.String())
	}
	w = probeReqWithPath(r, "PUT", base+"/inventory/policy", tokens["admin"], gin.H{"mode": "wide-open"})
	if w.Code != 400 {
		t.Fatalf("invalid mode: status %d", w.Code)
	}
}

func pluginResp(body map[string]any) *v2pb.PluginCallResponse {
	payload, _ := json.Marshal(body)
	return &v2pb.PluginCallResponse{Payload: payload}
}

// TestHostInventory_OtherSystems: on macOS and Windows the policy masks and
// switches off what it does on Linux, for the collectors of that system.
func TestHostInventory_OtherSystems(t *testing.T) {
	for os, file := range map[string]string{
		"darwin":  "/Users/ann/.zsh_history",
		"windows": `C:\Users\ann\AppData\Roaming\Microsoft\Windows\PowerShell\PSReadLine\ConsoleHost_history.txt`,
	} {
		t.Run(os, func(t *testing.T) {
			_, db := hostsTestSetup(t)
			ctx := context.Background()
			admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
			proj := seedProjectForAPITest(t, db, "prod", admin)
			tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)
			host, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
				ProjectID: proj.ID, MachineID: "m", Fingerprint: "fp", OS: os, AgentID: "agent", SeenAt: time.Now().UTC(),
			})
			if err != nil {
				t.Fatal(err)
			}
			svc := fakePluginAgent(t, "agent", func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
				secret := map[string]string{"API_TOKEN": "raw-secret", "LANG": "C"}
				switch pc.GetPluginId() + " " + pc.GetMethod() {
				case "com.platypus.sys-env-" + os + " collect_env":
					return pluginResp(map[string]any{"processes": []any{map[string]any{"pid": 5, "environment": secret}}, "next_after_pid": 5, "done": true})
				case "com.platypus.sys-env-" + os + " collect_env_files":
					return pluginResp(map[string]any{"files": []any{map[string]any{"path": "f", "variables": secret}}, "next_offset": 1, "total": 1, "done": true, "errors": []string{"g: not read"}})
				case "com.platypus.sys-command-history-" + os + " collect_history":
					return pluginResp(map[string]any{"entries": []any{map[string]any{"user": "ann", "source_path": file, "command": "run API_TOKEN=raw-secret"}}, "done": true})
				}
				return &v2pb.PluginCallResponse{Error: "plugin_not_installed: " + pc.GetPluginId()}
			})
			r := hostsRouterWithHandler(t, db, NewHostsHandler(db).WithAgentLinks(svc))
			base := "/api/v1/projects/" + proj.ID
			call := func(method, path string, body any, status int) string {
				t.Helper()
				w := probeReqWithPath(r, method, base+path, tok, body)
				if w.Code != status {
					t.Fatalf("%s %s: status %d, want %d (%s)", method, path, w.Code, status, w.Body)
				}
				return w.Body.String()
			}
			views := []string{"/hosts/" + host.ID + "/env", "/hosts/" + host.ID + "/command-history"}
			for _, v := range views {
				call("POST", v+"/refresh", nil, http.StatusOK)
				if got := call("GET", v, nil, http.StatusOK); !strings.Contains(got, "raw-secret") {
					t.Errorf("%s: not collected: %s", v, got)
				}
			}
			if got := call("GET", views[0], nil, http.StatusOK); !strings.Contains(got, "g: not read") {
				t.Errorf("what a file page could not read is missing: %s", got)
			}
			call("PUT", "/inventory/policy", gin.H{"mode": "masked", "redact_patterns": []string{"*TOKEN*"}}, http.StatusOK)
			for _, v := range views {
				if got := call("GET", v, nil, http.StatusOK); strings.Contains(got, "raw-secret") || !strings.Contains(got, inventory.Mask) {
					t.Errorf("%s: not masked: %s", v, got)
				}
			}
			call("PUT", "/inventory/policy", gin.H{"mode": "disabled"}, http.StatusOK)
			for _, v := range views {
				call("POST", v+"/refresh", nil, http.StatusConflict)
			}
		})
	}
}

// Every collection answers 202 while the host is being read, so none may take
// that for an error. The routes come from the router, so a new one is checked too.
func TestHostInventory_RefreshAnswersWhileItIsRead(t *testing.T) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	const agentID = "agent-alpha"
	host, err := db.Hosts().Upsert(t.Context(), &storage.HostIdentity{
		ProjectID: proj.ID, MachineID: "m-alpha", Fingerprint: "fp-alpha", Hostname: "alpha", OS: "linux", SeenAt: time.Now().UTC(), AgentID: agentID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := settings.New(db, nil).Set(t.Context(), settings.KeyVulnerabilitiesEnabled, "true", admin.ID); err != nil {
		t.Fatal(err)
	}
	// With nothing skipped, also what is off by default.
	if err := db.InventoryPolicies().Put(t.Context(), &storage.InventoryPolicy{ProjectID: proj.ID, Mode: storage.InventoryModeFull}); err != nil {
		t.Fatal(err)
	}
	links := fakePluginAgent(t, agentID, func(*v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		return &v2pb.PluginCallResponse{Error: "asked although the host is being read"}
	})
	tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)
	r := hostsRouterWithHandler(t, db, NewHostsHandler(db).WithAgentLinks(links))
	for _, kind := range inventory.Kinds {
		if _, _, err := db.HostWork().BeginRead(t.Context(), host, admin.ID, kind, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	const hosts = "/api/v1/projects/:pid/hosts/:hid/"
	n := 0
	for _, route := range r.Routes() {
		if route.Method != http.MethodPost || !strings.HasPrefix(route.Path, hosts) || !strings.HasSuffix(route.Path, "/refresh") {
			continue
		}
		n++
		w := probeReqWithPath(r, "POST", strings.NewReplacer(":pid", proj.ID, ":hid", host.ID).Replace(route.Path), tok, nil)
		if w.Code != http.StatusAccepted || !strings.Contains(w.Body.String(), `"reading_since_unix"`) {
			t.Errorf("%s: %d %s", route.Path, w.Code, w.Body)
		}
	}
	if n < 15 {
		t.Errorf("only %d routes", n)
	}
}
