package api

import (
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/mcpserver"
	"github.com/WangYihang/Platypus/internal/operations"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// networkSecurityAgent answers both plugins: Redis for everyone, and a
// firewall that lets everything in.
func networkSecurityAgent(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
	switch pc.GetPluginId() + "/" + pc.GetMethod() {
	case SysNetSecurityPluginID + "/collect_network_security":
		return &v2pb.PluginCallResponse{Payload: []byte(`{"done":true,"items":[
			{"item":"listener","proto":"tcp","address":"0.0.0.0","port":6379,"programs":[{"name":"redis-server","user":"redis","unit":"redis.service"}]},
			{"item":"listener","proto":"tcp","address":"127.0.0.1","port":5432,"programs":[]},
			{"item":"resolver","address":"1.1.1.1","path":"/etc/resolv.conf","line":1}]}`)}
	case "com.platypus.sys-firewall-linux/firewall_state":
		return &v2pb.PluginCallResponse{Payload: []byte(`{"families":[{"family":"ipv4","state":"open","backend":"nftables","rules":0}]}`)}
	}
	return &v2pb.PluginCallResponse{Error: "plugin_not_installed"}
}

func TestREST_NetworkSecurity(t *testing.T) {
	admin, viewer, do := auditHost(t, networkSecurityAgent)
	do(viewer, "POST", "/network-security/refresh", 403, nil)
	var refreshed operations.AuditRefreshed
	if do(admin, "POST", "/network-security/refresh", 200, &refreshed); refreshed.Items != 4 || refreshed.Findings.High != 1 || refreshed.Findings.Medium != 1 {
		t.Fatalf("refreshed = %+v", refreshed)
	}
	var head operations.HostAudit
	if do(viewer, "GET", "/network-security", 200, &head); !head.Collected || head.Types["listener"] != 2 || len(head.Findings) != 2 {
		t.Fatalf("head = %+v", head)
	}
	for query, want := range map[string]int{
		"": 4, "?type=listener": 2, "?type=firewall&type=resolver": 2, "?flagged=true": 2, "?flag=no_firewall": 1, "?q=redis": 1, "?q=:5432": 1,
	} {
		var page operations.HostNetworkSecurity
		if raw := do(viewer, "GET", "/network-security/items"+query, 200, &page); page.Total != want || len(page.Items) != want {
			t.Errorf("%s: %s", query, raw)
		}
	}
	do(viewer, "GET", "/network-security/items?type=nope", 400, nil)
	if raw := do(viewer, "GET", "/security-scan", 200, nil); !strings.Contains(raw, "network_security.data_service_exposed") {
		t.Errorf("security: %s", raw)
	}
}

func TestMCP_NetworkSecurity(t *testing.T) {
	m := setupMCPInventory(t, mcpserver.Options{AllowActions: true})
	tools := toolNames(t, m.connect(t, m.fixture.Token))
	for _, name := range []string{"get_host_network_security", "list_host_network_security", "refresh_host_network_security"} {
		if tools[name] == nil {
			t.Errorf("%s is not offered", name)
		}
	}
}
