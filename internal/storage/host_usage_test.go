package storage_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func usageAt(at time.Time, cpu float64) storage.HostUsage {
	u := storage.HostUsage{At: at}
	u.Values[storage.UsageCPU] = &storage.UsageValue{Avg: cpu, Max: cpu + 1}
	return u
}

func TestHostUsage_InsertListSpansDelete(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	proj := seedProject(t, db, "prod", "Production", seedUser(t, db, "admin", user.RoleAdmin))
	a, b := seedHostForInventoryTest(t, db, proj, "alpha"), seedHostForInventoryTest(t, db, proj, "beta")
	start := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	repo := db.HostUsage()

	full := usageAt(start, 12.5)
	full.Values[storage.UsageLoad] = &storage.UsageValue{Avg: 0.25, Max: 400.75}
	full.Values[storage.UsageReceive] = &storage.UsageValue{Avg: 1e12, Max: 2e12}
	full.Disks = map[string]float64{"/": 81.3, `C:\`: 0}
	full.Values[storage.UsageMemoryPressure] = &storage.UsageValue{Avg: 0.1, Max: 100}
	full.Services = []storage.ServiceUsage{{Name: "db.service", CPU: 31.2, Memory: 5}, {Name: "9d3a540648b0", Container: true, Memory: 0.1}}
	gap := usageAt(start.Add(5*time.Minute), 0)
	rows := []storage.UsageRow{{HostID: a.ID, HostUsage: full}, {HostID: a.ID, HostUsage: gap}, {HostID: b.ID, HostUsage: full}}
	for range 2 { // the second time changes nothing
		if err := repo.Insert(ctx, storage.UsageMinutes, rows); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.Insert(ctx, storage.UsageMinutes, []storage.UsageRow{{HostID: a.ID, HostUsage: usageAt(start, 99)}}); err != nil {
		t.Fatal(err)
	}
	list := func(table storage.UsageTable, until time.Duration) []storage.HostUsage {
		t.Helper()
		out, err := repo.List(ctx, table, a.ID, start, start.Add(until))
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	// Zero is a value, what was not reported is absent, and a minute
	// without a row is no row.
	if got := list(storage.UsageMinutes, time.Hour); !reflect.DeepEqual(got, []storage.HostUsage{full, gap}) {
		t.Fatalf("minutes = %+v", got)
	}
	if got := list(storage.UsageMinutes, 5*time.Minute); len(got) != 1 {
		t.Fatalf("until is not exclusive: %+v", got)
	}
	if got := list(storage.UsageHours, time.Hour); got != nil {
		t.Fatalf("hours = %+v", got)
	}

	if err := repo.Insert(ctx, storage.UsageHours, []storage.UsageRow{{HostID: a.ID, HostUsage: full}}); err != nil {
		t.Fatal(err)
	}
	spans, err := repo.Spans(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]storage.UsageSpan{}
	for _, s := range spans {
		got[s.HostID] = s
	}
	if want := map[string]storage.UsageSpan{
		a.ID: {HostID: a.ID, FirstMinute: start, LastMinute: gap.At, LastHour: start},
		b.ID: {HostID: b.ID, FirstMinute: start, LastMinute: start},
	}; !reflect.DeepEqual(got, want) {
		t.Fatalf("spans = %+v", got)
	}

	if got, err := repo.Latest(ctx, []string{a.ID, b.ID, "none"}, start.Add(time.Minute)); err != nil || !reflect.DeepEqual(got, map[string]storage.HostUsage{a.ID: gap}) {
		t.Fatalf("latest = %+v, %v", got, err)
	}

	if n, err := repo.DeleteBefore(ctx, storage.UsageMinutes, []string{a.ID}, gap.At); err != nil || n != 1 {
		t.Fatalf("deleted %d, %v", n, err)
	}
	if got := list(storage.UsageMinutes, time.Hour); len(got) != 1 || !got[0].At.Equal(gap.At) {
		t.Fatalf("after delete: %+v", got)
	}
	// Deleting a host deletes its usage.
	if _, err := db.ExecContext(ctx, `DELETE FROM hosts WHERE id = ?`, a.ID); err != nil {
		t.Fatal(err)
	}
	if got := list(storage.UsageMinutes, time.Hour); got != nil {
		t.Fatalf("usage outlived its host: %+v", got)
	}
}

func TestCondenseUsage(t *testing.T) {
	start := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	first, second := usageAt(start, 10), usageAt(start.Add(time.Minute), 20)
	first.Disks, second.Disks = map[string]float64{"/": 50}, map[string]float64{"/": 40, "/data": 7}
	first.Values[storage.UsageSwap] = &storage.UsageValue{Avg: 3, Max: 4}
	db, web := storage.ServiceUsage{Name: "db", CPU: 5, Memory: 50}, storage.ServiceUsage{Name: "web", CPU: 9}
	first.Services = []storage.ServiceUsage{db}
	second.Services = []storage.ServiceUsage{web, {Name: "db", CPU: 70, Memory: 40}}
	late := usageAt(start.Add(3*time.Hour), 5)

	got := storage.CondenseUsage([]storage.HostUsage{first, second, late}, time.Hour)
	want := usageAt(start, 15)
	want.Values[storage.UsageCPU].Max = 21
	want.Values[storage.UsageSwap] = &storage.UsageValue{Avg: 3, Max: 4} // a mean of what was reported
	want.Disks = map[string]float64{"/": 50, "/data": 7}
	want.Services = []storage.ServiceUsage{{Name: "db", CPU: 70, Memory: 50}, web}
	if !reflect.DeepEqual(got, []storage.HostUsage{want, late}) {
		t.Fatalf("got %+v", got)
	}
	if first.Values[storage.UsageCPU].Avg != 10 || len(first.Disks) != 1 || first.Services[0] != db {
		t.Fatalf("the rows given were changed: %+v", first)
	}
}

func TestHosts_AgentLookups(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	proj := seedProject(t, db, "prod", "Production", seedUser(t, db, "admin", user.RoleAdmin))
	h := seedHostForInventoryTest(t, db, proj, "alpha")
	if _, err := db.ExecContext(ctx, `UPDATE hosts SET agent_id = 'ag-1' WHERE id = ?`, h.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := db.Hosts().IDsByAgent(ctx, []string{"ag-1", "ag-none"}); err != nil || !reflect.DeepEqual(got, map[string]string{"ag-1": h.ID}) {
		t.Fatalf("IDsByAgent = %v, %v", got, err)
	}
	if got, err := db.Hosts().AgentsByID(ctx, []string{h.ID, "none"}); err != nil || !reflect.DeepEqual(got, map[string]string{h.ID: "ag-1"}) {
		t.Fatalf("AgentsByID = %v, %v", got, err)
	}
	if got, err := db.Hosts().AgentsByID(ctx, nil); err != nil || len(got) != 0 {
		t.Fatalf("no hosts: %v, %v", got, err)
	}
}
