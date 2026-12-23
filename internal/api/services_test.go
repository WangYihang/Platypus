package api

import (
	"testing"

	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/mcpserver"
	"github.com/WangYihang/Platypus/internal/operations"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func servicesAgent(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
	if pc.GetPluginId() != inventory.ServicesPluginID || pc.GetMethod() != "collect_services" {
		return &v2pb.PluginCallResponse{Error: "plugin_not_installed"}
	}
	return &v2pb.PluginCallResponse{Payload: []byte(`{"done":true,"manager":"systemd","items":[
		{"name":"backup.service","load":"loaded","active":"failed","sub":"failed","result":"exit-code","restarts":0,"exit_code":1},
		{"name":"backup.timer","load":"loaded","active":"active","sub":"waiting","triggers":"backup.service"},
		{"name":"ssh.service","load":"loaded","active":"active","sub":"running","result":"success","restarts":0}]}`)}
}

func TestREST_Services(t *testing.T) {
	admin, viewer, do := auditHost(t, servicesAgent)
	do(viewer, "POST", "/services/refresh", 403, nil)
	var refreshed operations.AuditRefreshed
	if do(admin, "POST", "/services/refresh", 200, &refreshed); refreshed.Items != 3 || refreshed.Findings.High != 1 {
		t.Fatalf("refreshed = %+v", refreshed)
	}
	var head operations.HostAudit
	if do(viewer, "GET", "/services", 200, &head); !head.Collected || head.Types["timer"] != 1 || len(head.Findings) != 1 {
		t.Fatalf("head = %+v", head)
	}
	for query, want := range map[string]int{"": 3, "?type=timer": 1, "?flagged=true": 1, "?flag=service_failed": 1, "?flag=service_looping": 0, "?q=BACKUP": 2} {
		var page operations.HostServices
		if raw := do(viewer, "GET", "/services/items"+query, 200, &page); page.Total != want {
			t.Errorf("%s: %s", query, raw)
		}
	}
	do(viewer, "GET", "/services/items?type=nope", 400, nil)
	// A failed service is not a security finding: the host has no results.
	do(viewer, "GET", "/security-scan", 404, nil)
}

func TestMCP_Services(t *testing.T) {
	m := setupMCPInventory(t, mcpserver.Options{AllowActions: true})
	tools := toolNames(t, m.connect(t, m.fixture.Token))
	for _, name := range []string{"get_host_services", "list_host_services", "refresh_host_services"} {
		if tools[name] == nil {
			t.Errorf("%s is not offered", name)
		}
	}
}
