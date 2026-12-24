package operations

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/hostfacts/containers"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// seedContainers stores n containers with a secret in their command, the
// first one privileged, and as many images.
func seedContainers(t *testing.T, f *fixture, h *storage.Host, n int) {
	t.Helper()
	audit := &containers.Audit{Runtimes: []containers.Runtime{{Runtime: "docker", Status: "ok"}}, States: map[string]int{"running": n}, ContainersTotal: n, ImagesTotal: n}
	audit.Missing("why")
	var list []*storage.Container
	var images []*storage.ContainerImage
	for i := range n {
		c := &storage.Container{Runtime: "docker", ID: fmt.Sprintf("%064d", i), Name: fmt.Sprintf("web%03d", i), Image: "nginx", State: "running", Command: "serve --token=hunter2-containers"}
		c.Privileged = i == 0
		c.Mounts = make([]storage.ContainerMount, MaxContainerRows+3)
		list = append(list, c)
		images = append(images, &storage.ContainerImage{Runtime: "docker", ID: fmt.Sprintf("%064d", i), Tags: []string{fmt.Sprintf("app:%d", i)}, Containers: i % 2})
	}
	payload, err := json.Marshal(audit)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.Containers().Save(context.Background(), &storage.HostSnapshot{
		HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: 5, UpdatedAtUnix: 5, ContentHash: "h", Payload: payload,
	}, list, images, containers.Evaluate(audit.Runtimes, list)); err != nil {
		t.Fatal(err)
	}
}

func TestContainersMaskCommands(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	seedContainers(t, f, f.dbA, 2)
	list := func(c *Caller, query string) (*HostContainerList, string) {
		t.Helper()
		res, err := f.svc.ListHostContainers.Do(ctx, c, &ContainerListRequest{HostTarget: HostTarget{Host: f.dbA.ID}, Query: query})
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(res)
		return res, string(raw)
	}
	if res, raw := list(f.callers["operator"], "HUNTER2"); res.Total != 2 || !res.CommandsSearched || strings.Count(raw, "hunter2") != 2 {
		t.Errorf("operator: %s", raw)
	}
	for name, c := range map[string]*Caller{"viewer": f.callers["viewer"], "MCP without the flag": masking(f.callers["operator"])} {
		if res, raw := list(c, ""); res.Total != 2 || strings.Contains(raw, "serve") || res.Redaction != inventory.RedactAll || res.CommandsSearched {
			t.Errorf("%s: %s", name, raw)
		}
		if res, _ := list(c, "hunter2"); res.Total != 0 {
			t.Errorf("%s: the search matched %d masked commands", name, res.Total)
		}
	}
	if err := f.db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{ProjectID: "A", Mode: storage.InventoryModeMasked, UpdatedAtUnix: 1}); err != nil {
		t.Fatal(err)
	}
	if res, raw := list(f.callers["operator"], ""); strings.Contains(raw, "hunter2") || strings.Count(raw, "serve") != 2 || res.Redaction != inventory.RedactPolicy {
		t.Errorf("masked policy: %s", raw)
	}
}

func TestContainersViews(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	target := HostTarget{Host: f.dbA.ID}
	rest, mcp := *f.callers["operator"], *f.callers["operator"]
	rest.Origin, mcp.Origin = OriginREST, OriginMCP

	head, err := f.svc.GetHostContainers.Do(ctx, &rest, &HostContainersRequest{HostTarget: target})
	if err != nil || head.Collected || head.Findings == nil || head.Warnings == nil || head.Runtimes == nil || head.States == nil {
		t.Fatalf("never collected: %+v, %v", head, err)
	}
	seedContainers(t, f, f.dbA, 60)
	head, err = f.svc.GetHostContainers.Do(ctx, &rest, &HostContainersRequest{HostTarget: target})
	if err != nil || !head.Collected || head.CollectedAtUnix != 5 || head.ContainersTotal != 60 || head.Runtimes[0].Status != "ok" ||
		len(head.Findings) != 1 || !head.Incomplete || strings.Contains(head.Findings[0].Evidence, "hunter2") {
		t.Errorf("head = %+v, %v", head, err)
	}

	page, err := f.svc.ListHostContainers.Do(ctx, &rest, &ContainerListRequest{HostTarget: target})
	if err != nil || len(page.Containers) != 50 || page.Total != 60 || page.Cut != nil || len(page.Containers[0].Mounts) != MaxContainerRows+3 {
		t.Fatalf("page = %+v, %v", page, err)
	}
	if page, err = f.svc.ListHostContainers.Do(ctx, &rest, &ContainerListRequest{HostTarget: target, ListPage: ListPage{Cursor: page.NextCursor}}); err != nil || len(page.Containers) != 10 || page.NextCursor != "" {
		t.Errorf("page 2 = %+v, %v", page, err)
	}
	if page, err = f.svc.ListHostContainers.Do(ctx, &mcp, &ContainerListRequest{HostTarget: target, Flag: "privileged"}); err != nil || page.Total != 1 || page.Cut.Rows["containers.mounts"] != 3 {
		t.Errorf("MCP page = %+v, %v", page, err)
	}
	images, err := f.svc.ListHostContainerImages.Do(ctx, &rest, &ContainerImageListRequest{HostTarget: target, Use: "unused", ListPage: ListPage{Limit: "20"}})
	if err != nil || images.Total != 30 || len(images.Images) != 20 || images.NextCursor == "" {
		t.Errorf("images = %+v, %v", images, err)
	}

	for name, req := range map[string]ContainerListRequest{"runtime": {Runtime: "lxc"}, "cursor": {ListPage: ListPage{Cursor: "nope"}}} {
		req.HostTarget = target
		if _, err := f.svc.ListHostContainers.Do(ctx, &rest, &req); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("bad %s: %v", name, err)
		}
	}
	for name, req := range map[string]ContainerImageListRequest{"runtime": {Runtime: "lxc"}, "use": {Use: "some"}, "cursor": {ListPage: ListPage{Cursor: "nope"}}} {
		req.HostTarget = target
		if _, err := f.svc.ListHostContainerImages.Do(ctx, &rest, &req); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("images, bad %s: %v", name, err)
		}
	}
}
