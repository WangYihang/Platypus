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

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// The host, agent RPC (/sys, /exec), bulk, topology and upgrade routes
// carry authentication only; their operations decide (#441). These
// tests pin that the decisions and the denial bodies are the ones the
// removed middleware (RequireProjectRole, RequireAgentInProject,
// checkAgentsInProject) gave. TestHostRoutes_DenialsMatchMiddleware
// passes against the code from before the migration too.

// hostAuthzEnv mounts every migrated route group on one engine over a
// project with one host, members with each builtin role, a
// non-member, and a second project with its own host. No agent is
// connected: the allowed calls stop at "agent not connected".
type hostAuthzEnv struct {
	fixture    *agentRouteFixture
	srv        *httptest.Server
	tokens     map[string]string
	hostID     string
	otherPID   string
	otherAgent string
	otherHost  string
}

func setupHostAuthzEnv(t *testing.T) *hostAuthzEnv {
	t.Helper()
	f := newAgentRouteFixture(t, "hz-agent")
	db := f.DB
	ctx := context.Background()
	e := &hostAuthzEnv{fixture: f, tokens: map[string]string{"global-admin": f.Token}, hostID: f.HostID(t)}
	for _, r := range []user.Role{user.RoleViewer, user.RoleOperator, user.RoleAdmin} {
		u := seedUserForAPITest(t, db, "hz-"+string(r), user.RoleViewer)
		if err := db.Projects().AddMember(ctx, f.ProjectID, u.ID, r); err != nil {
			t.Fatal(err)
		}
		e.tokens[string(r)] = mintSessionForTest(t, db, u)
	}
	e.tokens["non-member"] = mintSessionForTest(t, db, seedUserForAPITest(t, db, "hz-outsider", user.RoleViewer))

	admin, err := db.Users().GetByUsername(ctx, "agent-route-admin")
	if err != nil {
		t.Fatal(err)
	}
	other := seedProjectForAPITest(t, db, "hz-other", admin)
	e.otherPID, e.otherAgent = other.ID, "hz-other-agent"
	h, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: other.ID, MachineID: "m-hz-other", Fingerprint: "fp-hz-other", Hostname: "other",
		OS: "linux", SeenAt: time.Now().UTC(), AgentID: e.otherAgent,
	})
	if err != nil {
		t.Fatal(err)
	}
	e.otherHost = h.ID

	svc := core.NewAgentLinkService()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterV1HostsRoutes(r, NewHostsHandler(db).WithAgentLinks(svc), f.RBAC)
	RegisterV2AgentRPCRoutes(r, svc, f.RBAC)
	RegisterV2BulkRPCRoutes(r, svc, f.RBAC, nil)
	RegisterV1TopologyRoutes(r, NewTopologyHandler(db), f.RBAC)
	RegisterV1AgentUpgradeRoutes(r, NewAgentUpgradeHandler(svc), f.RBAC)
	RegisterV1FleetUpgradeRoutes(r, fleetHandlerForAuthzTest(db, svc), f.RBAC)
	e.srv = httptest.NewServer(r)
	t.Cleanup(e.srv.Close)
	return e
}

func (e *hostAuthzEnv) call(t *testing.T, role, method, path, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if role != "" {
		req.Header.Set("Authorization", "Bearer "+e.tokens[role])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, strings.TrimSpace(string(b))
}

// routeCase is one request and its expected outcome: an exact status
// and body for denials, or "allowed" (anything but 401/403/429).
type routeCase struct {
	role, method, path, body string
	status                   int
	want                     string
	allowed                  bool
}

func (e *hostAuthzEnv) check(t *testing.T, cases []routeCase) {
	t.Helper()
	for _, tc := range cases {
		status, body := e.call(t, tc.role, tc.method, tc.path, tc.body)
		if tc.allowed {
			if status == 401 || status == 403 || status == 429 {
				t.Errorf("%s %s %s: %d %s, want allowed", tc.role, tc.method, tc.path, status, body)
			}
			continue
		}
		if status != tc.status || (tc.want != "" && !isAnswer(status, body, tc.want)) {
			t.Errorf("%s %s %s: %d %s, want %d %s", tc.role, tc.method, tc.path, status, body, tc.status, tc.want)
		}
	}
}

const (
	deniedProjectRole = `{"error":"insufficient project role"}`
	deniedAgent       = `{"error":"agent not in project"}`
)

func TestHostRoutes_DenialsMatchMiddleware(t *testing.T) {
	e := setupHostAuthzEnv(t)
	pid := e.fixture.ProjectID
	hosts := "/api/v1/projects/" + pid + "/hosts"
	host := hosts + "/" + e.hostID
	cases := []routeCase{
		{role: "viewer", method: "GET", path: hosts, allowed: true},
		{role: "non-member", method: "GET", path: hosts, status: 403, want: deniedProjectRole},
		{role: "global-admin", method: "GET", path: "/api/v1/projects/nope/hosts", status: 404, want: `{"error":"project not found"}`},
		{role: "", method: "GET", path: hosts, status: 401},
		{role: "viewer", method: "GET", path: hosts + "/pending", allowed: true},
		{role: "non-member", method: "GET", path: hosts + "/pending", status: 403, want: deniedProjectRole},
		{role: "viewer", method: "GET", path: hosts + "/pending/count", allowed: true},
		{role: "non-member", method: "GET", path: hosts + "/pending/count", status: 403, want: deniedProjectRole},
		{role: "viewer", method: "GET", path: hosts + "/summary", allowed: true},
		{role: "non-member", method: "GET", path: hosts + "/summary", status: 403, want: deniedProjectRole},
		{role: "viewer", method: "GET", path: hosts + "/filters", allowed: true},
		{role: "non-member", method: "GET", path: hosts + "/filters", status: 403, want: deniedProjectRole},
		{role: "viewer", method: "GET", path: hosts + "/archived", allowed: true},
		{role: "non-member", method: "GET", path: hosts + "/archived", status: 403, want: deniedProjectRole},
		{role: "viewer", method: "GET", path: host, allowed: true},
		{role: "viewer", method: "GET", path: hosts + "/" + e.otherHost, status: 404, want: `{"error":"host not found"}`},
		{role: "non-member", method: "GET", path: host, status: 403, want: deniedProjectRole},
		{role: "viewer", method: "GET", path: host + "/sysinfo", allowed: true},
		{role: "viewer", method: "GET", path: hosts + "/" + e.otherHost + "/sysinfo", status: 404, want: `{"error":"host not found"}`},
		{role: "non-member", method: "GET", path: host + "/sysinfo", status: 403, want: deniedProjectRole},
		{role: "viewer", method: "GET", path: host + "/control-proof", allowed: true},
		{role: "viewer", method: "GET", path: hosts + "/" + e.otherHost + "/control-proof", status: 404, want: `{"error":"host not found"}`},
		{role: "non-member", method: "GET", path: host + "/control-proof", status: 403, want: deniedProjectRole},
		{role: "viewer", method: "POST", path: host + "/control-proof/rotate", status: 403, want: deniedProjectRole},
		{role: "operator", method: "POST", path: host + "/control-proof/rotate", allowed: true},
		{role: "operator", method: "POST", path: hosts + "/" + e.otherHost + "/control-proof/rotate", status: 404, want: `{"error":"host not found"}`},
		{role: "operator", method: "POST", path: host + "/approve", status: 403, want: deniedProjectRole},
		{role: "operator", method: "POST", path: host + "/reject", status: 403, want: deniedProjectRole},
		{role: "operator", method: "DELETE", path: host, status: 403, want: deniedProjectRole},
		{role: "operator", method: "POST", path: host + "/restore", status: 403, want: deniedProjectRole},
		{role: "admin", method: "POST", path: host + "/approve", allowed: true},
		{role: "admin", method: "POST", path: host + "/reject", allowed: true},
		{role: "admin", method: "DELETE", path: host, allowed: true},
		{role: "admin", method: "POST", path: host + "/restore", allowed: true},
	}
	e.check(t, cases)
}

func TestAgentRPCRoutes_DenialsMatchMiddleware(t *testing.T) {
	e := setupHostAuthzEnv(t)
	pid := e.fixture.ProjectID
	own := e.fixture.URL("")
	other := "/api/v1/projects/" + pid + "/agents/" + e.otherAgent
	exec := `{"command":"id"}`
	cases := []routeCase{
		{role: "viewer", method: "GET", path: own + "/sys", allowed: true},
		{role: "non-member", method: "GET", path: own + "/sys", status: 403, want: deniedProjectRole},
		{role: "viewer", method: "GET", path: other + "/sys", status: 403, want: deniedAgent},
		{role: "viewer", method: "GET", path: "/api/v1/projects/" + pid + "/agents/ghost/sys", status: 403, want: deniedAgent},
		{role: "global-admin", method: "GET", path: "/api/v1/projects/" + pid + "/agents/ghost/sys", status: 404, want: `{"error":"agent not found"}`},
		{role: "viewer", method: "POST", path: own + "/exec", body: exec, status: 403, want: deniedProjectRole},
		{role: "operator", method: "POST", path: own + "/exec", body: exec, allowed: true},
		{role: "operator", method: "POST", path: other + "/exec", body: exec, status: 403, want: deniedAgent},
		{role: "", method: "POST", path: own + "/exec", body: exec, status: 401},
	}
	e.check(t, cases)
}

func TestBulkRoutes_DenialsMatchMiddleware(t *testing.T) {
	e := setupHostAuthzEnv(t)
	pid := e.fixture.ProjectID
	bulk := "/api/v1/projects/" + pid + "/agents/bulk"
	own := `"` + e.fixture.AgentID + `"`
	foreign := `"` + e.otherAgent + `"`
	notIn := func(agent string) string { return `{"error":"agent ` + agent + ` not in project ` + pid + `"}` }
	var cases []routeCase
	for _, r := range []struct{ path, extra string }{
		{"/exec", `,"command":"id"`},
		{"/sys_info", ``},
		{"/plugin_call", `,"plugin_id":"p","method":"m"`},
	} {
		body := func(ids string) string { return `{"agent_ids":[` + ids + `]` + r.extra + `}` }
		cases = append(cases,
			routeCase{role: "viewer", method: "POST", path: bulk + r.path, body: body(own), status: 403, want: deniedProjectRole},
			routeCase{role: "non-member", method: "POST", path: bulk + r.path, body: body(own), status: 403, want: deniedProjectRole},
			routeCase{role: "operator", method: "POST", path: bulk + r.path, body: body(own), allowed: true},
			routeCase{role: "operator", method: "POST", path: bulk + r.path, body: body(own + "," + foreign), status: 403, want: notIn(e.otherAgent)},
			routeCase{role: "operator", method: "POST", path: bulk + r.path, body: body(`"ghost",` + foreign), status: 403, want: notIn("ghost")},
			routeCase{role: "global-admin", method: "POST", path: bulk + r.path, body: body(foreign), status: 403, want: notIn(e.otherAgent)},
			routeCase{role: "operator", method: "POST", path: bulk + r.path, body: body(own + `,""`), status: 400, want: `{"error":"agent_ids contains empty entry"}`},
			routeCase{role: "operator", method: "POST", path: bulk + r.path, body: body(``), status: 400, want: "agent_ids must be non-empty"},
		)
	}
	e.check(t, cases)
}

func TestTopologyAndUpgradeRoutes_DenialsMatchMiddleware(t *testing.T) {
	e := setupHostAuthzEnv(t)
	pid := e.fixture.ProjectID
	proj := "/api/v1/projects/" + pid
	upgrades := proj + "/agent_upgrades"
	cases := []routeCase{
		{role: "viewer", method: "GET", path: proj + "/topology", allowed: true},
		{role: "non-member", method: "GET", path: proj + "/topology", status: 403, want: deniedProjectRole},
		{role: "viewer", method: "GET", path: proj + "/topology/traffic", allowed: true},
		{role: "non-member", method: "GET", path: proj + "/topology/traffic", status: 403, want: deniedProjectRole},
		{role: "viewer", method: "GET", path: proj + "/topology/links/server/agent:x/stats", allowed: true},
		{role: "non-member", method: "GET", path: proj + "/topology/links/server/agent:x/stats", status: 403, want: deniedProjectRole},
		{role: "viewer", method: "GET", path: proj + "/hosts/" + e.hostID + "/metrics", allowed: true},
		{role: "non-member", method: "GET", path: proj + "/hosts/" + e.hostID + "/metrics", status: 403, want: deniedProjectRole},
		{role: "operator", method: "POST", path: e.fixture.URL("/upgrade"), status: 403, want: deniedProjectRole},
		{role: "admin", method: "POST", path: e.fixture.URL("/upgrade"), status: 404, want: `{"error":"agent not connected"}`},
		{role: "viewer", method: "GET", path: upgrades + "/summary", allowed: true},
		{role: "non-member", method: "GET", path: upgrades + "/summary", status: 403, want: deniedProjectRole},
		{role: "operator", method: "POST", path: upgrades, body: `{"agent_ids":["` + e.fixture.AgentID + `"]}`, status: 403, want: deniedProjectRole},
		{role: "operator", method: "GET", path: upgrades + "/b-1", status: 403, want: deniedProjectRole},
		{role: "admin", method: "GET", path: upgrades + "/b-1", status: 404, want: `{"error":"batch not found"}`},
		{role: "admin", method: "POST", path: upgrades, body: `{"agent_ids":["` + e.otherAgent + `"]}`, status: 403, want: `{"error":"agent ` + e.otherAgent + ` not in project ` + pid + `"}`},
		{role: "admin", method: "POST", path: upgrades, body: `{"agent_ids":["` + e.fixture.AgentID + `"]}`, status: 202},
	}
	e.check(t, cases)
}
