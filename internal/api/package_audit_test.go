package api

import (
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/hostfacts/packageaudit"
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

// The result of a check of the files outlives collections and failed checks,
// and only a clean check ends its finding.
func TestREST_PackageFiles(t *testing.T) {
	answer := &v2pb.PluginCallResponse{}
	admin, viewer, do := auditHost(t, func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		if pc.GetMethod() == "changed_files" {
			if pc.GetTimeoutMs() < 260_000 {
				t.Errorf("the check has %d ms; the plugin takes up to 4 minutes", pc.GetTimeoutMs())
			}
			return answer
		}
		return packageAuditAgent(pc)
	})
	const check, refresh = "/package-audit/check-files", "/package-audit/refresh"
	says := func(json string) { answer = &v2pb.PluginCallResponse{Payload: []byte(json)} }
	// stored is the number of changed files, of all items and of findings.
	stored := func(when string, files, items, findings int) {
		t.Helper()
		var head operations.HostAudit
		do(viewer, "GET", "/package-audit", 200, &head)
		var page operations.HostPackageAudit
		do(viewer, "GET", "/package-audit/items?flag=files_changed&type=changed_file", 200, &page)
		if page.Total != files || head.Types["changed_file"] != files || head.ItemsTotal != items || len(head.Findings) != findings {
			t.Errorf("%s: %d files, head %+v", when, page.Total, head)
		}
	}
	says(`{"manager":"apt","files":["/usr/bin/tar","/usr/lib/x.so"],"files_total":2,"not_read":1}`)
	do(viewer, "POST", check, 403, nil)
	if raw := do(admin, "POST", check, 409, nil); !strings.Contains(raw, "not collected yet") {
		t.Errorf("before the first collection: %s", raw)
	}
	do(admin, "POST", refresh, 200, nil)
	stored("collected", 0, 6, 3)

	var result packageaudit.FileCheck
	if do(admin, "POST", check, 200, &result); result.ChangedTotal != 2 || result.NotRead != 1 || result.CheckedUnix == 0 {
		t.Errorf("check = %+v", result)
	}
	stored("checked", 2, 9, 4)
	do(admin, "POST", refresh, 200, nil)
	stored("collected again", 2, 9, 4)
	if raw := do(viewer, "GET", "/security-scan", 200, nil); !strings.Contains(raw, "package_audit.files_changed") || !strings.Contains(raw, "/usr/lib/x.so") {
		t.Errorf("security: %s", raw)
	}

	says(`{"manager":"apt","unknown":"the check took too long","files":[],"files_total":0}`)
	if raw := do(admin, "POST", check, 502, nil); !strings.Contains(raw, "took too long") {
		t.Errorf("out of time: %s", raw)
	}
	answer = &v2pb.PluginCallResponse{Error: "method_not_declared: changed_files"}
	if raw := do(admin, "POST", check, 409, nil); !strings.Contains(raw, "1.2.0") {
		t.Errorf("old plugin: %s", raw)
	}
	stored("failed checks", 2, 9, 4)

	says(`{"manager":"apt","files":[],"files_total":0}`)
	do(admin, "POST", check, 200, nil)
	stored("clean", 0, 7, 3)
}
