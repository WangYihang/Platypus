package inventory

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// newInventoryTestDB opens a database with one project and one host.
func newInventoryTestDB(t testing.TB) (*storage.DB, *storage.Host) {
	t.Helper()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	u := &user.User{ID: "u-admin", Username: "admin", PasswordHash: "x", Role: user.RoleAdmin, CreatedAt: time.Now().UTC()}
	if err := db.Users().Create(ctx, u); err != nil {
		t.Fatal(err)
	}
	if err := db.Projects().Create(ctx, &storage.Project{ID: "p1", Name: "prod", Slug: "prod", CreatedAt: time.Now().UTC(), CreatedBy: u.ID}); err != nil {
		t.Fatal(err)
	}
	host, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: "p1", MachineID: "m-alpha", Fingerprint: "fp-alpha", Hostname: "alpha", OS: "linux", SeenAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return db, host
}

// fakePluginAgent starts a yamux client session registered under
// agentID and serves every STREAM_TYPE_RPC stream with handle(pc).
func fakePluginAgent(
	t testing.TB, agentID string, handle func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse,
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

func TestCollectHostEnvironment_PaginatesAndPersistsUnredacted(t *testing.T) {
	db, host := newInventoryTestDB(t)
	host.AgentID = "agent-env"
	const agentID = "agent-env"

	svc := fakePluginAgent(t, agentID, func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		if pc.GetPluginId() != EnvPluginID {
			return &v2pb.PluginCallResponse{Error: "unexpected plugin"}
		}
		var req map[string]any
		_ = json.Unmarshal(pc.GetPayload(), &req)
		switch pc.GetMethod() {
		case envCollectMethod:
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
		case envFilesMethod:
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

	snap, err := CollectEnvironment(context.Background(), svc, db, host)
	if err != nil {
		t.Fatalf("CollectEnvironment: %v", err)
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
	if stored.ContentHash != ContentHash(snap) {
		t.Fatalf("content hash = %q; want %q", stored.ContentHash, ContentHash(snap))
	}
	// A refresh records its outcome.
	if _, err := RefreshEnvironment(context.Background(), svc, db, host, storage.InventoryTriggerManual); err != nil {
		t.Fatalf("RefreshEnvironment: %v", err)
	}
	st, _ := db.InventoryStatuses().ListByHost(context.Background(), host.ID)
	env := st[storage.InventoryKindEnv]
	if env == nil || env.LastSuccessUnix == 0 || env.ConsecutiveFailures != 0 || env.LastTrigger != "manual" {
		t.Fatalf("status = %+v", env)
	}
}

func TestCollectHostCommandHistory_PaginatesAndDedupes(t *testing.T) {
	db, host := newInventoryTestDB(t)
	host.AgentID = "agent-hist"
	const agentID = "agent-hist"

	svc := fakePluginAgent(t, agentID, func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		if pc.GetPluginId() != HistoryPluginID {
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

	n, err := CollectCommandHistory(context.Background(), svc, db, host)
	if err != nil || n != 3 {
		t.Fatalf("collect#1: n=%d err=%v", n, err)
	}
	// Second collection re-reads the same three entries; the unique key
	// keeps the row count at three.
	if _, err := CollectCommandHistory(context.Background(), svc, db, host); err != nil {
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

func TestCollectorPluginPerOS(t *testing.T) {
	for os, want := range map[string][2]string{
		"linux":   {EnvPluginID, HistoryPluginID},
		"":        {EnvPluginID, HistoryPluginID},
		"freebsd": {EnvPluginID, HistoryPluginID},
		"darwin":  {EnvPluginDarwinID, HistoryPluginDarwinID},
		"windows": {EnvPluginWindowsID, HistoryPluginWindowsID},
	} {
		if got := [2]string{EnvPluginFor(os), HistoryPluginFor(os)}; got != want {
			t.Errorf("%q: %v, want %v", os, got, want)
		}
	}
}
