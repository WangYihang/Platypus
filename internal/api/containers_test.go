package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// containersAgent answers the container collector's call: Docker with two
// containers and an image, and no other runtime.
func containersAgent(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
	if pc.GetPluginId() != SysContainersPluginID || pc.GetMethod() != "collect_containers" {
		return &v2pb.PluginCallResponse{Error: "plugin_not_installed"}
	}
	return &v2pb.PluginCallResponse{Payload: []byte(`{"done":true,"items":[
		{"item":"runtime","runtime":"docker","status":"ok","version":"29.1"},
		{"item":"container","runtime":"docker","id":"aa","name":"web","image":"nginx:1","image_id":"11","state":"running","command":"serve hunter2","privileged":true},
		{"item":"container","runtime":"docker","id":"bb","name":"job","image":"alpine","image_id":"22","state":"exited","command":"job"},
		{"item":"image","runtime":"docker","id":"11","tags":["nginx:1"],"digests":[],"size":5},
		{"item":"runtime","runtime":"podman","status":"stopped","message":"no answer"}]}`)}
}

func TestREST_Containers(t *testing.T) {
	_, db := hostsTestSetup(t)
	ctx := context.Background()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	viewer := seedUserForAPITest(t, db, "viewer", user.RoleViewer)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	if err := db.Projects().AddMember(ctx, proj.ID, viewer.ID, user.RoleViewer); err != nil {
		t.Fatal(err)
	}
	host := seedHostForSecurityTest(t, db, proj, "alpha")
	if _, err := db.ExecContext(ctx, `UPDATE hosts SET agent_id = ? WHERE id = ?`, "agent-a", host.ID); err != nil {
		t.Fatal(err)
	}
	r := hostsRouterWithHandler(t, db, NewHostsHandler(db).WithAgentLinks(fakePluginAgent(t, "agent-a", containersAgent)))
	base := "/api/v1/projects/" + proj.ID + "/hosts/" + host.ID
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

	do(viewer, "POST", "/containers/refresh", 403, nil)
	var refreshed operations.ContainersRefreshed
	if do(admin, "POST", "/containers/refresh", 200, &refreshed); refreshed.Containers != 2 || refreshed.Images != 1 || refreshed.Findings.High != 1 || !refreshed.Incomplete {
		t.Fatalf("refreshed = %+v", refreshed)
	}
	var head operations.HostContainers
	if do(viewer, "GET", "/containers", 200, &head); !head.Collected || head.States["exited"] != 1 || len(head.Findings) != 1 || head.Runtimes[1].Message != "no answer" {
		t.Fatalf("head = %+v", head)
	}
	for query, want := range map[string]int{
		"": 2, "?runtime=docker": 2, "?runtime=cri": 0, "?state=exited": 1, "?flagged=true": 1, "?flag=privileged": 1, "?q=nginx": 1, "?q=hunter2": 0,
	} {
		var page operations.HostContainerList
		if raw := do(viewer, "GET", "/containers/list"+query, 200, &page); page.Total != want || len(page.Containers) != want || strings.Contains(raw, "hunter2") {
			t.Errorf("%s: %s", query, raw)
		}
	}
	if raw := do(admin, "GET", "/containers/list?q=hunter2", 200, nil); !strings.Contains(raw, "serve hunter2") {
		t.Errorf("admin: %s", raw)
	}
	for query, want := range map[string]int{"": 1, "?use=used": 1, "?use=dangling": 0, "?q=nginx": 1, "?runtime=podman": 0} {
		var page operations.HostContainerImages
		if raw := do(viewer, "GET", "/containers/images"+query, 200, &page); page.Total != want {
			t.Errorf("images %s: %s", query, raw)
		}
	}
	for _, bad := range []string{"/list?runtime=nope", "/list?limit=ten", "/images?use=nope", "/images?cursor=nope"} {
		do(viewer, "GET", "/containers"+bad, 400, nil)
	}
	// The host's security results have the finding, without a scan.
	if raw := do(viewer, "GET", "/security-scan", 200, nil); !strings.Contains(raw, "containers.privileged") {
		t.Errorf("security: %s", raw)
	}
}
