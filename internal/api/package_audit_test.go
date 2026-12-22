package api

import (
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/operations"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// packageAuditAgent answers both plugins: a repository without a check, and
// one security update of two.
func packageAuditAgent(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
	switch pc.GetPluginId() + "/" + pc.GetMethod() {
	case SysPkgAuditPluginID + "/collect_package_audit":
		return &v2pb.PluginCallResponse{Payload: []byte(`{"done":true,"items":[
			{"item":"repository","manager":"apt","name":"example.org stable","urls":["https://example.org"],"urls_total":1,"enabled":true,"signed":"no","setting":"trusted=yes","keys":[],"path":"/etc/apt/sources.list","line":3},
			{"item":"restart","required":true,"running":"6.1.0-28-amd64","installed":[]}]}`)}
	case "com.platypus.sys-pkg-linux/pending_updates":
		return &v2pb.PluginCallResponse{Payload: []byte(`{"manager":"apt","updates_total":2,"security_total":1,"updates":[
			{"name":"openssl","installed":"3.0.15","available":"3.0.16","repository":"stable-security","security":"yes"},
			{"name":"tzdata","installed":"1","available":"2","repository":"stable","security":"no"}]}`)}
	}
	return &v2pb.PluginCallResponse{Error: "plugin_not_installed"}
}

func TestREST_PackageAudit(t *testing.T) {
	admin, viewer, do := auditHost(t, packageAuditAgent)
	do(viewer, "POST", "/package-audit/refresh", 403, nil)
	var refreshed operations.AuditRefreshed
	if do(admin, "POST", "/package-audit/refresh", 200, &refreshed); refreshed.Items != 6 || refreshed.Findings.Medium != 3 {
		t.Fatalf("refreshed = %+v", refreshed)
	}
	var head operations.HostAudit
	if do(viewer, "GET", "/package-audit", 200, &head); !head.Collected || head.Types["update"] != 2 || len(head.Findings) != 3 {
		t.Fatalf("head = %+v", head)
	}
	for query, want := range map[string]int{
		"": 6, "?type=update": 2, "?type=updates&type=restart": 2, "?flagged=true": 4, "?flag=repository_not_signed": 1, "?q=openssl": 1, "?q=sources.list": 1,
	} {
		var page operations.HostPackageAudit
		if raw := do(viewer, "GET", "/package-audit/items"+query, 200, &page); page.Total != want || len(page.Items) != want {
			t.Errorf("%s: %s", query, raw)
		}
	}
	do(viewer, "GET", "/package-audit/items?type=nope", 400, nil)
	if raw := do(viewer, "GET", "/security-scan", 200, nil); !strings.Contains(raw, "package_audit.security_updates_pending") {
		t.Errorf("security: %s", raw)
	}
}
