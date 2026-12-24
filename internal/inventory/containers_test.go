package inventory

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/hostfacts/containers"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func containerItem(id string, fields item) item {
	c := item{"item": "container", "runtime": "docker", "id": id, "name": "c" + id, "image": "nginx:1", "image_id": "i1", "state": "running",
		"command": "run --token=hunter2", "ports": []item{{"host_ip": "", "host_port": 80, "container_port": 80, "protocol": "tcp"}}}
	for k, v := range fields {
		c[k] = v
	}
	return c
}

// containersAgent serves pages in order; a nil page fails.
func containersAgent(pages ...item) func(*v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
	n := 0
	return func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		if pc.GetPluginId() != ContainersPluginID || pc.GetMethod() != containersMethod || n >= len(pages) || pages[n] == nil {
			return &v2pb.PluginCallResponse{Error: "plugin timed out"}
		}
		n++
		page := item{"next_cursor": fmt.Sprint(n), "done": n == len(pages)}
		for k, v := range pages[n-1] {
			page[k] = v
		}
		return pluginResp(page)
	}
}

func TestCollectContainers(t *testing.T) {
	ctx := context.Background()
	db, host := newInventoryTestDB(t)
	host.AgentID = "agent-containers"
	collect := func(limits containersLimits, pages ...item) (*containers.Audit, error) {
		t.Helper()
		return collectContainers(ctx, fakePluginAgent(t, host.AgentID, containersAgent(pages...)), db, host, limits)
	}
	audit, err := collect(defaultContainersLimits,
		item{"items": []item{
			{"item": "runtime", "runtime": "docker", "status": "ok", "version": "29", "open_api": []string{"http://0.0.0.0:2375"}},
			containerItem("1", item{"state": "exited"}),
		}},
		item{"items": []item{
			containerItem("2", item{"privileged": true}),
			{"item": "warning", "code": "not_collected", "path": "docker 3", "message": "not inspected: too long"},
			{"item": "image", "runtime": "docker", "id": "i1", "tags": []string{"nginx:1"}, "digests": []string{}, "size": 7},
			{"item": "runtime", "runtime": "podman", "status": "ok", "message": "only its own"},
			{"item": "runtime", "runtime": "cri", "status": "denied", "message": "permission denied"},
			{"item": "runtime", "runtime": "lxc", "status": "missing", "message": "no lxc command"},
		}})
	if err != nil {
		t.Fatal(err)
	}
	// A runtime that is not there is no gap, one that refuses is.
	if audit.ContainersTotal != 2 || audit.ImagesTotal != 1 || audit.States["running"] != 1 || len(audit.Runtimes) != 4 || !audit.Incomplete ||
		!slices.Equal(audit.IncompleteReasons, []string{"the containers and images of podman: only its own", "the containers and images of cri: permission denied"}) {
		t.Fatalf("audit = %+v", audit)
	}
	if w := containersStatusWarnings(audit); len(w) != 3 || w[2] != "docker 3: not inspected: too long" {
		t.Errorf("status = %q", w)
	}
	list, _, _, err := db.Containers().List(ctx, storage.ContainerFilter{HostID: host.ID}, storage.PageOpts{})
	if err != nil || len(list) != 2 || list[0].ID != "2" || !list[0].Privileged || list[0].Ports[0].HostPort != 80 || list[0].Command != "run --token=hunter2" || len(list[0].Flags) != 1 {
		t.Fatalf("containers = %+v, %v", list, err)
	}
	images, _, _, err := db.Containers().Images(ctx, storage.ContainerImageFilter{HostID: host.ID}, storage.PageOpts{})
	if err != nil || len(images) != 1 || images[0].Containers != 2 || images[0].Size != 7 {
		t.Fatalf("images = %+v, %v", images, err)
	}
	findings, err := db.Containers().Findings(ctx, host.ID)
	if err != nil || len(findings) != 2 || findings[0].CheckID != "containers.docker_api_without_tls" || strings.Contains(findings[1].Evidence, "hunter2") {
		t.Fatalf("findings = %+v, %v", findings, err)
	}

	// A call that fails keeps all of it.
	if _, err := collect(defaultContainersLimits, item{"items": []item{containerItem("9", nil)}}, nil); err == nil {
		t.Error("a failed call: no error")
	}
	if _, _, total, err := db.Containers().List(ctx, storage.ContainerFilter{HostID: host.ID}, storage.PageOpts{}); err != nil || total != 2 {
		t.Errorf("after a failure: %d, %v", total, err)
	}

	// Every limit keeps what there is and says what is missing.
	page := item{"items": []item{
		containerItem("1", nil), containerItem("2", nil), {"item": "image", "runtime": "docker", "id": "i1"}, {"item": "image", "runtime": "docker", "id": "i2"}, {"item": "pod"},
	}}
	audit, err = collect(containersLimits{gatherLimits{warnings: 1, bytes: 1 << 20, pages: 1, budget: defaultGatherLimits.budget}, 1, 1}, page, page)
	want := []string{
		"stopped after 1 pages: the containers and images that come after docker image i1 are missing",
		"1 containers left out, over 1 on the host", "1 images left out, over 1 on the host",
		"the collector returned pod items, which this server does not know",
	}
	if err != nil || audit.ContainersTotal != 1 || audit.ImagesTotal != 1 || !slices.Equal(audit.IncompleteReasons, want) {
		t.Errorf("limits: %+v, %v", audit, err)
	}
}
