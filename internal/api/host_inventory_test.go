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
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/optoken"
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
			_, stream, err := serverSess.Accept()
			if err != nil {
				return
			}
			go func(stream io.ReadWriteCloser) {
				defer stream.Close()
				var req v2pb.RpcRequest
				if err := link.ReadFrame(stream, &req); err != nil {
					return
				}
				pcResp := handle(req.GetPluginCall())
				_ = link.WriteFrame(stream, &v2pb.RpcResponse{
					Payload: &v2pb.RpcResponse_PluginCall{PluginCall: pcResp},
				})
			}(stream)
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
	var empty hostEnvResponse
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
	var got hostEnvResponse
	if err := json.NewDecoder(w.Body).Decode(&got); err != nil {
		t.Fatalf("decode env: %v", err)
	}
	if got.CollectedAtUnix != 1000 || got.UpdatedAtUnix != 1001 {
		t.Fatalf("timestamps = %d/%d", got.CollectedAtUnix, got.UpdatedAtUnix)
	}
	if !strings.Contains(string(got.Snapshot), `"TOKEN":"raw-secret"`) {
		t.Fatalf("snapshot did not round-trip raw env: %s", got.Snapshot)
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

	// No AgentLinkService wired → 501.
	w := probeReqWithPath(r, "POST", "/api/v1/projects/"+proj.ID+"/hosts/"+host.ID+"/env/refresh", tok, nil)
	if w.Code != http.StatusNotImplemented {
		t.Fatalf("no-svc refresh status=%d; want 501", w.Code)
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

func TestCollectHostEnvironment_PaginatesAndPersistsUnredacted(t *testing.T) {
	_, db := hostsTestSetup(t)
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	host := seedHostForSecurityTest(t, db, proj, "alpha")
	host.AgentID = "agent-env"
	const agentID = "agent-env"

	svc := fakePluginAgent(t, agentID, func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		if pc.GetPluginId() != SysEnvPluginID {
			return &v2pb.PluginCallResponse{Error: "unexpected plugin"}
		}
		var req map[string]any
		_ = json.Unmarshal(pc.GetPayload(), &req)
		switch pc.GetMethod() {
		case sysEnvCollectMethod:
			after := int(req["after_pid"].(float64))
			if after == 0 {
				return pluginResp(map[string]any{
					"processes": []map[string]any{{
						"pid": 1, "ppid": 0, "uid": 0, "gid": 0, "user": "root",
						"name": "init", "environment": map[string]string{"FOO": "bar"},
					}},
					"next_after_pid": 1, "done": false, "agent_pid": 99,
				})
			}
			return pluginResp(map[string]any{
				"processes": []map[string]any{{
					"pid": 2, "ppid": 0, "uid": 1000, "gid": 1000, "user": "alice",
					"name": "worker", "environment": map[string]string{"TOKEN": "raw-value"},
				}},
				"next_after_pid": 2, "done": true, "agent_pid": 99,
			})
		case sysEnvFilesMethod:
			return pluginResp(map[string]any{
				"files": []map[string]any{{
					"path": "/etc/environment", "kind": "environment", "user": "",
					"variables": map[string]string{"PATH": "/usr/bin"},
				}},
				"next_offset": 1, "total": 1, "done": true,
			})
		default:
			return &v2pb.PluginCallResponse{Error: "unexpected method"}
		}
	})

	snap, err := collectHostEnvironment(context.Background(), svc, db, host)
	if err != nil {
		t.Fatalf("collectHostEnvironment: %v", err)
	}
	if snap.ProcessCount != 2 || snap.FileCount != 1 || snap.VariableCount != 3 {
		t.Fatalf("snapshot counts = %d/%d/%d; want 2/1/3",
			snap.ProcessCount, snap.FileCount, snap.VariableCount)
	}
	if snap.AgentPID != 99 {
		t.Fatalf("agent_pid = %d; want 99", snap.AgentPID)
	}
	stored, err := db.EnvSnapshots().Get(context.Background(), host.ID)
	if err != nil {
		t.Fatalf("stored snapshot: %v", err)
	}
	if !strings.Contains(string(stored.Payload), `"TOKEN":"raw-value"`) {
		t.Fatalf("stored payload lost raw env value: %s", stored.Payload)
	}
}

func TestCollectHostCommandHistory_PaginatesAndDedupes(t *testing.T) {
	_, db := hostsTestSetup(t)
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	host := seedHostForSecurityTest(t, db, proj, "alpha")
	host.AgentID = "agent-hist"
	const agentID = "agent-hist"

	svc := fakePluginAgent(t, agentID, func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		if pc.GetPluginId() != SysCommandHistoryPluginID {
			return &v2pb.PluginCallResponse{Error: "unexpected plugin"}
		}
		var req map[string]any
		_ = json.Unmarshal(pc.GetPayload(), &req)
		if req["cursor"] == "" {
			return pluginResp(map[string]any{
				"entries": []map[string]any{
					{"user": "alice", "shell": "zsh", "source_path": "/home/alice/.zsh_history",
						"entry_index": 0, "line_no": 1, "timestamp_unix": 1700000000, "command": "ls -la"},
					{"user": "alice", "shell": "zsh", "source_path": "/home/alice/.zsh_history",
						"entry_index": 1, "line_no": 2, "command": "export TOKEN=raw"},
				},
				"next_cursor": "0:2", "done": false,
			})
		}
		return pluginResp(map[string]any{
			"entries": []map[string]any{
				{"user": "alice", "shell": "zsh", "source_path": "/home/alice/.zsh_history",
					"entry_index": 2, "line_no": 3, "command": "pwd"},
			},
			"done": true,
		})
	})

	n, err := collectHostCommandHistory(context.Background(), svc, db, host)
	if err != nil || n != 3 {
		t.Fatalf("collect#1: n=%d err=%v", n, err)
	}
	// Second collection re-reads the same three entries; the unique key
	// keeps the row count at three.
	if _, err := collectHostCommandHistory(context.Background(), svc, db, host); err != nil {
		t.Fatalf("collect#2: %v", err)
	}
	page, err := db.CommandHistory().List(context.Background(), host.ID, storage.CommandHistoryFilter{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 3 {
		t.Fatalf("total = %d; want 3 after dedupe", page.Total)
	}
	commands := map[string]int64{}
	for _, e := range page.Entries {
		commands[e.Command] = e.OccurredAtUnix
	}
	if commands["pwd"] != 0 || commands["export TOKEN=raw"] != 0 || commands["ls -la"] != 1700000000 {
		t.Fatalf("entries did not round-trip: %+v", commands)
	}
	// Timestamped entries sort before timestamp-only-unknown ones.
	if page.Entries[0].Command != "ls -la" {
		t.Fatalf("first entry = %q; want timestamped ls -la", page.Entries[0].Command)
	}
}

func pluginResp(body map[string]any) *v2pb.PluginCallResponse {
	payload, _ := json.Marshal(body)
	return &v2pb.PluginCallResponse{Payload: payload}
}
