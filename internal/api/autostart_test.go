package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/mcpserver"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// autostartAgent answers the autostart collector's call with a cron job
// and a shell startup file.
func autostartAgent(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
	if pc.GetPluginId() != SysAutostartPluginID || pc.GetMethod() != "collect_autostart" {
		return &v2pb.PluginCallResponse{Error: "plugin_not_installed"}
	}
	return &v2pb.PluginCallResponse{Payload: []byte(`{"done":true,"items":[
		{"item":"entry","kind":"cron","scope":"system","user":"root","path":"/etc/crontab","line":3,"name":"crontab","trigger":"schedule","schedule":"@daily",
		 "commands":[{"directive":"","command":"run hunter2"}],"enabled":true,"mtime_unix":1,"size":2,"mode":420,"flags":[]},
		{"item":"entry","kind":"shell","scope":"user","user":"ann","path":"/home/ann/.bashrc","name":".bashrc","trigger":"login","schedule":"",
		 "commands":[],"enabled":true,"mtime_unix":1,"size":2,"mode":420,"flags":[{"flag":"reverse_shell","lines":[7],"count":1}]}]}`)}
}

func TestREST_Autostart(t *testing.T) {
	_, db := hostsTestSetup(t)
	ctx := context.Background()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	viewer := seedUserForAPITest(t, db, "viewer", user.RoleViewer)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	if err := db.Projects().AddMember(ctx, proj.ID, viewer.ID, user.RoleViewer); err != nil {
		t.Fatal(err)
	}
	host := seedHostForSecurityTest(t, db, proj, "alpha")
	if _, err := db.ExecContext(ctx, `UPDATE hosts SET agent_id = ? WHERE id = ?`, "agent-a", host.ID); err != nil {
		t.Fatal(err)
	}
	r := hostsRouterWithHandler(t, db, NewHostsHandler(db).WithAgentLinks(fakePluginAgent(t, "agent-a", autostartAgent)))
	base := "/api/v1/projects/" + proj.ID + "/hosts/" + host.ID
	do := func(who *user.User, method, path string, want int, out any) string {
		t.Helper()
		w := probeReqWithPath(r, method, base+path, mintSessionForTest(t, db, who), nil)
		if w.Code != want {
			t.Fatalf("%s %s: %d %s; want %d", method, path, w.Code, w.Body, want)
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
		return w.Body.String()
	}

	do(viewer, "POST", "/autostart/refresh", 403, nil)
	var refreshed operations.AutostartRefreshed
	if do(admin, "POST", "/autostart/refresh", 200, &refreshed); refreshed.Entries != 2 || refreshed.Findings.Critical != 1 {
		t.Fatalf("refreshed = %+v", refreshed)
	}
	var head operations.HostAutostart
	if do(viewer, "GET", "/autostart", 200, &head); !head.Collected || head.Kinds["shell"] != 1 || len(head.Findings) != 1 {
		t.Fatalf("head = %+v", head)
	}
	for query, want := range map[string]int{
		"": 2, "?kind=cron": 1, "?kind=cron&kind=shell": 2, "?scope=user": 1, "?user=root": 1, "?flagged=true": 1,
		"?flag=reverse_shell": 1, "?q=bashrc": 1, "?q=hunter2": 0,
	} {
		var page operations.HostAutostartEntries
		if raw := do(viewer, "GET", "/autostart/entries"+query, 200, &page); page.Total != want || len(page.Entries) != want || strings.Contains(raw, "hunter2") {
			t.Errorf("%s: %s", query, raw)
		}
	}
	if raw := do(admin, "GET", "/autostart/entries?q=hunter2", 200, nil); !strings.Contains(raw, "run hunter2") {
		t.Errorf("admin: %s", raw)
	}
	for _, bad := range []string{"?kind=nope", "?scope=nope", "?limit=ten", "?cursor=nope"} {
		do(viewer, "GET", "/autostart/entries"+bad, 400, nil)
	}
	// The host's security results have the finding, without a scan.
	if raw := do(viewer, "GET", "/security-scan", 200, nil); !strings.Contains(raw, "autostart.reverse_shell") {
		t.Errorf("security: %s", raw)
	}
}

func TestMCP_Autostart(t *testing.T) {
	m := setupMCPInventory(t, mcpserver.Options{AllowActions: true})
	cs := m.connect(t, m.fixture.Token)
	tools := toolNames(t, cs)
	for _, name := range []string{"get_host_autostart", "list_host_autostart", "refresh_host_autostart"} {
		if tools[name] == nil {
			t.Errorf("%s is not offered", name)
		}
	}
}
