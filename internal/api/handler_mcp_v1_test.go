package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/mcpserver"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// mcpEnv is a server with the agent RPC routes and /api/v1/mcp, and
// one in-process agent that answers RPCs with rpc and serves file
// reads from files.
type mcpEnv struct {
	srv     *httptest.Server
	fixture *agentRouteFixture
}

func setupMCP(t *testing.T, opts mcpserver.Options, rpc func(*v2pb.RpcRequest) *v2pb.RpcResponse, files map[string][]byte) *mcpEnv {
	t.Helper()
	fixture := newAgentRouteFixture(t, "mcp-agent")
	svc := core.NewAgentLinkService()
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
	agentSess, err := link.NewClientSession(clientConn)
	if err != nil {
		t.Fatal(err)
	}
	peer := <-serverCh
	svc.Register(fixture.AgentID, agentSess)
	go func() {
		for {
			hdr, stream, err := peer.Accept()
			if err != nil {
				return
			}
			go func(s io.ReadWriteCloser) {
				defer s.Close()
				switch hdr.Type {
				case v2pb.StreamType_STREAM_TYPE_RPC:
					var req v2pb.RpcRequest
					if link.ReadFrame(s, &req) == nil {
						_ = link.WriteFrame(s, rpc(&req))
					}
				case v2pb.StreamType_STREAM_TYPE_FILE_READ:
					serveTestFile(s, hdr.Metadata, files)
				}
			}(stream)
		}
	}()
	t.Cleanup(func() {
		agentSess.Close()
		peer.Close()
	})
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterV2AgentRPCRoutes(r, svc, fixture.RBAC)
	RegisterMCPRoutes(r, svc, fixture.RBAC, opts)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return &mcpEnv{srv: srv, fixture: fixture}
}

func serveTestFile(s io.ReadWriter, meta []byte, files map[string][]byte) {
	var req v2pb.FileReadRequest
	_ = proto.Unmarshal(meta, &req)
	data, ok := files[req.Path]
	if !ok {
		_ = link.WriteFrame(s, &v2pb.FileReadResponse{Error: "no such file"})
		return
	}
	_ = link.WriteFrame(s, &v2pb.FileReadResponse{Size: int64(len(data))})
	data = data[min(int(req.Offset), len(data)):]
	if req.Length > 0 && int(req.Length) < len(data) {
		data = data[:req.Length]
	}
	for len(data) > 0 {
		n := min(len(data), 16*1024)
		_ = link.WriteFrame(s, &v2pb.FileChunk{Data: data[:n]})
		data = data[n:]
	}
	_ = link.WriteFrame(s, &v2pb.FileChunk{Eof: true})
}

type bearerTransport struct{ token string }

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

func (e *mcpEnv) connect(t *testing.T, token string) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0"}, nil)
	cs, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:             e.srv.URL + MCPPath,
		HTTPClient:           &http.Client{Transport: bearerTransport{token}},
		DisableStandaloneSSE: true,
		MaxRetries:           -1,
	}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

// call runs a tool and decodes its structured result into out.
func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any, out any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if out != nil && !res.IsError {
		raw, _ := json.Marshal(res.StructuredContent)
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("%s: decode %s: %v", name, raw, err)
		}
	}
	return res
}

func toolText(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
			b.WriteString("\n")
		}
	}
	return b.String()
}

// mintPATForTest issues a personal access token for u with scopes.
func mintPATForTest(t *testing.T, db *storage.DB, u *user.User, scopes []string) string {
	t.Helper()
	return mintPATRow(t, db, u, scopes, false)
}

// mintEnforcedPAT is a token as issued today: its scopes bind on REST too.
func mintEnforcedPAT(t *testing.T, db *storage.DB, u *user.User, scopes []string) string {
	t.Helper()
	return mintPATRow(t, db, u, scopes, true)
}

func mintPATRow(t *testing.T, db *storage.DB, u *user.User, scopes []string, enforced bool) string {
	t.Helper()
	id, _, hash, plaintext, err := optoken.Generate(optoken.PATPrefix)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := db.AuthTokens().CreatePAT(context.Background(), &storage.PAT{
		TokenID: id, SecretHash: hash, UserID: u.ID, Name: "mcp-test", Scopes: scopes, ScopesEnforced: enforced, Projects: storage.TokenProjects{All: true},
		CreatedAt: now, ExpiresAt: now.Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	return plaintext
}

func echoAgent(req *v2pb.RpcRequest) *v2pb.RpcResponse {
	switch {
	case req.GetListDir() != nil:
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ListDir{ListDir: &v2pb.ListDirResponse{
			Paged: true, Entries: []*v2pb.FileEntry{{Name: "etc", Mode: uint32(0o755) | 1<<31}, {Name: "hosts", Mode: 0o644, Size: 12}},
		}}}
	case req.GetProcessList() != nil:
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ProcessList{ProcessList: &v2pb.ProcessListResponse{
			TotalCount: 2, Processes: []*v2pb.ProcessInfo{{Pid: 1, Name: "init"}, {Pid: 2, Name: "sshd"}},
		}}}
	case req.GetExec() != nil:
		e := req.GetExec()
		out := []byte("ran " + e.Command)
		if e.Command == "big" {
			out = bytes.Repeat([]byte("x"), 100*1024)
		}
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Exec{Exec: &v2pb.ExecResponse{Stdout: out, ExitCode: 3}}}
	}
	return &v2pb.RpcResponse{Error: "unexpected"}
}

func toolNames(t *testing.T, cs *mcp.ClientSession) map[string]*mcp.Tool {
	t.Helper()
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]*mcp.Tool{}
	for _, tl := range res.Tools {
		out[tl.Name] = tl
	}
	return out
}

func TestMCP_ReadTools(t *testing.T) {
	files := map[string][]byte{
		"/etc/hostname": []byte("mcp-host\n"),
		"/big.txt":      bytes.Repeat([]byte("abcdefgh"), 20*1024), // 160 KiB
		"/bin/blob":     {0x7f, 'E', 'L', 'F', 0, 1, 2, 0xff},
	}
	env := setupMCP(t, mcpserver.Options{}, echoAgent, files)
	rec := activity.New(env.fixture.DB)
	activity.SetRecorder(rec)
	t.Cleanup(func() { rec.Close(); activity.SetRecorder(nil) })
	cs := env.connect(t, env.fixture.Token)

	tools := toolNames(t, cs)
	for _, name := range []string{"list_projects", "list_hosts", "get_host", "list_processes", "fs_list", "fs_read"} {
		tl, ok := tools[name]
		if !ok {
			t.Fatalf("tool %s missing; have %v", name, tools)
		}
		if tl.Annotations == nil || !tl.Annotations.ReadOnlyHint {
			t.Errorf("%s not read-only", name)
		}
		if tl.OutputSchema == nil {
			t.Errorf("%s has no output schema", name)
		}
	}
	if _, ok := tools["exec"]; ok {
		t.Fatal("exec offered without --mcp-allow-exec")
	}

	var projects operations.ListProjectsResult
	call(t, cs, "list_projects", nil, &projects)
	if len(projects.Projects) != 1 || projects.Projects[0].ID != env.fixture.ProjectID {
		t.Fatalf("projects = %+v", projects)
	}
	var hosts operations.ListHostsResult
	call(t, cs, "list_hosts", map[string]any{"project": env.fixture.ProjectID}, &hosts)
	if len(hosts.Hosts) != 1 || hosts.Hosts[0].Hostname != "host-mcp-agent" {
		t.Fatalf("hosts = %+v", hosts)
	}
	// list_hosts filters by tag and shows each host's tags.
	if err := env.fixture.DB.HostAnnotations().SetTag(context.Background(), hosts.Hosts[0].ID, env.fixture.ProjectID, "role", "dc", "admin", 1); err != nil {
		t.Fatal(err)
	}
	hosts = operations.ListHostsResult{}
	call(t, cs, "list_hosts", map[string]any{"project": env.fixture.ProjectID, "tags": []string{"role=dc"}}, &hosts)
	if len(hosts.Hosts) != 1 || len(hosts.Hosts[0].Tags) != 1 || hosts.Hosts[0].Tags[0].Key != "role" || hosts.Hosts[0].Tags[0].Value != "dc" {
		t.Fatalf("hosts tagged role=dc = %+v", hosts)
	}
	hosts = operations.ListHostsResult{}
	call(t, cs, "list_hosts", map[string]any{"project": env.fixture.ProjectID, "tags": []string{"role=web"}}, &hosts)
	if len(hosts.Hosts) != 0 || hosts.Total != 0 {
		t.Fatalf("hosts tagged role=web = %+v", hosts)
	}
	var host operations.HostView
	res := call(t, cs, "get_host", map[string]any{"host": "host-mcp-agent"}, &host)
	if host.AgentID != env.fixture.AgentID || !strings.Contains(toolText(res), "host-mcp-agent") {
		t.Fatalf("get_host = %+v %s", host, toolText(res))
	}
	var procs operations.ListProcessesResult
	call(t, cs, "list_processes", map[string]any{"host": "host-mcp-agent"}, &procs)
	if len(procs.Processes) != 2 || procs.Processes[1].Name != "sshd" {
		t.Fatalf("processes = %+v", procs)
	}
	var dir operations.FsListResult
	call(t, cs, "fs_list", map[string]any{"host": host.ID, "path": "/"}, &dir)
	if len(dir.Entries) != 2 || dir.Entries[0].Type != "dir" || dir.Entries[1].Type != "file" || !dir.Complete {
		t.Fatalf("fs_list = %+v", dir)
	}

	var f operations.FsReadResult
	call(t, cs, "fs_read", map[string]any{"host": host.ID, "path": "/etc/hostname"}, &f)
	if f.Content != "mcp-host\n" || f.Binary || f.Truncated {
		t.Fatalf("fs_read small = %+v", f)
	}
	call(t, cs, "fs_read", map[string]any{"host": host.ID, "path": "/big.txt", "length": 1 << 20}, &f)
	if f.BytesRead != operations.MaxReadBytes || len(f.Content) != operations.MaxReadBytes || !f.Truncated || f.NextOffset != operations.MaxReadBytes || f.Size != 160*1024 {
		t.Fatalf("fs_read big: bytes=%d truncated=%v next=%d size=%d", f.BytesRead, f.Truncated, f.NextOffset, f.Size)
	}
	call(t, cs, "fs_read", map[string]any{"host": host.ID, "path": "/big.txt", "offset": 160*1024 - 8, "length": 100}, &f)
	if f.Content != "abcdefgh" || f.Truncated {
		t.Fatalf("fs_read tail = %+v", f)
	}
	f = operations.FsReadResult{}
	call(t, cs, "fs_read", map[string]any{"host": host.ID, "path": "/bin/blob"}, &f)
	if !f.Binary || f.Content != "" || f.ContentBase64 == "" {
		t.Fatalf("fs_read binary = %+v", f)
	}
	res = call(t, cs, "fs_read", map[string]any{"host": host.ID, "path": "/nope"}, nil)
	if !res.IsError || !strings.Contains(toolText(res), "no such file") {
		t.Fatalf("missing file: %+v", toolText(res))
	}

	rows := waitForActivityAction(t, env.fixture.DB, "file.read")
	if !strings.Contains(rows.Meta, `"origin":"mcp"`) || !strings.Contains(rows.Meta, `"client":"`) {
		t.Fatalf("file.read meta = %s", rows.Meta)
	}
	t.Logf("audit meta: %s", rows.Meta)
}

func waitForActivityAction(t *testing.T, db *storage.DB, action string) *storage.Activity {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		rows, _, err := db.Activities().List(context.Background(), storage.AllHosts(), storage.ActivityFilter{})
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range rows {
			if a.Action == action {
				return a
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("no %s activity row", action)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestMCP_ExecAndParity(t *testing.T) {
	env := setupMCP(t, mcpserver.Options{AllowExec: true}, echoAgent, nil)
	cs := env.connect(t, env.fixture.Token)
	tl := toolNames(t, cs)["exec"]
	if tl == nil || tl.Annotations.ReadOnlyHint || tl.Annotations.DestructiveHint == nil || !*tl.Annotations.DestructiveHint {
		t.Fatalf("exec tool = %+v", tl)
	}

	var out operations.ExecResult
	call(t, cs, "exec", map[string]any{"host": "host-mcp-agent", "command": "uname", "args": []string{"-a"}}, &out)
	resp := (&rpcTestEnv{srv: env.srv, fixture: env.fixture}).do(t, http.MethodPost, "/exec", strings.NewReader(`{"command":"uname","args":["-a"]}`))
	var rest struct {
		Stdout   string `json:"stdout"`
		ExitCode int32  `json:"exit_code"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&rest)
	if resp.StatusCode != 200 || out.Stdout != rest.Stdout || out.ExitCode != rest.ExitCode || out.Stdout != "ran uname" {
		t.Fatalf("exec parity: mcp %+v rest %d %+v", out, resp.StatusCode, rest)
	}

	call(t, cs, "exec", map[string]any{"host": "host-mcp-agent", "command": "big"}, &out)
	if !out.StdoutTruncated || len(out.Stdout) != operations.MaxExecOutputBytes || out.StdoutBytes != 100*1024 {
		t.Fatalf("exec truncation: truncated=%v len=%d bytes=%d", out.StdoutTruncated, len(out.Stdout), out.StdoutBytes)
	}
	// REST keeps the full output.
	resp = (&rpcTestEnv{srv: env.srv, fixture: env.fixture}).do(t, http.MethodPost, "/exec", strings.NewReader(`{"command":"big"}`))
	_ = json.NewDecoder(resp.Body).Decode(&rest)
	if len(rest.Stdout) != 100*1024 {
		t.Fatalf("REST exec output cut to %d", len(rest.Stdout))
	}

	var dir operations.FsListResult
	call(t, cs, "fs_list", map[string]any{"host": "host-mcp-agent", "path": "/"}, &dir)
	resp = (&rpcTestEnv{srv: env.srv, fixture: env.fixture}).do(t, http.MethodGet, "/fs/list?path=/", nil)
	var restDir listDirResponseJSON
	_ = json.NewDecoder(resp.Body).Decode(&restDir)
	if len(dir.Entries) != len(restDir.Entries) || dir.Complete != restDir.Complete {
		t.Fatalf("fs_list parity: mcp %+v rest %+v", dir, restDir)
	}
	for i := range dir.Entries {
		if dir.Entries[i].Name != restDir.Entries[i].Name || dir.Entries[i].Size != restDir.Entries[i].Size {
			t.Fatalf("entry %d: mcp %+v rest %+v", i, dir.Entries[i], restDir.Entries[i])
		}
	}
}

func TestMCP_RBACDenied(t *testing.T) {
	env := setupMCP(t, mcpserver.Options{AllowExec: true}, echoAgent, nil)
	ctx := context.Background()
	viewer := seedUserForAPITest(t, env.fixture.DB, "mcp-viewer", user.RoleViewer)
	if err := env.fixture.DB.Projects().AddMember(ctx, env.fixture.ProjectID, viewer.ID, user.RoleViewer); err != nil {
		t.Fatal(err)
	}
	outsider := seedUserForAPITest(t, env.fixture.DB, "mcp-outsider", user.RoleViewer)

	// A viewer's PAT reads but cannot exec.
	cs := env.connect(t, mintPATForTest(t, env.fixture.DB, viewer, []string{"hosts:read", "files:read", "projects:read"}))
	var host operations.HostView
	call(t, cs, "get_host", map[string]any{"host": "host-mcp-agent"}, &host)
	res := call(t, cs, "exec", map[string]any{"host": "host-mcp-agent", "command": "id"}, nil)
	if !res.IsError || !strings.Contains(toolText(res), "forbidden") {
		t.Fatalf("viewer exec: %s", toolText(res))
	}
	// Nor read files, though the token names them.
	res = call(t, cs, "fs_list", map[string]any{"project": env.fixture.ProjectID, "host": "host-mcp-agent", "path": "/"}, nil)
	if !res.IsError || !strings.Contains(toolText(res), "forbidden") {
		t.Fatalf("viewer fs_list: %s", toolText(res))
	}
	// An outsider does not see the host at all.
	cs = env.connect(t, mintSessionForTest(t, env.fixture.DB, outsider))
	res = call(t, cs, "get_host", map[string]any{"host": "host-mcp-agent"}, nil)
	if !res.IsError || !strings.Contains(toolText(res), "not_found") {
		t.Fatalf("outsider get_host: %s", toolText(res))
	}
	res = call(t, cs, "fs_list", map[string]any{"project": env.fixture.ProjectID, "host": "host-mcp-agent", "path": "/"}, nil)
	if !res.IsError || !strings.Contains(toolText(res), "forbidden") {
		t.Fatalf("outsider fs_list: %s", toolText(res))
	}
	// An admin's PAT limited to hosts:read cannot list files.
	admin, _ := env.fixture.DB.Users().GetByUsername(ctx, "agent-route-admin")
	cs = env.connect(t, mintPATForTest(t, env.fixture.DB, admin, []string{"hosts:read"}))
	res = call(t, cs, "fs_list", map[string]any{"host": "host-mcp-agent", "path": "/"}, nil)
	if !res.IsError || !strings.Contains(toolText(res), "scope") {
		t.Fatalf("scoped PAT fs_list: %s", toolText(res))
	}
}

func TestMCP_Unauthenticated(t *testing.T) {
	env := setupMCP(t, mcpserver.Options{}, echoAgent, nil)
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"x","version":"1"}}}`
	for _, token := range []string{"", "pst_bogus.bogus"} {
		req, _ := http.NewRequest(http.MethodPost, env.srv.URL+MCPPath, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("token %q: status %d, want 401", token, resp.StatusCode)
		}
	}
}
