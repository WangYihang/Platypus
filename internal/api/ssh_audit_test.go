package api

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/mcpserver"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// sshAuditAgent answers the SSH collector's calls with one user holding
// n authorized keys.
func sshAuditAgent(n int) func(*v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
	return func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		var out any
		switch {
		case pc.GetPluginId() != SysSSHAuditPluginID:
			return &v2pb.PluginCallResponse{Error: "plugin_not_installed"}
		case pc.GetMethod() == "collect_ssh_config":
			out = json.RawMessage(`{"sshd":{"path":"/usr/sbin/sshd","installed":true,"config_present":true},` +
				`"settings":[{"keyword":"forcecommand","value":"run hunter2","file":"/etc/ssh/sshd_config","line":4,"match":[]}],` +
				`"effective":{"source":"sshd","settings":[{"keyword":"permitemptypasswords","value":"yes","origin":"sshd"},{"keyword":"passwordauthentication","value":"yes","origin":"sshd"}]},` +
				`"effective_root":{"source":"none"},"host_keys":[{"path":"/etc/ssh/k.pub","type":"ssh-ed25519","bits":256,"fingerprint":"SHA256:host"}]}`)
		default:
			items := []map[string]any{{"kind": "user", "user": "alice", "home": "/home/alice", "source": "passwd",
				"home_dir": map[string]any{"status": "missing"}, "ssh_dir": map[string]any{"status": "missing"}}}
			for i := range n {
				items = append(items, map[string]any{"kind": "authorized_key", "user": "alice", "file": "/home/alice/.ssh/authorized_keys",
					"line": i + 1, "key_type": "ssh-ed25519", "bits": 256, "fingerprint": fmt.Sprintf("SHA256:%d", i), "comment": "alice@laptop",
					"options": []map[string]any{{"name": "command", "value": "run hunter2", "known": true}}})
			}
			out = map[string]any{"items": items, "users_total": 1, "done": true, "errors": []string{}}
		}
		payload, _ := json.Marshal(out)
		return &v2pb.PluginCallResponse{Payload: payload}
	}
}

func TestREST_SSHAudit(t *testing.T) {
	_, db := hostsTestSetup(t)
	ctx := context.Background()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	viewer := seedUserForAPITest(t, db, "viewer", user.RoleViewer)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	if err := db.Projects().AddMember(ctx, proj.ID, viewer.ID, user.RoleViewer); err != nil {
		t.Fatal(err)
	}
	host := seedHostForSecurityTest(t, db, proj, "alpha")
	if _, err := db.ExecContext(ctx, `UPDATE hosts SET agent_id = ? WHERE id = ?`, "agent-ssh", host.ID); err != nil {
		t.Fatal(err)
	}
	h := NewHostsHandler(db).WithAgentLinks(fakePluginAgent(t, "agent-ssh", sshAuditAgent(60)))
	r := hostsRouterWithHandler(t, db, h)
	base := "/api/v1/projects/" + proj.ID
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
	hostPath := "/hosts/" + host.ID

	var audit operations.HostSSHAudit
	if do(viewer, "GET", hostPath+"/ssh-audit", 200, &audit); audit.Collected {
		t.Fatalf("before the first collection: %+v", audit)
	}
	do(viewer, "POST", hostPath+"/ssh-audit/refresh", 403, nil)
	var refreshed operations.SSHAuditRefreshed
	do(admin, "POST", hostPath+"/ssh-audit/refresh", 200, &refreshed)
	if refreshed.AuthorizedKeys != 60 || refreshed.Accounts != 1 || refreshed.HostKeys != 1 || refreshed.Findings.Critical != 1 {
		t.Fatalf("refreshed = %+v", refreshed)
	}
	audit = operations.HostSSHAudit{}
	raw := do(viewer, "GET", hostPath+"/ssh-audit", 200, &audit)
	if len(audit.Accounts) != 1 || len(audit.Findings) == 0 || audit.Findings[0].CheckID != "ssh_audit.permit_empty_passwords" || strings.Contains(raw, "hunter2") {
		t.Fatalf("viewer: %s", raw)
	}
	if raw = do(admin, "GET", hostPath+"/ssh-audit", 200, nil); !strings.Contains(raw, "hunter2") {
		t.Fatalf("admin: %s", raw)
	}

	// Paging (#518) of both key lists: 50 a page, 60 authorized and one
	// host key in all.
	for path, total := range map[string]int{hostPath + "/ssh-keys?": 61, "/inventory/ssh-keys/search?comment=laptop": 60} {
		var page operations.SSHKeySearchResult
		raw := do(viewer, "GET", path, 200, &page)
		if len(page.Keys) != 50 || page.NextCursor == "" || strings.Contains(raw, "hunter2") {
			t.Fatalf("%s: %d keys, next %q", path, len(page.Keys), page.NextCursor)
		}
		next := page.NextCursor
		page = operations.SSHKeySearchResult{}
		if do(viewer, "GET", path+"&cursor="+next, 200, &page); len(page.Keys) != total-50 || page.NextCursor != "" {
			t.Fatalf("%s page 2: %d keys, next %q", path, len(page.Keys), page.NextCursor)
		}
		do(viewer, "GET", path+"&cursor=nope", 400, nil)
		do(viewer, "GET", path+"&limit=ten", 400, nil)
		do(viewer, "GET", path+"&kind=nope", 400, nil)
	}
	var page operations.SSHKeySearchResult
	if do(viewer, "GET", "/inventory/ssh-keys/search?fingerprint=SHA256:host", 200, &page); len(page.Keys) != 1 || page.Keys[0].Hostname != "alpha" {
		t.Fatalf("host key search: %+v", page)
	}
	do(viewer, "GET", "/inventory/ssh-keys/search", 400, nil)

	// The finding is in the project's security findings.
	found, _, err := db.SecurityScans().ListFindings(ctx, proj.ID, storage.ListFindingsFilter{})
	if err != nil || len(found) == 0 || found[0].CheckID != "ssh_audit.permit_empty_passwords" {
		t.Fatalf("project findings: %v, %v", found, err)
	}
}

func TestMCP_SSHAudit(t *testing.T) {
	agent := func(req *v2pb.RpcRequest) *v2pb.RpcResponse {
		if pc := req.GetPluginCall(); pc != nil {
			return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_PluginCall{PluginCall: sshAuditAgent(3)(pc)}}
		}
		return echoAgent(req)
	}
	for _, allow := range []bool{false, true} {
		e := setupMCP(t, mcpserver.Options{AllowActions: true, AllowSecretValues: allow}, agent, nil)
		recordActivity(t, e.fixture.DB)
		cs := e.connect(t, e.fixture.Token)
		host := map[string]any{"host": e.fixture.HostID(t)}
		var done operations.SSHAuditRefreshed
		if res := call(t, cs, "refresh_host_ssh_audit", host, &done); res.IsError || done.AuthorizedKeys != 3 {
			t.Fatalf("refresh: %s", toolText(res))
		}
		for _, name := range []string{"get_host_ssh_audit", "list_host_ssh_keys", "search_ssh_keys"} {
			args := host
			if name == "search_ssh_keys" {
				args = map[string]any{"project": e.fixture.ProjectID, "comment": "laptop"}
			}
			res := call(t, cs, name, args, nil)
			if text := toolText(res); res.IsError || strings.Contains(text, "hunter2") != allow || strings.Contains(text, `"values_hidden_by_mcp":true`) == allow {
				t.Errorf("%s, secret values %v: %s", name, allow, text)
			}
		}
		activityRow(t, e.fixture.DB, "inventory.ssh.refresh", storage.OutcomeSuccess, `"authorized_keys":3`)
		activityRow(t, e.fixture.DB, "inventory.ssh.search", storage.OutcomeSuccess, `"comment":"laptop"`)
	}
}
