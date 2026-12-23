package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/mcpserver"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func TestREST_Backups(t *testing.T) {
	t.Setenv(cryptobox.EnvVar, strings.Repeat("ab", 32))
	_, db := hostsTestSetup(t)
	ctx := context.Background()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	viewer := seedUserForAPITest(t, db, "viewer", user.RoleViewer)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	if err := db.Projects().AddMember(ctx, proj.ID, viewer.ID, user.RoleViewer); err != nil {
		t.Fatal(err)
	}
	host := seedHostForSecurityTest(t, db, proj, "alpha")
	if _, err := db.ExecContext(ctx, `UPDATE hosts SET agent_id = ?, approval_status = 'approved' WHERE id = ?`, "agent-a", host.ID); err != nil {
		t.Fatal(err)
	}
	made := time.Now().Unix() - 3600
	r := hostsRouterWithHandler(t, db, NewHostsHandler(db).WithAgentLinks(fakePluginAgent(t, "agent-a", func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		if pc.GetPluginId() != inventory.FilesPluginID || pc.GetMethod() != "newest_files" {
			return &v2pb.PluginCallResponse{Error: "plugin_not_installed"}
		}
		payload, _ := json.Marshal(map[string]any{"items": []any{map[string]any{
			"status": "ok", "matched": 1, "files": []any{map[string]any{"path": "/backup/a.gz", "size": 9, "mtime_unix": made}},
		}}})
		return &v2pb.PluginCallResponse{Payload: payload}
	})))
	do := func(who *user.User, method, path string, want int, out, body any) {
		t.Helper()
		w := probeReqWithPath(r, method, "/api/v1/projects/"+proj.ID+path, mintSessionForTest(t, db, who), body)
		if w.Code != want {
			t.Fatalf("%s %s: %d %s; want %d", method, path, w.Code, w.Body, want)
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	const checks = "/inventory/backup-checks"
	ofHost := "/hosts/" + host.ID + "/backups"
	body := map[string]any{"name": "Dump", "path": "/backup/*", "max_age_sec": 86400}
	do(viewer, "POST", checks, 403, nil, body)
	do(admin, "POST", checks, 400, nil, map[string]any{"name": "Dump", "path": "backup"})
	var check storage.BackupCheck
	do(admin, "POST", checks, 201, &check, body)

	do(viewer, "POST", ofHost+"/refresh", 403, nil, nil)
	var got operations.HostBackups
	if do(admin, "POST", ofHost+"/refresh", 200, &got, nil); len(got.Backups) != 1 || got.Backups[0].State != "good" || got.Backups[0].Result.NewestUnix != made {
		t.Errorf("refreshed = %+v", got)
	}
	if do(viewer, "GET", ofHost, 200, &got, nil); !got.Collected || len(got.Backups) != 1 {
		t.Errorf("host = %+v", got)
	}
	var files operations.BackupFiles
	if do(viewer, "GET", ofHost+"/"+check.ID, 200, &files, nil); len(files.Files) != 1 || files.Files[0].Size != 9 {
		t.Errorf("files = %+v", files)
	}
	var hosts operations.BackupCheckHosts
	if do(viewer, "GET", checks+"/"+check.ID+"/hosts?state=good", 200, &hosts, nil); len(hosts.Hosts) != 1 {
		t.Errorf("hosts = %+v", hosts)
	}
	var preview operations.BackupCheckPreview
	if do(viewer, "GET", "/inventory/backup-check-preview?tag=role", 200, &preview, nil); preview.HostsTotal != 0 {
		t.Errorf("preview = %+v", preview)
	}

	body["min_size"] = 100
	do(admin, "PUT", checks+"/"+check.ID, 200, &check, body)
	do(admin, "PUT", checks+"/nope", 404, nil, body)
	do(admin, "POST", ofHost+"/refresh", 200, &got, nil)
	var list operations.BackupChecks
	if do(viewer, "GET", checks, 200, &list, nil); len(list.Checks) != 1 || list.Checks[0].States["problem"] != 1 {
		t.Errorf("checks = %+v", list)
	}
	do(viewer, "DELETE", checks+"/"+check.ID, 403, nil, nil)
	do(admin, "DELETE", checks+"/"+check.ID, 204, nil, nil)
	do(viewer, "GET", checks+"/"+check.ID+"/hosts", 404, nil, nil)
}

func TestMCP_Backups(t *testing.T) {
	m := setupMCPInventory(t, mcpserver.Options{AllowActions: true})
	tools := toolNames(t, m.connect(t, m.fixture.Token))
	for _, name := range []string{"get_host_backups", "list_host_backups", "refresh_host_backups", "list_backup_checks", "list_backup_check_hosts"} {
		if tools[name] == nil {
			t.Errorf("%s is not offered", name)
		}
	}
}
