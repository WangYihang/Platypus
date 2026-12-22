package api

import (
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/mcpserver"
	"github.com/WangYihang/Platypus/internal/operations"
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
	admin, viewer, do := auditHost(t, hardwareAgent)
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
