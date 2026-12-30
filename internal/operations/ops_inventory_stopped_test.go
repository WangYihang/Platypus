package operations

import (
	"context"
	"slices"
	"testing"

	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// What a host gave before it was set to look only stays, and whatever shows it
// says that it is no longer updated.
func TestStoppedInventory(t *testing.T) {
	f := newFixture(t)
	ctx, viewer := context.Background(), f.callers["viewer"]
	at := f.svc.now().Unix() - 60
	for _, h := range []*storage.Host{f.hostA, f.dbA} {
		f.saveEnv(t, h, at, inventory.Snapshot{Processes: []inventory.EnvProcess{proc(1, "nginx", "nginx", map[string]string{"A": "1"})}})
		for kind, at := range map[string]int64{storage.InventoryKindEnv: at, storage.InventoryKindFileIntegrity: at + 5, storage.InventoryKindSSHAudit: at + 9} {
			if err := f.db.InventoryStatuses().Record(ctx, h.ID, "A", kind, storage.InventoryTriggerConnect, at, "", nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	stopped := func(kinds ...string) []StoppedInventoryHost {
		t.Helper()
		res, err := f.svc.ListStoppedInventory.Do(ctx, viewer, &StoppedInventoryRequest{Project: "A", Kinds: kinds})
		if err != nil {
			t.Fatal(err)
		}
		return res.Hosts
	}
	if got := stopped(); len(got) != 0 {
		t.Fatalf("before %+v", got)
	}
	setLookOnly(t, f.db, f.hostA.AgentID)
	host := func(at int64) []StoppedInventoryHost {
		return []StoppedInventoryHost{{HostID: f.hostA.ID, Hostname: f.hostA.Hostname, CollectedAtUnix: at}}
	}
	if got := stopped(storage.InventoryKindEnv); !slices.Equal(got, host(at)) {
		t.Errorf("environment %+v", got)
	}
	if got := stopped(); !slices.Equal(got, host(at+5)) {
		t.Errorf("all %+v", got)
	}
	if got := stopped(storage.InventoryKindSSHAudit); len(got) != 0 {
		t.Errorf("SSH, which it still provides: %+v", got)
	}
	if _, err := f.svc.ListStoppedInventory.Do(ctx, viewer, &StoppedInventoryRequest{Project: "A", Kinds: []string{"x"}}); err == nil {
		t.Error("took any kind")
	}

	for _, h := range f.compare(t, "viewer", "environment").Hosts {
		if h.NotUpdated != (h.HostID == f.hostA.ID) {
			t.Errorf("compared %+v", h)
		}
	}
	res, err := f.svc.GetInventoryStatus.Do(ctx, viewer, &InventoryStatusRequest{HostTarget{Host: f.hostA.ID}})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range res.Kinds {
		if gone := k.Kind == storage.InventoryKindEnv || k.Kind == storage.InventoryKindHistory || k.Kind == storage.InventoryKindFileIntegrity; k.LookOnly != gone || gone && k.NextRunUnix != 0 {
			t.Errorf("status %+v", k)
		}
	}
	report, err := f.svc.HostReportContents.Do(ctx, viewer, &HostReportContentsRequest{HostTarget: HostTarget{Host: f.hostA.ID}})
	if err != nil {
		t.Fatal(err)
	}
	const old = "This data is no longer updated, as the host is look only."
	for _, sec := range report.Sections {
		if want := sec.Section == "environment" || sec.Section == "processes"; slices.Contains(sec.Notes, old) != want {
			t.Errorf("%s: %q", sec.Section, sec.Notes)
		}
	}
}
