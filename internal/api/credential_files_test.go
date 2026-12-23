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

// credentialFilesAgent answers the collector's call with two files, one of
// them open to everyone.
func credentialFilesAgent(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
	if pc.GetPluginId() != SysCredentialFilesPluginID || pc.GetMethod() != "collect_credential_files" {
		return &v2pb.PluginCallResponse{Error: "plugin_not_installed"}
	}
	return &v2pb.PluginCallResponse{Payload: []byte(`{"done":true,"items":[
		{"item":"file","kind":"cloud","user":"ann","path":"/home/ann/.aws/credentials","certain":true,"owner":"ann","uid":7,"gid":7,"mode":420,"size":9,"mtime_unix":5,"flags":["readable_by_everyone"]},
		{"item":"file","kind":"tls_key","user":"","path":"/etc/ssl/private/a.key","certain":true,"owner":"root","uid":0,"gid":0,"mode":384,"size":9,"mtime_unix":5,"flags":[]}]}`)}
}

// auditHost has a host whose agent answers with agent, and two users.
func auditHost(t *testing.T, agent func(*v2pb.PluginCallRequest) *v2pb.PluginCallResponse) (
	admin, viewer *user.User, do func(who *user.User, method, path string, want int, out any, body ...any) string,
) {
	t.Helper()
	_, db := hostsTestSetup(t)
	ctx := context.Background()
	admin = seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	viewer = seedUserForAPITest(t, db, "viewer", user.RoleViewer)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	if err := db.Projects().AddMember(ctx, proj.ID, viewer.ID, user.RoleViewer); err != nil {
		t.Fatal(err)
	}
	host := seedHostForSecurityTest(t, db, proj, "alpha")
	if _, err := db.ExecContext(ctx, `UPDATE hosts SET agent_id = ? WHERE id = ?`, "agent-a", host.ID); err != nil {
		t.Fatal(err)
	}
	r := hostsRouterWithHandler(t, db, NewHostsHandler(db).WithAgentLinks(fakePluginAgent(t, "agent-a", agent)))
	base := "/api/v1/projects/" + proj.ID + "/hosts/" + host.ID
	do = func(who *user.User, method, path string, want int, out any, body ...any) string {
		t.Helper()
		var send any
		if len(body) > 0 {
			send = body[0]
		}
		w := probeReqWithPath(r, method, base+path, mintSessionForTest(t, db, who), send)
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
	return admin, viewer, do
}

func TestREST_CredentialFiles(t *testing.T) {
	admin, viewer, do := auditHost(t, credentialFilesAgent)
	do(viewer, "POST", "/credential-files/refresh", 403, nil)
	var refreshed operations.AuditRefreshed
	if do(admin, "POST", "/credential-files/refresh", 200, &refreshed); refreshed.Items != 2 || refreshed.Findings.High != 1 {
		t.Fatalf("refreshed = %+v", refreshed)
	}
	var head operations.HostAudit
	if do(viewer, "GET", "/credential-files", 200, &head); !head.Collected || head.Types["cloud"] != 1 || len(head.Findings) != 1 {
		t.Fatalf("head = %+v", head)
	}
	for query, want := range map[string]int{
		"": 2, "?type=cloud": 1, "?type=cloud&type=tls_key": 2, "?user=ann": 1, "?flagged=true": 1, "?flag=readable_by_everyone": 1, "?q=SSL": 1, "?q=nope": 0,
	} {
		var page operations.HostCredentialFiles
		if raw := do(viewer, "GET", "/credential-files/files"+query, 200, &page); page.Total != want || len(page.Items) != want {
			t.Errorf("%s: %s", query, raw)
		}
	}
	for _, bad := range []string{"?type=nope", "?limit=ten", "?cursor=nope"} {
		do(viewer, "GET", "/credential-files/files"+bad, 400, nil)
	}
	// The host's security results have the finding, without a scan.
	if raw := do(viewer, "GET", "/security-scan", 200, nil); !strings.Contains(raw, "credential_files.readable_by_everyone") {
		t.Errorf("security: %s", raw)
	}
}

func TestMCP_CredentialFiles(t *testing.T) {
	m := setupMCPInventory(t, mcpserver.Options{AllowActions: true})
	tools := toolNames(t, m.connect(t, m.fixture.Token))
	for _, name := range []string{"get_host_credential_files", "list_host_credential_files", "refresh_host_credential_files"} {
		if tools[name] == nil {
			t.Errorf("%s is not offered", name)
		}
	}
}
