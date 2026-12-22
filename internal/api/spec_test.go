package api

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/mcpserver"
	"github.com/WangYihang/Platypus/internal/mesh"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/ops"
	"github.com/WangYihang/Platypus/internal/webui"
)

// internalRoutes are the routes the API description leaves out: no
// program written against the API calls them. Each has its reason.
var internalRoutes = map[string]string{
	"GET /":                                "the web UI",
	"GET /assets/*filepath":                "the web UI",
	"GET /favicon.ico":                     "the web UI",
	"GET /swagger/*any":                    "shows the API description",
	"GET /livez":                           "health probe, for the platform that runs the server",
	"GET /healthz":                         "health probe, for the platform that runs the server",
	"GET /readyz":                          "health probe, for the platform that runs the server",
	"GET /api/v1/mcp":                      "MCP has its own protocol (docs/mcp.md)",
	"POST /api/v1/mcp":                     "MCP has its own protocol (docs/mcp.md)",
	"DELETE /api/v1/mcp":                   "MCP has its own protocol (docs/mcp.md)",
	"POST /api/v1/agents/enroll":           "only agents call it",
	"GET /api/v1/agent/link":               "only agents call it, a WebSocket",
	"GET " + mesh.LinkPath:                 "only agents call it, a WebSocket",
	"GET /v1/manifest/:channel":            "only agents and install scripts call it",
	"GET /v1/manifest/:channel/signature":  "only agents and install scripts call it",
	"GET /v1/artifacts/:os/:arch/:version": "only agents and install scripts call it",
	"GET /api/v1/install/:token":           "an install script, for a shell",
	"GET /notify":                          "WebSocket of the web UI",
	"GET " + terminalPath:                  "WebSocket of the web UI's terminal",
	"POST /api/v1/auth/refresh":            "always 410: tells old clients that it is gone",
}

// undocumented are the routes that are still to be described (#546). It
// may only shrink.
var undocumented = []string{
	"POST /api/v1/projects",
	"POST /api/v1/projects/:pid/agents/:agent_id/fs/scan",
	"POST /api/v1/projects/:pid/agents/:agent_id/fs/archive",
	"POST /api/v1/projects/:pid/agents/:agent_id/fs/preview-token",
	"POST /api/v1/projects/:pid/agents/:agent_id/fs/rename",
	"POST /api/v1/projects/:pid/agents/:agent_id/fs/mkdir",
	"POST /api/v1/projects/:pid/agents/:agent_id/upgrade",
	"POST /api/v1/projects/:pid/agents/:agent_id/exec",
	"POST /api/v1/projects/:pid/hosts/:hid/replace",
	"POST /api/v1/projects/:pid/hosts/:hid/reject",
	"POST /api/v1/projects/:pid/hosts/:hid/restore",
	"POST /api/v1/projects/:pid/hosts/:hid/control-proof/rotate",
	"POST /api/v1/projects/:pid/hosts/:hid/config-audit",
	"POST /api/v1/projects/:pid/hosts/:hid/approve",
	"POST /api/v1/projects/:pid/hosts/:hid/security-scan",
	"POST /api/v1/projects/:pid/enrollment-presets",
	"POST /api/v1/projects/:pid/enrollment-presets/seed",
	"POST /api/v1/projects/:pid/install-artifacts",
	"POST /api/v1/projects/:pid/members",
	"POST /api/v1/projects/:pid/dispatch",
	"POST /api/v1/projects/:pid/pat-tokens",
	"POST /api/v1/projects/:pid/secrets",
	"POST /api/v1/projects/:pid/transfers/:id/cancel",
	"POST /api/v1/projects/:pid/ca",
	"POST /api/v1/auth/login",
	"POST /api/v1/auth/logout",
	"POST /api/v1/auth/bootstrap",
	"POST /api/v1/account/pat",
	"POST /api/v1/admin/roles",
	"POST /api/v1/marketplace/refresh",
	"POST /api/v1/users",
	"GET /api/v1/projects",
	"GET /api/v1/projects/:pid",
	"GET /api/v1/projects/:pid/hosts/pending",
	"GET /api/v1/projects/:pid/hosts/pending/count",
	"GET /api/v1/projects/:pid/hosts/archived",
	"GET /api/v1/projects/:pid/hosts/:hid",
	"GET /api/v1/projects/:pid/hosts/:hid/control-proof",
	"GET /api/v1/projects/:pid/hosts/:hid/config-audit",
	"GET /api/v1/projects/:pid/hosts/:hid/config-audits",
	"GET /api/v1/projects/:pid/hosts/:hid/config-auditors",
	"GET /api/v1/projects/:pid/hosts/:hid/security-scan",
	"GET /api/v1/projects/:pid/hosts/:hid/security-scans",
	"GET /api/v1/projects/:pid/hosts/:hid/security-checks",
	"GET /api/v1/projects/:pid/hosts/:hid/sessions",
	"GET /api/v1/projects/:pid/hosts/:hid/sysinfo",
	"GET /api/v1/projects/:pid/hosts/:hid/processes",
	"GET /api/v1/projects/:pid/hosts/:hid/transfers",
	"GET /api/v1/projects/:pid/agents/:agent_id/plugins",
	"GET /api/v1/projects/:pid/agents/:agent_id/plugins/:plugin_id/logs",
	"GET /api/v1/projects/:pid/agents/:agent_id/fs/read",
	"GET /api/v1/projects/:pid/agents/:agent_id/fs/list",
	"GET /api/v1/projects/:pid/agents/:agent_id/fs/stat",
	"GET /api/v1/projects/:pid/agents/:agent_id/sys",
	"GET /api/v1/projects/:pid/activities/export",
	"GET /api/v1/projects/:pid/install-artifacts",
	"GET /api/v1/projects/:pid/install-artifacts/:did",
	"GET /api/v1/projects/:pid/recordings",
	"GET /api/v1/projects/:pid/recordings/:id",
	"GET /api/v1/projects/:pid/recordings/:id/cast",
	"GET /api/v1/projects/:pid/recordings/:id/download_url",
	"GET /api/v1/projects/:pid/security-findings",
	"GET /api/v1/projects/:pid/secrets",
	"GET /api/v1/projects/:pid/sessions",
	"GET /api/v1/projects/:pid/sessions/stats",
	"GET /api/v1/projects/:pid/topology/links/:a/:b/stats",
	"GET /api/v1/projects/:pid/topology/machines/:hid/stats",
	"GET /api/v1/projects/:pid/transfers",
	"GET /api/v1/projects/:pid/pat-tokens",
	"GET /api/v1/projects/:pid/pat-tokens/:tid",
	"GET /api/v1/projects/:pid/ca",
	"GET /api/v1/projects/:pid/certs",
	"GET /api/v1/projects/:pid/crl",
	"GET /api/v1/projects/:pid/enrollment-presets",
	"GET /api/v1/projects/:pid/enrollment-presets/:rid",
	"GET /api/v1/projects/:pid/members",
	"GET /api/v1/account/pat",
	"GET /api/v1/account/pat/:tid",
	"GET /api/v1/account/permissions",
	"GET /api/v1/activities/export",
	"GET /api/v1/admin/roles",
	"GET /api/v1/admin/roles/:slug",
	"GET /api/v1/admin/permissions",
	"GET /api/v1/admin/settings",
	"GET /api/v1/auth/info",
	"GET /api/v1/auth/sessions",
	"GET /api/v1/ipinfo",
	"GET /api/v1/marketplace/plugins",
	"GET /api/v1/marketplace/plugins/:id/versions",
	"GET /api/v1/marketplace/status",
	"GET /api/v1/users",
	"GET /api/v1/users/:id",
	"GET /api/v1/system-plugins",
	"GET /api/v1/transfers",
	"PATCH /api/v1/projects/:pid",
	"PATCH /api/v1/projects/:pid/agents/:agent_id/plugins/:plugin_id",
	"PATCH /api/v1/projects/:pid/agents/:agent_id/fs/mode",
	"PATCH /api/v1/projects/:pid/recordings/:id",
	"PATCH /api/v1/auth/password",
	"PATCH /api/v1/admin/roles/:slug",
	"PATCH /api/v1/users/:id",
	"DELETE /api/v1/projects/:pid",
	"DELETE /api/v1/projects/:pid/hosts/:hid",
	"DELETE /api/v1/projects/:pid/agents/:agent_id/plugins/:plugin_id",
	"DELETE /api/v1/projects/:pid/agents/:agent_id/fs/remove",
	"DELETE /api/v1/projects/:pid/recordings/:id",
	"DELETE /api/v1/projects/:pid/members/:uid",
	"DELETE /api/v1/projects/:pid/pat-tokens/:tid",
	"DELETE /api/v1/projects/:pid/enrollment-presets/:rid",
	"DELETE /api/v1/projects/:pid/secrets/:sid",
	"DELETE /api/v1/projects/:pid/install-artifacts/:did",
	"DELETE /api/v1/projects/:pid/certs/:serial",
	"DELETE /api/v1/admin/roles/:slug",
	"DELETE /api/v1/admin/settings/:key",
	"DELETE /api/v1/auth/sessions/:sid",
	"DELETE /api/v1/account/pat/:tid",
	"DELETE /api/v1/users/:id",
	"PUT /api/v1/projects/:pid/agents/:agent_id/fs/write",
	"PUT /api/v1/projects/:pid/agents/:agent_id/fs/upload",
	"PUT /api/v1/projects/:pid/enrollment-presets/:rid",
	"PUT /api/v1/admin/settings/:key",
}

const terminalPath = "/api/v1/projects/:pid/agents/:agent_id/terminal/ws"

// mountServer mounts every route the server has.
func mountServer(t *testing.T) *gin.Engine {
	t.Helper()
	r, f := mountAPI(t)
	RegisterProbeRoutes(r, ops.NewProbes())
	RegisterSwaggerRoutes(r)
	RegisterWebSocketRoutes(r, NewAuth(), NewNotifyHub(nil, nil))
	RegisterV2AgentEnrollRoute(r, &EnrollV2Handler{})
	RegisterV2AgentLinkRoute(r, &AgentLinkHandler{})
	RegisterMCPRoutes(r, core.NewAgentLinkService(), f.RBAC, mcpserver.Options{})
	core.RegisterDistributorRoutes(r, core.DistributorArgs{})
	webui.RegisterRoutes(r)
	r.GET(mesh.LinkPath, func(*gin.Context) {}) // as main.go does
	return r
}

// ownNames are the operationIds that are not the name of an operation:
// the route has none, or shares one with another route.
var ownNames = map[string]string{
	"exchange_token":             "no operation: signs in with the token of the desktop app",
	"get_server_info":            "no operation",
	"get_version":                "no operation",
	"get_mcp_setup":              "no operation",
	"get_install_trust":          "no operation",
	"list_install_platforms":     "no operation",
	"issue_ws_ticket":            "no operation",
	"inspect_plugin":             "no operation",
	"install_marketplace_plugin": "install_plugin with a build of the marketplace",
	"install_system_plugin":      "install_plugin with a build of the server",
	"lookup_ip":                  "no operation",
	"fs_write":                   "fs_upload without a transfer entry",
	"list_host_transfers":        "list_transfers of a host",
	"list_system_plugins":        "no operation",
	"get_host_inventory_policy":  "get_inventory_policy of a host",
	"set_host_inventory_policy":  "set_inventory_policy of a host",
}

type specOperation struct {
	ID         string `json:"operationId"`
	Parameters []struct {
		Name string `json:"name"`
		In   string `json:"in"`
	} `json:"parameters"`
	Responses map[string]json.RawMessage `json:"responses"`
	Security  []map[string]any           `json:"security"`
}

// specOperations reads docs/swagger.json by "METHOD /path/{param}".
func specOperations(t *testing.T) map[string]specOperation {
	t.Helper()
	raw, err := os.ReadFile("../../docs/swagger.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths       map[string]map[string]specOperation `json:"paths"`
		Definitions map[string]struct {
			Properties map[string]any `json:"properties"`
		} `json:"definitions"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	// A field without a json tag is sent under its Go name.
	snake := regexp.MustCompile(`^[a-z0-9_]+$`)
	for typ, def := range spec.Definitions {
		for name := range def.Properties {
			if !snake.MatchString(name) {
				t.Errorf("%s.%s has no json tag, or one that is not snake_case", typ, name)
			}
		}
	}
	out := map[string]specOperation{}
	for path, methods := range spec.Paths {
		for method, op := range methods {
			out[strings.ToUpper(method)+" "+path] = op
		}
	}
	return out
}

// TestSpec_HasEveryRoute: a route is in docs/swagger.json or in
// internalRoutes, and never in both.
func TestSpec_HasEveryRoute(t *testing.T) {
	documented := specOperations(t)
	param := regexp.MustCompile(`[:*](\w+)`)
	mounted := map[string]bool{}
	for _, r := range mountServer(t).Routes() {
		key := r.Method + " " + r.Path
		mounted[key] = true
		_, internal := internalRoutes[key]
		_, inSpec := documented[param.ReplaceAllString(key, "{$1}")]
		pending := slices.Contains(undocumented, key)
		switch {
		case (internal || pending) && inSpec:
			t.Errorf("%s is documented: take it out of internalRoutes or undocumented", key)
		case !internal && !pending && !inSpec:
			t.Errorf("%s is not documented: annotate its handler and run `task gen -- swagger`, or give a reason in internalRoutes", key)
		}
	}
	for _, key := range slices.Concat(slices.Collect(maps.Keys(internalRoutes)), undocumented) {
		if !mounted[key] {
			t.Errorf("the server does not have %s", key)
		}
	}
}

// TestSpec_Operations: each operation has an id a client can be
// generated from (the operation's name in internal/operations, or one of
// ownNames), describes a success, and names the parameters of its path.
func TestSpec_Operations(t *testing.T) {
	names := map[string]bool{}
	for _, s := range operations.New(operations.Deps{}).Specs() {
		names[s.Name] = true
	}
	used := map[string]string{}
	for route, op := range specOperations(t) {
		_, own := ownNames[op.ID]
		switch {
		case op.ID == "" && strings.Contains(route, "/alert"): // once #467 is merged
		case op.ID == "":
			t.Errorf("%s has no operationId: add @ID", route)
		case used[op.ID] != "":
			t.Errorf("%s and %s are both %s", route, used[op.ID], op.ID)
		case !names[op.ID] && !own:
			t.Errorf("%s: %s is not the name of an operation: use that, or say why not in ownNames", route, op.ID)
		}
		used[op.ID] = route
		inPath := map[string]bool{}
		for _, m := range regexp.MustCompile(`\{(\w+)\}`).FindAllStringSubmatch(route, -1) {
			inPath[m[1]] = true
		}
		for _, p := range op.Parameters {
			if p.In == "path" && !inPath[p.Name] {
				t.Errorf("%s has no {%s}", route, p.Name)
			}
			if p.In == "path" {
				delete(inPath, p.Name)
			}
		}
		for name := range inPath {
			t.Errorf("%s does not describe {%s}", route, name)
		}
		if !slices.ContainsFunc(slices.Collect(maps.Keys(op.Responses)), func(code string) bool { return code[0] == '2' || code[0] == '3' }) {
			t.Errorf("%s does not describe what it answers", route)
		}
	}
	for name := range ownNames {
		if used[name] == "" {
			t.Errorf("ownNames has %s, which no route uses", name)
		}
	}
}

// TestSpec_SeesEveryRegistration: mountServer calls each function that
// registers routes, and the server registers none by itself besides the
// mesh link.
func TestSpec_SeesEveryRegistration(t *testing.T) {
	read := func(globs ...string) string {
		var b strings.Builder
		for _, g := range globs {
			files, err := filepath.Glob(g)
			if err != nil || len(files) == 0 {
				t.Fatalf("%s: %v, %d files", g, err, len(files))
			}
			for _, f := range files {
				if strings.HasSuffix(f, "_test.go") && !strings.HasSuffix(g, "_test.go") {
					continue
				}
				raw, err := os.ReadFile(f)
				if err != nil {
					t.Fatal(err)
				}
				b.Write(raw)
			}
		}
		return b.String()
	}
	mounts := read("errors_test.go", "spec_test.go")
	source := read("*.go", "../core/*.go", "../webui/*.go")
	server := read("../../cmd/platypus-server/*.go")
	for _, m := range regexp.MustCompile(`(?m)^func (Register\w*Routes?)\(`).FindAllStringSubmatch(source, -1) {
		if !strings.Contains(server+source, "."+m[1]+"(") && !strings.Contains(source, "\t"+m[1]+"(") {
			t.Errorf("nothing calls %s", m[1])
		}
		if !strings.Contains(mounts, m[1]+"(") && !strings.Contains(source, "\t"+m[1]+"(") {
			t.Errorf("mountServer does not call %s: its routes are not checked", m[1])
		}
	}
	own := regexp.MustCompile(`\brest\.(GET|POST|PUT|PATCH|DELETE|Any|Handle)\([^,]*`).FindAllString(server, -1)
	if !slices.Equal(own, []string{"rest.GET(mesh.LinkPath"}) {
		t.Errorf("the server registers %v itself: add them to mountServer", own)
	}
}
