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

// hardwareAgent answers the collector's call with a machine whose disk is
// gone.
func hardwareAgent(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
	if pc.GetPluginId() != SysHardwarePluginID || pc.GetMethod() != "collect_hardware" {
		return &v2pb.PluginCallResponse{Error: "plugin_not_installed"}
	}
	return &v2pb.PluginCallResponse{Payload: []byte(`{"done":true,"items":[
		{"item":"system","product":"R740","serial":"MARK"},
		{"item":"disk","name":"sda","kind":"disk","serial":"MARK","state":"offline"},
		{"item":"module","name":"ext4"}]}`)}
}

func TestREST_Hardware(t *testing.T) {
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
	r := hostsRouterWithHandler(t, db, NewHostsHandler(db).WithAgentLinks(fakePluginAgent(t, "agent-a", hardwareAgent)))
	do := func(who *user.User, method, path string, want int, out any) string {
		t.Helper()
		w := probeReqWithPath(r, method, "/api/v1/projects/"+proj.ID+"/hosts/"+host.ID+path, mintSessionForTest(t, db, who), nil)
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

	do(viewer, "POST", "/hardware/refresh", 403, nil)
	var refreshed operations.AuditRefreshed
	if do(admin, "POST", "/hardware/refresh", 200, &refreshed); refreshed.Items != 3 || refreshed.Findings.High != 1 {
		t.Fatalf("refreshed = %+v", refreshed)
	}
	var head operations.HostAudit
	if do(viewer, "GET", "/hardware", 200, &head); !head.Collected || head.Types["disk"] != 1 || len(head.Findings) != 1 {
		t.Fatalf("head = %+v", head)
	}
	for query, want := range map[string]int{"": 3, "?type=disk": 1, "?type=disk&type=module": 2, "?flagged=true": 1, "?q=EXT": 1, "?q=MARK": 0} {
		var page operations.HostHardwareItems
		raw := do(viewer, "GET", "/hardware/items"+query, 200, &page)
		if page.Total != want || page.Redaction != "all" || strings.Contains(raw, "MARK") {
			t.Errorf("%s: %s", query, raw)
		}
	}
	if raw := do(admin, "GET", "/hardware/items?type=disk", 200, nil); !strings.Contains(raw, `"serial":"MARK"`) || !strings.Contains(raw, `"redaction":"none"`) {
		t.Errorf("admin: %s", raw)
	}
	for _, bad := range []string{"?type=nope", "?limit=ten", "?cursor=nope"} {
		do(viewer, "GET", "/hardware/items"+bad, 400, nil)
	}
	// A failing disk is not a security finding: the host has no results.
	do(viewer, "GET", "/security-scan", 404, nil)
}

func TestMCP_Hardware(t *testing.T) {
	m := setupMCPInventory(t, mcpserver.Options{AllowActions: true})
	tools := toolNames(t, m.connect(t, m.fixture.Token))
	for _, name := range []string{"get_host_hardware", "list_host_hardware", "refresh_host_hardware"} {
		if tools[name] == nil {
			t.Errorf("%s is not offered", name)
		}
	}
}
