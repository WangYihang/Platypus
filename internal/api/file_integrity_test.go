package api

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/mcpserver"
	"github.com/WangYihang/Platypus/internal/operations"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// filesAgent has two watched files, whose content changes.
func filesAgent(sudoers, shadow *string) func(*v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
	item := func(path, text string, extra string) string {
		return fmt.Sprintf(`{"path":%q,"type":"file","sha256":"%x","size":%d,"mode":288,"uid":0,"gid":0,"mtime_unix":5%s}`, path, sha256.Sum256([]byte(text)), len(text), extra)
	}
	return func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		items := ""
		switch pc.GetPluginId() + " " + pc.GetMethod() {
		case inventory.FilesPluginID + " hash_files":
			items = item("/etc/sudoers", *sudoers, "") + "," + item("/etc/shadow", *shadow, `,"private":"password file"`)
		case inventory.FilesPluginID + " file_contents":
			var req struct{ Paths []string }
			if err := json.Unmarshal(pc.GetPayload(), &req); err != nil || len(req.Paths) != 1 || req.Paths[0] != "/etc/sudoers" {
				return &v2pb.PluginCallResponse{Error: "asked for " + string(pc.GetPayload())}
			}
			items = item("/etc/sudoers", *sudoers, `,"content":"`+base64.StdEncoding.EncodeToString([]byte(*sudoers))+`"`)
		default:
			return &v2pb.PluginCallResponse{Error: "plugin_not_installed"}
		}
		return &v2pb.PluginCallResponse{Payload: []byte(`{"done":true,"items":[` + items + `]}`)}
	}
}

func TestREST_FileIntegrity(t *testing.T) {
	t.Setenv(cryptobox.EnvVar, strings.Repeat("ab", 32))
	sudoers, shadow := "root ALL\n", "root:one\n"
	admin, viewer, do := auditHost(t, filesAgent(&sudoers, &shadow))
	const base = "/file-integrity"
	do(viewer, "POST", base+"/refresh", 403, nil)
	do(admin, "POST", base+"/refresh", 200, nil)
	sudoers, shadow = "root ALL\neve ALL\n", "root:two\n"
	var head operations.HostFileIntegrity
	do(admin, "POST", base+"/refresh", 200, &head)
	if head.Files != 2 || head.Open.High != 1 || head.Open.Medium != 1 || len(head.Warnings) != 1 {
		t.Fatalf("head = %+v", head)
	}

	var changes operations.FileChanges
	raw := do(viewer, "GET", base+"/changes?review=open", 200, &changes)
	if len(changes.Changes) != 2 || strings.Contains(raw, "eve ALL") || strings.Contains(raw, "sha256") {
		t.Fatalf("a viewer sees %s", raw)
	}
	raw = do(admin, "GET", base+"/changes?review=open", 200, &changes)
	if sum := fmt.Sprintf("%x", sha256.Sum256([]byte(shadow))); strings.Contains(raw, sum) || !strings.Contains(raw, "sha256") {
		t.Errorf("an admin sees %s", raw)
	}
	diff := func(path string) (string, *operations.FileDiff) {
		t.Helper()
		for _, v := range changes.Changes {
			if v.Path == path {
				var d operations.FileDiff
				do(viewer, "GET", base+"/changes/"+v.ID+"/diff", 403, nil)
				do(admin, "GET", base+"/changes/"+v.ID+"/diff?against=nope", 400, nil)
				do(admin, "GET", base+"/changes/"+v.ID+"/diff", 200, &d)
				return v.ID, &d
			}
		}
		t.Fatalf("no change of %s", path)
		return "", nil
	}
	id, d := diff("/etc/sudoers")
	if d.Reason != "" || len(d.Lines) != 2 || d.Lines[1].Op != "+" || d.Lines[1].Text != "eve ALL" {
		t.Errorf("diff = %+v", d)
	}
	if _, d := diff("/etc/shadow"); d.Reason != "private" || len(d.Lines) != 0 {
		t.Errorf("diff of shadow = %+v", d)
	}
	do(admin, "GET", base+"/changes/nope/diff", 404, nil)
	do(viewer, "GET", base+"/files?q=sud", 200, nil)
	for _, bad := range []string{"/changes?review=nope", "/changes?limit=ten", "/files?cursor=nope"} {
		do(admin, "GET", base+bad, 400, nil)
	}

	body := func(id string) map[string]any { return map[string]any{"ids": []string{id}, "note": "new admin"} }
	do(viewer, "POST", base+"/accept", 403, nil, body(id))
	do(admin, "POST", base+"/accept", 200, nil, body(id))
	do(admin, "POST", base+"/accept", 409, nil, body(id))
	do(admin, "POST", base+"/accept", 400, nil, map[string]any{})
	if raw := do(viewer, "GET", base+"/changes?review=accepted", 200, &changes); len(changes.Changes) != 1 || changes.Changes[0].Note != "new admin" {
		t.Errorf("accepted = %s", raw)
	}
}

func TestMCP_FileIntegrity(t *testing.T) {
	m := setupMCPInventory(t, mcpserver.Options{AllowActions: true})
	tools := toolNames(t, m.connect(t, m.fixture.Token))
	for _, name := range []string{"get_host_file_integrity", "list_file_changes", "refresh_host_file_integrity"} {
		if tools[name] == nil {
			t.Errorf("%s is not offered", name)
		}
	}
	for _, name := range []string{"diff_file_change", "accept_file_changes", "accept_file_group", "put_file_watch"} {
		if tools[name] != nil {
			t.Errorf("%s is offered", name)
		}
	}
}
