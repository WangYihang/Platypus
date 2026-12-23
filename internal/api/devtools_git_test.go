package api

import (
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/mcpserver"
	"github.com/WangYihang/Platypus/internal/operations"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// devtoolsGitAgent answers both collectors.
func devtoolsGitAgent(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
	switch pc.GetPluginId() + " " + pc.GetMethod() {
	case SysDevtoolsPluginID + " collect_devtools":
		return &v2pb.PluginCallResponse{Payload: []byte(`{"done":true,"items":[
			{"item":"tool","tool":"python","version":"3.12.3","path":"/usr/bin/python3.12","source":"package","package":"python3.12-minimal","user":"","default":true},
			{"item":"tool","tool":"python","version":"3.13.0","path":"/home/ann/.pyenv/versions/3.13.0","source":"pyenv","user":"ann","default":true},
			{"item":"tool","tool":"kubectl","version":"","path":"/usr/local/bin/kubectl","source":"program","user":"","default":true}]}`)}
	case SysGitReposPluginID + " collect_git_repos":
		return &v2pb.PluginCallResponse{Payload: []byte(`{"done":true,"items":[
			{"item":"repository","type":"normal","path":"/home/ann/shop","user":"ann","owner":"ann","branch":"main","remotes":[{"name":"origin","url":"https://example.com/shop.git","credential":true}],"flags":["hooks"]},
			{"item":"repository","type":"bare","path":"/srv/git/shop.git","user":"","owner":"git","branch":"main","remotes":[],"flags":[]}]}`)}
	}
	return &v2pb.PluginCallResponse{Error: "plugin_not_installed"}
}

func TestREST_DeveloperToolsAndGitRepositories(t *testing.T) {
	admin, viewer, do := auditHost(t, devtoolsGitAgent)
	for _, c := range []struct {
		path        string
		items, high int
		typ         string
		queries     map[string]int
	}{
		{"/developer-tools", 3, 0, "python", map[string]int{"": 3, "?type=python": 2, "?type=python&type=kubectl": 3, "?user=ann": 1, "?q=PYENV": 1, "?q=python%203.13": 1}},
		{"/git-repositories", 2, 1, "bare", map[string]int{"": 2, "?type=bare": 1, "?flagged=true": 1, "?flag=credential_in_config": 1, "?flag=hooks": 0, "?q=srv": 1, "?q=main": 2, "?q=example.com": 1}},
	} {
		do(viewer, "POST", c.path+"/refresh", 403, nil)
		var refreshed operations.AuditRefreshed
		if do(admin, "POST", c.path+"/refresh", 200, &refreshed); refreshed.Items != c.items || refreshed.Findings.High != c.high {
			t.Fatalf("%s: refreshed = %+v", c.path, refreshed)
		}
		var head operations.HostAudit
		if do(viewer, "GET", c.path, 200, &head); !head.Collected || head.Types[c.typ] == 0 || len(head.Findings) != c.high {
			t.Fatalf("%s: head = %+v", c.path, head)
		}
		for query, want := range c.queries {
			var page operations.AuditItems[map[string]any]
			if raw := do(viewer, "GET", c.path+"/items"+query, 200, &page); page.Total != want || len(page.Items) != want {
				t.Errorf("%s%s: %s", c.path, query, raw)
			}
		}
		for _, bad := range []string{"?type=nope", "?limit=ten", "?cursor=nope"} {
			do(viewer, "GET", c.path+"/items"+bad, 400, nil)
		}
	}
	// The host's security results have the finding, without a scan.
	if raw := do(viewer, "GET", "/security-scan", 200, nil); !strings.Contains(raw, "git_repositories.credential_in_config") {
		t.Errorf("security: %s", raw)
	}
}

func TestMCP_DeveloperToolsAndGitRepositories(t *testing.T) {
	m := setupMCPInventory(t, mcpserver.Options{AllowActions: true})
	tools := toolNames(t, m.connect(t, m.fixture.Token))
	for _, kind := range []string{"developer_tools", "git_repositories"} {
		for _, verb := range []string{"get", "list", "refresh"} {
			if tools[verb+"_host_"+kind] == nil {
				t.Errorf("%s_host_%s is not offered", verb, kind)
			}
		}
	}
}
