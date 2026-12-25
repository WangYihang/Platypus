package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/mcpserver"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// MCP inventory tools: permission and redaction filtering,
// bounding and paging, the action gate, and the activity log.

// inventoryAgent is echoAgent plus the inventory collector plugins:
// every plugin call answers one page that is the last one.
func inventoryAgent(req *v2pb.RpcRequest) *v2pb.RpcResponse {
	if pc := req.GetPluginCall(); pc != nil {
		payload := `{"done":true,"agent_pid":9,` +
			`"processes":[{"pid":1,"name":"init","cmdline":["/sbin/init"],"environment":{"PATH":"/bin","DB_PASSWORD":"fresh-secret"}}],` +
			`"files":[{"path":"/etc/environment","kind":"environment","variables":{"TZ":"UTC"}}],` +
			`"entries":[{"user":"root","shell":"bash","source_path":"/root/.bash_history","entry_index":0,"command":"uptime"}]}`
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_PluginCall{PluginCall: &v2pb.PluginCallResponse{Payload: []byte(payload)}}}
	}
	return echoAgent(req)
}

type mcpInventoryEnv struct {
	*mcpEnv
	hostID, otherHostID string
	viewer, operator    *user.User
}

func setupMCPInventory(t *testing.T, opts mcpserver.Options) *mcpInventoryEnv {
	t.Helper()
	env := setupMCP(t, opts, inventoryAgent, nil)
	db, ctx := env.fixture.DB, context.Background()
	e := &mcpInventoryEnv{mcpEnv: env, hostID: env.fixture.HostID(t)}
	e.viewer = seedUserForAPITest(t, db, "inv-viewer", user.RoleViewer)
	e.operator = seedUserForAPITest(t, db, "inv-operator", user.RoleViewer)
	for u, role := range map[*user.User]user.Role{e.viewer: user.RoleViewer, e.operator: user.RoleOperator} {
		if err := db.Projects().AddMember(ctx, env.fixture.ProjectID, u.ID, role); err != nil {
			t.Fatal(err)
		}
	}
	// A host of another project, with its own snapshot.
	admin, _ := db.Users().GetByUsername(ctx, "agent-route-admin")
	other := seedProjectForAPITest(t, db, "inv-other", admin)
	h, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: other.ID, MachineID: "m-other", Fingerprint: "fp-other", Hostname: "other-host",
		OS: "linux", SeenAt: time.Now().UTC(), AgentID: "other-agent",
	})
	if err != nil {
		t.Fatal(err)
	}
	e.otherHostID = h.ID

	env1 := map[string]string{"API_TOKEN": "raw-secret", "LONG": strings.Repeat("v", 1000)}
	for i := range 150 {
		env1[fmt.Sprintf("VAR_%03d", i)] = "x"
	}
	for _, host := range []struct{ id, project string }{{e.hostID, env.fixture.ProjectID}, {e.otherHostID, other.ID}} {
		payload, _ := json.Marshal(inventory.Snapshot{
			CollectedAtUnix: 100, ProcessCount: 1, VariableCount: len(env1),
			Processes: []inventory.EnvProcess{{PID: 42, Name: "app", User: "svc", Cmdline: []string{"app", "--password=hunter2"}, Environment: env1}},
			Files:     []inventory.EnvFile{},
		})
		if err := db.EnvSnapshots().Save(ctx, &storage.EnvSnapshot{HostID: host.id, ProjectID: host.project, CollectedAtUnix: 100, UpdatedAtUnix: 100, Payload: payload}); err != nil {
			t.Fatal(err)
		}
	}
	entries := make([]*storage.CommandHistoryEntry, 70)
	for i := range entries {
		entries[i] = &storage.CommandHistoryEntry{SourcePath: "/root/.bash_history", EntryIndex: int64(i), OccurredAtUnix: int64(1000 + i), Command: fmt.Sprintf("echo %d", i)}
	}
	entries[69].Command = "curl " + strings.Repeat("z", 3000)
	if _, err := db.CommandHistory().UpsertEntries(ctx, e.hostID, env.fixture.ProjectID, entries, 10); err != nil {
		t.Fatal(err)
	}
	return e
}

func recordActivity(t *testing.T, db *storage.DB) {
	t.Helper()
	rec := activity.New(db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { rec.Close(); activity.SetRecorder(nil) })
}

// activityRow waits for a row of action with outcome whose meta
// contains every one of meta.
func activityRow(t *testing.T, db *storage.DB, action, outcome string, meta ...string) *storage.Activity {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		rows, _, err := db.Activities().List(context.Background(), storage.AllHosts(), storage.ActivityFilter{})
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range rows {
			if a.Action == action && a.Outcome == outcome && containsAll(a.Meta, meta) {
				return a
			}
		}
		if time.Now().After(deadline) {
			for _, a := range rows {
				t.Logf("row %s %s %s", a.Action, a.Outcome, a.Meta)
			}
			t.Fatalf("no %s %s activity row with %v", action, outcome, meta)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func containsAll(s string, subs []string) bool {
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			return false
		}
	}
	return true
}

func TestMCP_InventoryReadTools(t *testing.T) {
	e := setupMCPInventory(t, mcpserver.Options{})
	db := e.fixture.DB
	recordActivity(t, db)
	host := map[string]any{"host": e.hostID}

	// Viewer: summary and variable names, values masked; no history;
	// no host of another project.
	cs := e.connect(t, mintPATForTest(t, db, e.viewer, []string{"projects:read", "hosts:read", "inventory:read"}))
	var sum operations.HostEnvironmentSummary
	res := call(t, cs, "get_host_environment_summary", host, &sum)
	if res.IsError || !sum.Collected || len(sum.Processes) != 1 || sum.Processes[0].EnvVarCount != 152 || strings.Contains(toolText(res), "raw-secret") {
		t.Fatalf("viewer summary: %s", toolText(res))
	}
	var vars operations.HostEnvVariablesResult
	call(t, cs, "list_host_env_variables", map[string]any{"host": e.hostID, "name": "token"}, &vars)
	if len(vars.Variables) != 1 || vars.Variables[0].Value != inventory.Mask || vars.Redaction != inventory.RedactAll || !vars.ValuesHiddenByMCP {
		t.Fatalf("viewer variables: %+v", vars)
	}
	if res = call(t, cs, "list_command_history", host, nil); !res.IsError || !strings.Contains(toolText(res), "forbidden") {
		t.Fatalf("viewer history: %s", toolText(res))
	}
	if res = call(t, cs, "get_host_environment_summary", map[string]any{"host": e.otherHostID}, nil); !res.IsError || strings.Contains(toolText(res), "hunter2") {
		t.Fatalf("viewer summary of another project's host: %s", toolText(res))
	}
	activityRow(t, db, "inventory.history.view", storage.OutcomeDenied)

	// Operator: values still masked (no --mcp-allow-secret-values).
	cs = e.connect(t, mintSessionForTest(t, db, e.operator))
	vars = operations.HostEnvVariablesResult{}
	call(t, cs, "list_host_env_variables", map[string]any{"host": e.hostID, "name": "token"}, &vars)
	if vars.Variables[0].Value != inventory.Mask || !vars.ValuesHiddenByMCP {
		t.Fatalf("operator variables without --mcp-allow-secret-values: %+v", vars)
	}
	var found operations.EnvSearchResult
	call(t, cs, "search_environment", map[string]any{"project": e.fixture.ProjectID, "value": "raw"}, &found)
	if len(found.Matches) != 0 || found.Redaction != inventory.RedactAll {
		t.Fatalf("value probe found %+v", found)
	}
	// Paging: default page, cursor round trip, clamp, value cut.
	vars = operations.HostEnvVariablesResult{}
	call(t, cs, "list_host_env_variables", host, &vars)
	if len(vars.Variables) != 100 || vars.Total != 152 || vars.NextCursor == "" {
		t.Fatalf("first page: %d of %d, next %q", len(vars.Variables), vars.Total, vars.NextCursor)
	}
	next := operations.HostEnvVariablesResult{}
	call(t, cs, "list_host_env_variables", map[string]any{"host": e.hostID, "cursor": vars.NextCursor, "limit": 100000}, &next)
	if len(next.Variables) != 52 || next.NextCursor != "" || next.Variables[0].Name == vars.Variables[0].Name {
		t.Fatalf("last page: %d, next %q", len(next.Variables), next.NextCursor)
	}

	var hist operations.CommandHistoryResult
	call(t, cs, "list_command_history", host, &hist)
	if len(hist.Entries) != 50 || hist.Total != 70 || hist.NextCursor != "50" || !hist.Entries[0].Truncated || len(hist.Entries[0].Command) != operations.MaxHistoryCommandBytes {
		t.Fatalf("history page: %d of %d, next %q, first truncated=%v", len(hist.Entries), hist.Total, hist.NextCursor, hist.Entries[0].Truncated)
	}
	hist = operations.CommandHistoryResult{}
	call(t, cs, "list_command_history", map[string]any{"host": e.hostID, "cursor": "50", "limit": 5000}, &hist)
	if len(hist.Entries) != 20 || hist.NextCursor != "" {
		t.Fatalf("history last page: %d, next %q", len(hist.Entries), hist.NextCursor)
	}
	var hs operations.HistorySearchResult
	call(t, cs, "search_command_history", map[string]any{"project": e.fixture.ProjectID, "query": "curl"}, &hs)
	if len(hs.Entries) != 1 || !hs.Entries[0].Truncated || hs.NextCursor != "" {
		t.Fatalf("history search: %+v", hs)
	}
	var st operations.InventoryStatusResult
	call(t, cs, "get_inventory_status", host, &st)
	var ann operations.HostAnnotationsResult
	call(t, cs, "get_host_annotations", host, &ann)

	// The operator's token without inventory:history is refused.
	cs = e.connect(t, mintPATForTest(t, db, e.operator, []string{"hosts:read", "inventory:read", "inventory:secrets"}))
	if res = call(t, cs, "list_command_history", host, nil); !res.IsError || !strings.Contains(toolText(res), "scope") {
		t.Fatalf("scoped token history: %s", toolText(res))
	}

	// Every tool left a row, with the origin and the redaction.
	for action, meta := range map[string][]string{
		"inventory.env.summary":    {`"origin":"mcp"`, `"redaction":"all"`, `"values_hidden_by_mcp":true`},
		"inventory.env.variables":  {`"origin":"mcp"`, `"redaction":"all"`, `"returned":100`, `"masked_values":`},
		"inventory.env.search":     {`"origin":"mcp"`, `"redaction":"all"`, `"value_query":true`},
		"inventory.history.view":   {`"origin":"mcp"`, `"redaction":"none"`, `"truncated":1`},
		"inventory.history.search": {`"origin":"mcp"`, `"redaction":"none"`},
		"inventory.status.view":    {`"origin":"mcp"`},
		"host.annotations.view":    {`"origin":"mcp"`},
	} {
		row := activityRow(t, db, action, storage.OutcomeSuccess, meta...)
		if strings.HasPrefix(action, "inventory.env.summary") && (row.TargetType != "host" || row.TargetID != e.hostID) {
			t.Errorf("%s target %s %s", action, row.TargetType, row.TargetID)
		}
		if strings.Contains(row.Meta, "raw-secret") {
			t.Errorf("%s meta leaks a value: %s", action, row.Meta)
		}
	}
	activityRow(t, db, "inventory.history.view", storage.OutcomeDenied)

	// REST is unchanged: the operator sees values, every history row,
	// whole commands and no cursor.
	srv := httptest.NewServer(hostsRouterWithHandler(t, db, NewHostsHandler(db)))
	t.Cleanup(srv.Close)
	token := mintSessionForTest(t, db, e.operator)
	get := func(path string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/projects/"+e.fixture.ProjectID+"/hosts/"+e.hostID+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		return resp
	}
	resp := get("/env")
	var envRes operations.HostEnvironmentResult
	_ = json.NewDecoder(resp.Body).Decode(&envRes)
	if resp.StatusCode != 200 || !strings.Contains(string(envRes.Snapshot), "raw-secret") || envRes.ValuesHiddenByMCP {
		t.Fatalf("REST env: %d %+v", resp.StatusCode, envRes.Redaction)
	}
	resp = get("/command-history")
	var raw map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&raw)
	entries, _ := raw["entries"].([]any)
	if resp.StatusCode != 200 || len(entries) != 70 || raw["next_cursor"] != nil || strings.Contains(fmt.Sprint(entries[0]), "truncated") {
		t.Fatalf("REST history: %d, %d entries, %v", resp.StatusCode, len(entries), raw["next_cursor"])
	}
	resp = get("/env/summary")
	sum = operations.HostEnvironmentSummary{}
	_ = json.NewDecoder(resp.Body).Decode(&sum)
	if resp.StatusCode != 200 || !sum.Collected || sum.Processes[0].Cmdline != "app --password=hunter2" {
		t.Fatalf("REST summary: %d %+v", resp.StatusCode, sum)
	}
}

func TestMCP_InventorySecretValuesFlag(t *testing.T) {
	e := setupMCPInventory(t, mcpserver.Options{AllowSecretValues: true})
	db := e.fixture.DB
	args := map[string]any{"host": e.hostID, "name": "token"}
	var vars operations.HostEnvVariablesResult
	call(t, e.connect(t, mintSessionForTest(t, db, e.operator)), "list_host_env_variables", args, &vars)
	if vars.Variables[0].Value != "raw-secret" || vars.ValuesHiddenByMCP || vars.Redaction != inventory.RedactNone {
		t.Fatalf("operator with --mcp-allow-secret-values: %+v", vars)
	}
	vars = operations.HostEnvVariablesResult{}
	call(t, e.connect(t, mintSessionForTest(t, db, e.viewer)), "list_host_env_variables", args, &vars)
	if vars.Variables[0].Value != inventory.Mask {
		t.Fatalf("viewer with --mcp-allow-secret-values: %+v", vars)
	}
	// The token's scopes still bind: without inventory:secrets, masked.
	vars = operations.HostEnvVariablesResult{}
	call(t, e.connect(t, mintPATForTest(t, db, e.operator, []string{"hosts:read", "inventory:read"})), "list_host_env_variables", args, &vars)
	if vars.Variables[0].Value != inventory.Mask {
		t.Fatalf("token without inventory:secrets: %+v", vars)
	}
}

func TestMCP_InventoryActions(t *testing.T) {
	off := setupMCPInventory(t, mcpserver.Options{})
	tools := toolNames(t, off.connect(t, off.fixture.Token))
	for _, name := range []string{"refresh_host_environment", "refresh_command_history", "refresh_host_ssh_audit", "refresh_auth_events", "refresh_host_autostart", "refresh_host_containers", "refresh_host_credential_files", "refresh_host_network_security", "refresh_host_package_audit", "refresh_host_hardware", "refresh_host_developer_tools", "refresh_host_git_repositories", "refresh_host_file_integrity"} {
		if tools[name] != nil {
			t.Fatalf("%s offered without --mcp-allow-actions", name)
		}
	}

	e := setupMCPInventory(t, mcpserver.Options{AllowActions: true})
	db := e.fixture.DB
	recordActivity(t, db)
	host := map[string]any{"host": e.hostID}
	throttle := e.fixture.RBAC.RPCThrottle()
	at := time.Unix(1_700_000_000, 0)
	throttle.now = func() time.Time { return at } // no refill
	throttle.cfg.burst = 2

	// A viewer is refused, and not charged.
	cs := e.connect(t, mintSessionForTest(t, db, e.viewer))
	if res := call(t, cs, "refresh_host_environment", map[string]any{"project": e.fixture.ProjectID, "host": e.hostID}, nil); !res.IsError || !strings.Contains(toolText(res), "forbidden") {
		t.Fatalf("viewer refresh: %s", toolText(res))
	}
	activityRow(t, db, "inventory.env.refresh", storage.OutcomeDenied)

	cs = e.connect(t, mintSessionForTest(t, db, e.operator))
	var sum operations.HostEnvironmentSummary
	res := call(t, cs, "refresh_host_environment", host, &sum)
	if res.IsError || !sum.Collected || len(sum.Processes) != 1 || sum.Processes[0].Name != "init" || sum.Processes[0].EnvVarCount != 2 {
		t.Fatalf("refresh summary: %s", toolText(res))
	}
	if strings.Contains(toolText(res), "fresh-secret") || strings.Contains(toolText(res), `"snapshot"`) {
		t.Fatalf("refresh answered with values: %s", toolText(res))
	}
	var rec operations.RefreshHistoryResult
	if res = call(t, cs, "refresh_command_history", host, &rec); res.IsError || rec.Recorded != 1 {
		t.Fatalf("history refresh: %s", toolText(res))
	}
	// The budget (2) is spent.
	if res = call(t, cs, "refresh_command_history", host, nil); !res.IsError || !strings.Contains(toolText(res), "rate") {
		t.Fatalf("third refresh: %s", toolText(res))
	}
	activityRow(t, db, "inventory.env.refresh", storage.OutcomeSuccess, `"origin":"mcp"`, `"values_hidden_by_mcp":true`, `"processes":1`)
	activityRow(t, db, "inventory.history.refresh", storage.OutcomeSuccess)
}
