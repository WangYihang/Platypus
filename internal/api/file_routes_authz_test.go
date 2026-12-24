package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// These routes only authenticate; their operations decide. The decisions and
// the refusals must stay those of the role checks that the routes had before.

// fileAuthzEnv is an RPC agent env plus members of its project with
// each role, a non-member, and a second project with its own agent.
type fileAuthzEnv struct {
	*rpcTestEnv
	tokens     map[string]string
	users      map[string]*user.User
	otherAgent string
	otherPID   string
}

func setupFileAuthzEnv(t *testing.T) *fileAuthzEnv {
	t.Helper()
	return setupFileAuthzEnvWith(t, func(req *v2pb.RpcRequest) *v2pb.RpcResponse {
		switch {
		case req.GetStat() != nil:
			return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Stat{Stat: &v2pb.StatResponse{Entry: &v2pb.FileEntry{Name: "x"}}}}
		case req.GetDelete() != nil:
			return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Delete{Delete: &v2pb.DeleteResponse{}}}
		case req.GetListDir() != nil:
			return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ListDir{ListDir: &v2pb.ListDirResponse{}}}
		}
		return &v2pb.RpcResponse{Error: "unexpected"}
	})
}

func setupFileAuthzEnvWith(t *testing.T, answer func(*v2pb.RpcRequest) *v2pb.RpcResponse) *fileAuthzEnv {
	t.Helper()
	env := setupRPCAgent(t, "authz-agent", answer)
	db := env.fixture.DB
	ctx := context.Background()
	e := &fileAuthzEnv{rpcTestEnv: env, tokens: map[string]string{"global-admin": env.fixture.Token}, users: map[string]*user.User{}}
	for _, r := range []user.Role{user.RoleViewer, user.RoleOperator, user.RoleAdmin} {
		u := seedUserForAPITest(t, db, "member-"+string(r), user.RoleViewer)
		if err := db.Projects().AddMember(ctx, env.fixture.ProjectID, u.ID, r); err != nil {
			t.Fatal(err)
		}
		e.users[string(r)] = u
		e.tokens[string(r)] = mintSessionForTest(t, db, u)
	}
	outsider := seedUserForAPITest(t, db, "outsider", user.RoleViewer)
	e.users["non-member"] = outsider
	e.tokens["non-member"] = mintSessionForTest(t, db, outsider)

	admin, err := db.Users().GetByUsername(ctx, "agent-route-admin")
	if err != nil {
		t.Fatal(err)
	}
	other := seedProjectForAPITest(t, db, "other-project", admin)
	e.otherPID, e.otherAgent = other.ID, "other-agent"
	if _, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: other.ID, MachineID: "m-other", Fingerprint: "fp-other", Hostname: "other",
		OS: "linux", SeenAt: time.Now().UTC(), AgentID: e.otherAgent,
	}); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *fileAuthzEnv) call(t *testing.T, role, method, url string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+url, nil)
	req.Header.Set("Authorization", "Bearer "+e.tokens[role])
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func (e *fileAuthzEnv) agentURL(pid, agent, suffix string) string {
	return "/api/v1/projects/" + pid + "/agents/" + agent + suffix
}

func TestFileRoutes_DenialsMatchMiddleware(t *testing.T) {
	e := setupFileAuthzEnv(t)
	pid := e.fixture.ProjectID
	own := func(suffix string) string { return e.agentURL(pid, e.fixture.AgentID, suffix) }
	cases := []struct {
		name, role, method, url string
		status                  int
		body                    string
	}{
		{"viewer stats", "viewer", http.MethodGet, own("/fs/stat?path=/x"), 403, `{"error":"insufficient project role"}`},
		{"viewer lists", "viewer", http.MethodGet, own("/fs/list?path=/"), 403, `{"error":"insufficient project role"}`},
		{"operator stats", "operator", http.MethodGet, own("/fs/stat?path=/x"), 200, ""},
		{"operator lists", "operator", http.MethodGet, own("/fs/list?path=/"), 200, ""},
		{"viewer deletes", "viewer", http.MethodDelete, own("/fs/remove?path=/x"), 403, `{"error":"insufficient project role"}`},
		{"viewer chmods", "viewer", http.MethodPatch, own("/fs/mode?path=/x&mode=420"), 403, `{"error":"insufficient project role"}`},
		{"operator deletes", "operator", http.MethodDelete, own("/fs/remove?path=/x"), 200, ""},
		{"non-member lists", "non-member", http.MethodGet, own("/fs/list?path=/"), 403, `{"error":"insufficient project role"}`},
		{"operator, agent of another project", "operator", http.MethodDelete, e.agentURL(pid, e.otherAgent, "/fs/remove?path=/x"), 403, `{"error":"agent not in project"}`},
		{"operator, unknown agent", "operator", http.MethodGet, e.agentURL(pid, "ghost", "/fs/stat?path=/x"), 403, `{"error":"agent not in project"}`},
		{"global admin, unknown agent", "global-admin", http.MethodGet, e.agentURL(pid, "ghost", "/fs/stat?path=/x"), 404, `{"error":"agent not found"}`},
		{"global admin, unknown project", "global-admin", http.MethodGet, e.agentURL("nope", e.fixture.AgentID, "/fs/stat?path=/x"), 404, `{"error":"project not found"}`},
		{"operator, bad mode after authz", "operator", http.MethodPatch, own("/fs/mode?path=/x&mode=rw"), 400, "mode must be numeric"},
		{"operator, setuid", "operator", http.MethodPatch, own("/fs/mode?path=/x&mode=2541"), 400, "mode 4755 (octal) has bits beyond 777; setuid, setgid and sticky cannot be set"},
	}
	for _, tc := range cases {
		status, body := e.call(t, tc.role, tc.method, tc.url)
		if status != tc.status || (tc.body != "" && !isAnswer(status, body, tc.body)) {
			t.Errorf("%s: %d %s, want %d %s", tc.name, status, body, tc.status, tc.body)
		}
	}
	// No bearer: RequireAuth still answers.
	resp, err := http.Get(e.srv.URL + own("/fs/stat?path=/x"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no bearer: %d", resp.StatusCode)
	}
}

// TestFileRoutes_ParityWithOperations checks the REST routes and the
// operations take the same authorization decision for every role:
// a REST refusal is the operation's refusal, with the same status.
func TestFileRoutes_ParityWithOperations(t *testing.T) {
	e := setupFileAuthzEnv(t)
	ops := operations.New(operations.Deps{DB: e.fixture.DB, Links: core.NewAgentLinkService()})
	pid := e.fixture.ProjectID
	ctx := context.Background()
	for role, tok := range e.tokens {
		p, reason, err := NewTokenVerifier(e.fixture.DB, optoken.NewCache(8, time.Minute)).Verify(ctx, tok, "192.0.2.1")
		if err != nil || reason != "success" {
			t.Fatalf("%s: verify %s %v", role, reason, err)
		}
		caller := &operations.Caller{Principal: authzPrincipal(p), Origin: operations.OriginREST}
		for _, agent := range []string{e.fixture.AgentID, e.otherAgent} {
			target := operations.HostTarget{Project: pid, AgentID: agent}
			_, statErr := ops.FsStat.Do(ctx, caller, &operations.FsStatRequest{HostTarget: target, Path: "/x"})
			_, rmErr := ops.FsRemove.Do(ctx, caller, &operations.FsRemoveRequest{HostTarget: target, Path: "/x"})
			for _, c := range []struct {
				method, suffix string
				opErr          error
			}{
				{http.MethodGet, "/fs/stat?path=/x", statErr},
				{http.MethodDelete, "/fs/remove?path=/x", rmErr},
			} {
				status, _ := e.call(t, role, c.method, e.agentURL(pid, agent, c.suffix))
				refused := operations.Refused(c.opErr)
				if refused != (status >= 400) || (refused && operations.HTTPStatus(c.opErr) != status) {
					t.Errorf("%s %s %s: REST %d, operation %v", role, agent, c.suffix, status, c.opErr)
				}
			}
		}
	}
}

func TestTransferRoutes_DenialsMatchMiddleware(t *testing.T) {
	f := newTransferRouteFixture(t, "h-authz")
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterV1TransferRoutes(r, TransferRoutesDeps{DB: f.DB, RBAC: f.RBAC, Cancels: f.Cancels})
	srv := httptest.NewServer(r)
	defer srv.Close()

	ctx := context.Background()
	host, err := f.DB.Hosts().GetByAgentID(ctx, "h-authz")
	if err != nil {
		t.Fatal(err)
	}
	seedTransfer(t, f.DB, "ft-1", f.ProjectID, host.ID, f.UserID, storage.TransferStatusRunning)
	tokens := map[string]string{"global-admin": f.Token}
	for _, role := range []user.Role{user.RoleViewer, user.RoleOperator} {
		u := seedUserForAPITest(t, f.DB, "tx-"+string(role), role)
		if err := f.DB.Projects().AddMember(ctx, f.ProjectID, u.ID, role); err != nil {
			t.Fatal(err)
		}
		tokens[string(role)] = mintSessionForTest(t, f.DB, u)
	}
	do := func(role, method, path string) (int, string) {
		req, _ := http.NewRequest(method, srv.URL+path, nil)
		req.Header.Set("Authorization", "Bearer "+tokens[role])
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, strings.TrimSpace(string(b))
	}
	proj := "/api/v1/projects/" + f.ProjectID
	cases := []struct {
		role, method, path string
		status             int
		body               string
	}{
		{"viewer", http.MethodGet, proj + "/transfers", 403, `{"error":"insufficient project role"}`},
		{"operator", http.MethodGet, proj + "/transfers", 200, ""},
		{"viewer", http.MethodPost, proj + "/transfers/ft-1/cancel", 403, `{"error":"insufficient project role"}`},
		{"operator", http.MethodGet, "/api/v1/transfers", 403, `{"error":"insufficient role"}`},
		{"global-admin", http.MethodGet, "/api/v1/transfers", 200, ""},
		{"operator", http.MethodPost, proj + "/transfers/ft-none/cancel", 404, `{"error":"transfer not found"}`},
		{"operator", http.MethodPost, proj + "/transfers/ft-1/cancel", 404, `{"error":"no in-flight transfer to cancel"}`},
	}
	for _, tc := range cases {
		status, body := do(tc.role, tc.method, tc.path)
		if status != tc.status || (tc.body != "" && !isAnswer(status, body, tc.body)) {
			t.Errorf("%s %s %s: %d %s, want %d %s", tc.role, tc.method, tc.path, status, body, tc.status, tc.body)
		}
	}
	// The cancel registry has the transfer: the operator may cancel it.
	f.Cancels.Register("ft-1", func() {})
	if status, body := do("operator", http.MethodPost, proj+"/transfers/ft-1/cancel"); status != http.StatusAccepted {
		t.Fatalf("operator cancels: %d %s", status, body)
	}
}

// Where a REST caller's token scopes bind: tokens issued since
// scopes bind on REST are limited there; older tokens keep their
// owner's access over REST (scopes on MCP only), and a token with no
// scopes recorded keeps it everywhere.
func TestRESTPrincipalScopeModes(t *testing.T) {
	cases := []struct {
		name        string
		p           Principal
		restLimited bool
		mcpLimited  bool
	}{
		{"session", Principal{UserID: "u", Kind: PrincipalUser, Scopes: []string{"hosts:read"}}, false, false},
		{"new token", Principal{UserID: "u", Kind: PrincipalPATKind, Projects: storage.TokenProjects{All: true}, Scopes: []string{"hosts:read"}, ScopesEnforced: true}, true, true},
		{"pre-#441 token", Principal{UserID: "u", Kind: PrincipalPATKind, Projects: storage.TokenProjects{All: true}, Scopes: []string{"hosts:read"}}, false, true},
		{"token without scopes", Principal{UserID: "u", Kind: PrincipalPATKind, Projects: storage.TokenProjects{All: true}, ScopesEnforced: true}, false, false},
	}
	for _, tc := range cases {
		for _, viaREST := range []bool{true, false} {
			p := authzPrincipal(&tc.p)
			p.BindScopes(viaREST)
			limited := authz.CheckScope(&p, authz.FilesWrite) != nil
			want := tc.mcpLimited
			if viaREST {
				want = tc.restLimited
			}
			if limited != want {
				t.Errorf("%s (rest=%v): limited=%v, want %v", tc.name, viaREST, limited, want)
			}
		}
	}
}

func TestFileStreamRoutes_DenialsMatchMiddleware(t *testing.T) {
	a := setupArchiveAgentWithRead(t, "stream-authz-agent", []byte("data"))
	gin.SetMode(gin.TestMode)
	r := gin.New()
	a.registerArchiveRoutesWithSigner(r, signerForTests(t))
	srv := httptest.NewServer(r)
	defer srv.Close()

	ctx := context.Background()
	tokens := map[string]string{}
	for _, role := range []user.Role{user.RoleViewer, user.RoleOperator} {
		u := seedUserForAPITest(t, a.fixture.DB, "stream-"+string(role), user.RoleViewer)
		if err := a.fixture.DB.Projects().AddMember(ctx, a.fixture.ProjectID, u.ID, role); err != nil {
			t.Fatal(err)
		}
		tokens[string(role)] = mintSessionForTest(t, a.fixture.DB, u)
	}
	tokens["non-member"] = mintSessionForTest(t, a.fixture.DB, seedUserForAPITest(t, a.fixture.DB, "stream-outsider", user.RoleViewer))
	do := func(role, method, suffix, body string) (int, string) {
		req, _ := http.NewRequest(method, srv.URL+a.fixture.URL(suffix), strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tokens[role])
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	const denied = `{"error":"insufficient project role"}`
	cases := []struct {
		role, method, suffix, body string
		status                     int
		want                       string
	}{
		{"viewer", http.MethodGet, "/fs/read?path=/x", "", 403, denied},
		{"viewer", http.MethodPost, "/fs/scan", `{"paths":["/"]}`, 403, denied},
		{"viewer", http.MethodPost, "/fs/archive", `{"paths":["/"]}`, 403, denied},
		{"viewer", http.MethodPost, "/fs/preview-token", `{"path":"/x"}`, 403, denied},
		{"operator", http.MethodGet, "/fs/read?path=/x", "", 200, "data"},
		{"operator", http.MethodPost, "/fs/preview-token", `{"path":"/x"}`, 200, ""},
		{"viewer", http.MethodPut, "/fs/upload?path=/x", "data", 403, denied},
		{"non-member", http.MethodGet, "/fs/read?path=/x", "", 403, denied},
		{"non-member", http.MethodPost, "/fs/scan", `{"paths":["/"]}`, 403, denied},
		{"non-member", http.MethodPost, "/fs/archive", `{"paths":["/"]}`, 403, denied},
		{"non-member", http.MethodPost, "/fs/preview-token", `{"path":"/x"}`, 403, denied},
		{"operator", http.MethodGet, "/fs/read", "", 400, "path query param required"},
	}
	for _, tc := range cases {
		status, body := do(tc.role, tc.method, tc.suffix, tc.body)
		if status != tc.status || (tc.want != "" && !isAnswer(status, body, tc.want)) {
			t.Errorf("%s %s %s: %d %s, want %d %s", tc.role, tc.method, tc.suffix, status, body, tc.status, tc.want)
		}
	}
}
