package storage_test

import (
	"context"
	"slices"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

func TestContainers(t *testing.T) {
	db := storagetest.OpenDB(t)
	ctx := context.Background()
	h := storagetest.SeedFleet(t, db, 1, 1).Hosts[0][0]
	project := "shop"
	containers := []*storage.Container{
		{Runtime: "docker", ID: "aaa", Name: "web", Image: "nginx:1", State: "running", Command: "nginx --TOKEN=x", ContainerDetails: storage.ContainerDetails{
			Privileged: true, Ports: []storage.ContainerPort{{HostPort: 80, ContainerPort: 80, Protocol: "tcp"}},
			Labels: []storage.ContainerLabel{{Name: "com.docker.compose.project", Value: &project}, {Name: "token"}},
			Flags:  []storage.ContainerFlag{{Flag: "privileged", Severity: "high"}, {Flag: "host_pid", Severity: "medium"}},
		}},
		{Runtime: "podman", ID: "bbb", Name: "job_1", Image: "alpine", State: "exited"},
		{Runtime: "cri", ID: "ccc", Name: "dns", Pod: "kube-system/core", Image: "coredns", State: "running"},
	}
	images := []*storage.ContainerImage{
		{Runtime: "docker", ID: "111", Tags: []string{"nginx:1", "nginx:latest"}, Size: 1 << 40, Containers: 1},
		{Runtime: "docker", ID: "222", Tags: []string{"old:1"}, Size: 5},
		{Runtime: "podman", ID: "333", Tags: []string{}, Digests: []string{"x@sha256:1"}},
	}
	save := func(hash string, containers []*storage.Container, images []*storage.ContainerImage) *storage.HostSnapshot {
		t.Helper()
		snap := &storage.HostSnapshot{HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: 5, UpdatedAtUnix: 5, Payload: []byte("{}"), ContentHash: hash}
		f := &storage.AuditFinding{Confidence: "high", SecurityFinding: storage.SecurityFinding{
			FindingID: "containers.privileged", CheckID: "containers.privileged", Category: "containers", Severity: "high", Title: "t", Evidence: "e"}}
		if err := db.Containers().Save(ctx, snap, containers, images, []*storage.AuditFinding{f}); err != nil {
			t.Fatal(err)
		}
		return snap
	}
	save("1", containers, images)

	list := func(f storage.ContainerFilter) (out []string) {
		t.Helper()
		f.HostID = h.ID
		for cursor := ""; ; {
			page, next, total, err := db.Containers().List(ctx, f, storage.PageOpts{Limit: 1, Cursor: cursor})
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range page {
				out = append(out, c.Name)
			}
			if next == "" {
				if total != len(out) {
					t.Errorf("%+v: total %d, %d rows", f, total, len(out))
				}
				return out
			}
			cursor = next
		}
	}
	for name, c := range map[string]struct {
		f    storage.ContainerFilter
		want []string
	}{
		"all":                  {storage.ContainerFilter{}, []string{"web", "job_1", "dns"}},
		"runtime":              {storage.ContainerFilter{Runtime: "podman"}, []string{"job_1"}},
		"state":                {storage.ContainerFilter{State: "running"}, []string{"web", "dns"}},
		"flagged":              {storage.ContainerFilter{Flagged: true}, []string{"web"}},
		"flag":                 {storage.ContainerFilter{Flag: "host_pid"}, []string{"web"}},
		"part of a flag":       {storage.ContainerFilter{Flag: "host"}, nil},
		"name":                 {storage.ContainerFilter{Query: "JOB_"}, []string{"job_1"}},
		"pod":                  {storage.ContainerFilter{Query: "kube-system"}, []string{"dns"}},
		"image":                {storage.ContainerFilter{Query: "nginx:"}, []string{"web"}},
		"id":                   {storage.ContainerFilter{Query: "bbb"}, []string{"job_1"}},
		"command not searched": {storage.ContainerFilter{Query: "token"}, nil},
		"command":              {storage.ContainerFilter{Query: "token", QueryCommands: true}, []string{"web"}},
	} {
		if got := list(c.f); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v; want %v", name, got, c.want)
		}
	}
	page, _, _, err := db.Containers().List(ctx, storage.ContainerFilter{HostID: h.ID}, storage.PageOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if c := page[0]; !c.Privileged || c.Ports[0].HostPort != 80 || *c.Labels[0].Value != "shop" || c.Labels[1].Value != nil || c.Flags[1].Severity != "medium" || c.Command != "nginx --TOKEN=x" {
		t.Errorf("container = %+v", c)
	}

	for name, c := range map[string]struct {
		f    storage.ContainerImageFilter
		want []string
	}{
		"all":      {storage.ContainerImageFilter{}, []string{"111", "222", "333"}},
		"used":     {storage.ContainerImageFilter{Use: storage.ImageUsed}, []string{"111"}},
		"unused":   {storage.ContainerImageFilter{Use: storage.ImageUnused}, []string{"222", "333"}},
		"dangling": {storage.ContainerImageFilter{Use: storage.ImageDangling}, []string{"333"}},
		"runtime":  {storage.ContainerImageFilter{Runtime: "docker"}, []string{"111", "222"}},
		"tag":      {storage.ContainerImageFilter{Query: "LATEST"}, []string{"111"}},
	} {
		c.f.HostID = h.ID
		got, _, total, err := db.Containers().Images(ctx, c.f, storage.PageOpts{})
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, i := range got {
			ids = append(ids, i.ID)
		}
		if !slices.Equal(ids, c.want) || total != len(c.want) {
			t.Errorf("images %s: %v; want %v", name, ids, c.want)
		}
		if name == "all" && (got[0].Size != 1<<40 || got[2].Seq != 2 || len(got[0].Tags) != 2) {
			t.Errorf("image = %+v", got[0])
		}
	}
	if _, _, _, err := db.Containers().List(ctx, storage.ContainerFilter{}, storage.PageOpts{}); err == nil {
		t.Error("a list without a host")
	}

	if found, err := db.Containers().Findings(ctx, h.ID); err != nil || len(found) != 1 {
		t.Errorf("%d findings, %v", len(found), err)
	}
	if u, err := db.InventoryUsage(ctx); err != nil || u.Containers != 3 || u.ContainerBytes == 0 || u.ContainerImages != 3 || u.ContainerImageBytes == 0 {
		t.Errorf("usage = %+v, %v", u, err)
	}
	if snap := save("1", nil, nil); !snap.Unchanged || len(list(storage.ContainerFilter{})) != 3 {
		t.Error("unchanged: rows rewritten")
	}
	if save("2", containers[:1], nil); len(list(storage.ContainerFilter{})) != 1 {
		t.Error("changed: rows kept")
	}
}

// The findings are among the project's while the policy collects the kind.
func TestContainersFindingsInSecurity(t *testing.T) {
	db := storagetest.OpenDB(t)
	ctx := context.Background()
	h := storagetest.SeedFleet(t, db, 1, 1).Hosts[0][0]
	f := &storage.AuditFinding{Confidence: "high", SecurityFinding: storage.SecurityFinding{
		FindingID: "containers.privileged", CheckID: "containers.privileged", Category: "containers", Severity: "high", Title: "t", Evidence: "e"}}
	if err := db.Containers().Save(ctx, &storage.HostSnapshot{HostID: h.ID, ProjectID: h.ProjectID, Payload: []byte("{}"), ContentHash: "1"}, nil, nil, []*storage.AuditFinding{f}); err != nil {
		t.Fatal(err)
	}
	for _, skip := range []bool{false, true} {
		if err := db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{ProjectID: h.ProjectID, UpdatedAtUnix: 1, Mode: storage.InventoryModeFull, Skip: map[string]bool{storage.InventoryKindContainers: skip}}); err != nil {
			t.Fatal(err)
		}
		found, _, err := db.SecurityScans().ListFindings(ctx, h.ProjectID, storage.ListFindingsFilter{})
		if err != nil || (len(found) == 1) == skip {
			t.Errorf("switched off %v: %d findings, %v", skip, len(found), err)
		}
	}
}
