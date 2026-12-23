package api

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	corepkg "github.com/WangYihang/Platypus/internal/core/plugin"
)

// The plugin, marketplace, config-audit and security routes carry
// authentication only; their operations decide (#441 batch 3). These
// tests pin that the decisions and denial bodies for the builtin roles
// are the ones the removed middleware (RequireProjectRole,
// RequireGlobalRole) gave: TestPluginSecurityRoutes_DenialsMatchMiddleware
// passes against the code from before the migration too.

// setupPluginSecurityAuthzEnv is setupHostAuthzEnv's project, members
// and second project, with the batch-3 routes mounted. No agent is
// connected: allowed agent calls stop at "agent not connected".
func setupPluginSecurityAuthzEnv(t *testing.T) *hostAuthzEnv {
	t.Helper()
	e := setupHostAuthzEnv(t)
	db := e.fixture.DB
	svc := core.NewAgentLinkService()
	r := gin.New()
	RegisterV1HostsRoutes(r, NewHostsHandler(db).WithAgentLinks(svc), e.fixture.RBAC)
	RegisterV1ConfigAuditRoutes(r, NewHostsHandler(db).WithAgentLinks(svc), e.fixture.RBAC)
	RegisterV1SecurityFindingsRoutes(r, NewSecurityFindingsHandler(db), e.fixture.RBAC)
	RegisterV1AgentPluginRoutes(r, NewAgentPluginsHandler(svc), e.fixture.RBAC)
	RegisterV1MarketplaceRoutes(r, NewMarketplaceHandler(corepkg.New(db.DB, "")), e.fixture.RBAC)
	e.srv = httptest.NewServer(r)
	t.Cleanup(e.srv.Close)
	return e
}

func TestPluginSecurityRoutes_DenialsMatchMiddleware(t *testing.T) {
	e := setupPluginSecurityAuthzEnv(t)
	pid := e.fixture.ProjectID
	host := "/api/v1/projects/" + pid + "/hosts/" + e.hostID
	agent := e.fixture.URL("")
	notConnected := `{"error":"agent ` + e.fixture.AgentID + ` not connected"}`
	var cases []routeCase

	// Host reads: viewer.
	for _, p := range []string{"/security-scan", "/security-scans", "/security-checks", "/config-audit", "/config-audits", "/config-auditors"} {
		cases = append(cases,
			routeCase{role: "viewer", method: "GET", path: host + p, allowed: true},
			routeCase{role: "non-member", method: "GET", path: host + p, status: 403, want: deniedProjectRole},
			routeCase{role: "", method: "GET", path: host + p, status: 401},
		)
	}
	// Scans: operator.
	for _, p := range []string{"/security-scan", "/config-audit"} {
		cases = append(cases,
			routeCase{role: "viewer", method: "POST", path: host + p, status: 403, want: deniedProjectRole},
			routeCase{role: "non-member", method: "POST", path: host + p, status: 403, want: deniedProjectRole},
			routeCase{role: "operator", method: "POST", path: host + p, status: 404, want: notConnected},
			routeCase{role: "admin", method: "POST", path: host + p, status: 404, want: notConnected},
			routeCase{role: "operator", method: "POST", path: "/api/v1/projects/" + pid + "/hosts/" + e.otherHost + p, status: 404, want: `{"error":"host not found"}`},
		)
	}
	findings := "/api/v1/projects/" + pid + "/security-findings"
	cases = append(cases,
		routeCase{role: "viewer", method: "GET", path: findings, status: 200},
		routeCase{role: "viewer", method: "GET", path: findings + "?cursor=junk", status: 400, want: `{"error":"invalid cursor"}`},
		routeCase{role: "non-member", method: "GET", path: findings, status: 403, want: deniedProjectRole},
		routeCase{role: "global-admin", method: "GET", path: "/api/v1/projects/nope/security-findings", status: 404, want: `{"error":"project not found"}`},
		routeCase{role: "", method: "GET", path: findings, status: 401},
	)

	// Plugins: project admin.
	install := `{"plugin_id":"p","version":"1"}`
	for _, rt := range []struct{ method, path, body string }{
		{"GET", "/plugins", ""},
		{"POST", "/plugins", `{}`},
		{"POST", "/plugins/install_marketplace", install},
		{"POST", "/plugins/install_system", install},
		{"DELETE", "/plugins/p", ""},
		{"PATCH", "/plugins/p", `{"enabled":true}`},
		{"GET", "/plugins/p/logs", ""},
		{"GET", "/plugin_compat", ""},
		{"POST", "/plugins/p/upgrade_preview", `{"version":"2"}`},
		{"POST", "/plugins/p/upgrade", `{"version":"2"}`},
	} {
		for _, role := range []string{"viewer", "operator", "non-member"} {
			cases = append(cases, routeCase{role: role, method: rt.method, path: agent + rt.path, body: rt.body, status: 403, want: deniedProjectRole})
		}
		cases = append(cases,
			routeCase{role: "admin", method: rt.method, path: agent + rt.path, body: rt.body, allowed: true},
			routeCase{role: "global-admin", method: rt.method, path: agent + rt.path, body: rt.body, allowed: true},
			routeCase{role: "", method: rt.method, path: agent + rt.path, body: rt.body, status: 401},
		)
	}
	cases = append(cases,
		routeCase{role: "admin", method: "GET", path: agent + "/plugins", status: 404, want: "agent not connected"},
		routeCase{role: "admin", method: "POST", path: agent + "/plugins", body: `{}`, status: 400},
		routeCase{role: "admin", method: "POST", path: agent + "/plugins/install_marketplace", body: install, status: 503,
			want: `{"error":"marketplace catalog not configured on this server"}`},
		routeCase{role: "admin", method: "POST", path: agent + "/plugins/install_system", body: install, status: 503,
			want: `{"error":"system plugin bundle not configured on this server"}`},
	)

	// Upgrades (#475): project admin; they fetch from the marketplace.
	noMarket := `{"error":"marketplace catalog not configured on this server"}`
	bulkUpgrade := "/api/v1/projects/" + pid + "/agents/bulk/upgrade_plugin"
	bulkBody := `{"agent_ids":[` + jsonString(e.fixture.AgentID) + `],"plugin_id":"p","version":"2"}`
	updates := "/api/v1/projects/" + pid + "/plugins/updates"
	for _, role := range []string{"viewer", "operator", "non-member"} {
		cases = append(cases,
			routeCase{role: role, method: "POST", path: bulkUpgrade, body: bulkBody, status: 403, want: deniedProjectRole},
			routeCase{role: role, method: "GET", path: updates, status: 403, want: deniedProjectRole},
		)
	}
	cases = append(cases,
		routeCase{role: "admin", method: "POST", path: agent + "/plugins/p/upgrade", body: `{"version":"2"}`, status: 503, want: noMarket},
		routeCase{role: "admin", method: "POST", path: agent + "/plugins/p/upgrade_preview", body: `{"version":"2"}`, status: 503, want: noMarket},
		routeCase{role: "admin", method: "POST", path: bulkUpgrade, body: bulkBody, status: 503, want: noMarket},
		routeCase{role: "", method: "POST", path: bulkUpgrade, body: bulkBody, status: 401},
		routeCase{role: "admin", method: "GET", path: updates, status: 200},
		routeCase{role: "global-admin", method: "GET", path: updates, status: 200},
		routeCase{role: "", method: "GET", path: updates, status: 401},
	)

	// Marketplace: browsing for everyone, refresh for global admins.
	for _, p := range []string{"/plugins", "/plugins/p/versions", "/status"} {
		cases = append(cases,
			routeCase{role: "non-member", method: "GET", path: "/api/v1/marketplace" + p, status: 200},
			routeCase{role: "", method: "GET", path: "/api/v1/marketplace" + p, status: 401},
		)
	}
	cases = append(cases,
		// No index is configured here, which is not a failed sync.
		routeCase{role: "viewer", method: "GET", path: "/api/v1/marketplace/status", status: 200,
			want: `{"configured":false,"official":false,"official_available":false,"status":"never_synced"}`},
		routeCase{role: "admin", method: "POST", path: "/api/v1/marketplace/refresh", status: 403, want: `{"error":"insufficient role"}`},
		routeCase{role: "global-admin", method: "POST", path: "/api/v1/marketplace/refresh", status: 200},
		routeCase{role: "", method: "POST", path: "/api/v1/marketplace/refresh", status: 401},
	)
	e.check(t, cases)
}

// Plugin routes now check that the agent belongs to the project in the
// path: an agent of another project used to be reachable by an admin of
// any project (and the compatibility report answered "agent not found"
// for it). An unknown agent reads as missing to a global admin and is
// refused to everyone else.
func TestPluginRoutes_AgentOfAnotherProjectRefused(t *testing.T) {
	e := setupPluginSecurityAuthzEnv(t)
	prefix := "/api/v1/projects/" + e.fixture.ProjectID + "/agents/"
	notIn := `{"error":"agent not in project"}`
	var cases []routeCase
	for _, rt := range []struct{ method, path, body string }{
		{"GET", "/plugins", ""},
		{"POST", "/plugins", `{}`},
		{"DELETE", "/plugins/p", ""},
		{"PATCH", "/plugins/p", `{"enabled":true}`},
		{"GET", "/plugins/p/logs", ""},
		{"GET", "/plugin_compat", ""},
	} {
		cases = append(cases,
			routeCase{role: "admin", method: rt.method, path: prefix + e.otherAgent + rt.path, body: rt.body, status: 403, want: notIn},
			routeCase{role: "global-admin", method: rt.method, path: prefix + e.otherAgent + rt.path, body: rt.body, status: 403, want: notIn},
			routeCase{role: "admin", method: rt.method, path: prefix + "ghost" + rt.path, body: rt.body, status: 403, want: notIn},
			routeCase{role: "global-admin", method: rt.method, path: prefix + "ghost" + rt.path, body: rt.body, status: 404, want: `{"error":"agent not found"}`},
		)
	}
	e.check(t, cases)
}
