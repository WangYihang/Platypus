package operations

import (
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
)

func TestMetricsStep(t *testing.T) {
	const day = 24 * time.Hour
	for _, tc := range []struct {
		window, shortest time.Duration
		points           int
		want             time.Duration
	}{
		{time.Hour, time.Minute, 500, time.Minute},
		{time.Hour, 5 * time.Minute, 500, 5 * time.Minute},
		{day, time.Minute, 500, 5 * time.Minute},
		{7 * day, time.Hour, 500, time.Hour},
		{30 * day, time.Hour, 500, 2 * time.Hour},
		{90 * day, time.Hour, 500, 6 * time.Hour},
		{3650 * day, time.Hour, 500, 8 * day},
		{day, time.Hour, 1, 2 * day},
	} {
		got := metricsStep(tc.window, tc.shortest, tc.points)
		if got != tc.want {
			t.Errorf("metricsStep(%s, %s, %d) = %s, want %s", tc.window, tc.shortest, tc.points, got, tc.want)
		}
	}
}

func TestHosts_CurrentUsage(t *testing.T) {
	f := newFixture(t)
	put := func(host *storage.Host, ago time.Duration) {
		t.Helper()
		u := storage.HostUsage{At: time.Now().Add(-ago), Disks: map[string]float64{"/": 50, "/data": 91, "/a": 91}}
		u.Values[storage.UsageCPU] = &storage.UsageValue{Avg: 0, Max: 40}
		if err := f.db.HostUsage().Insert(t.Context(), storage.UsageMinutes, []storage.UsageRow{{HostID: host.ID, HostUsage: u}}); err != nil {
			t.Fatal(err)
		}
	}
	put(f.hostA, time.Minute)
	put(f.dbA, time.Hour) // recording stopped
	res, err := f.svc.ListHosts.Do(t.Context(), f.callers["viewer"], &ListHostsRequest{Project: "A"})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range res.Hosts {
		u := h.Usage
		if h.ID == f.dbA.ID && u != nil {
			t.Errorf("old usage shown: %+v", u)
		}
		if h.ID == f.hostA.ID && (u == nil || u.CPU == nil || *u.CPU != 0 || u.Memory != nil || *u.Disk != 91 || u.Mount != "/a") {
			t.Errorf("usage = %+v", u)
		}
	}
}

func TestHostMetrics(t *testing.T) {
	f := newFixture(t)
	now := time.Date(2026, 5, 10, 12, 0, 30, 0, time.UTC)
	f.svc.now = func() time.Time { return now }
	host := f.hostA
	put := func(table storage.UsageTable, at time.Time, cpu float64) {
		t.Helper()
		u := storage.HostUsage{At: at, Disks: map[string]float64{"/": 50}}
		u.Values[storage.UsageCPU] = &storage.UsageValue{Avg: cpu, Max: cpu}
		if err := f.db.HostUsage().Insert(t.Context(), table, []storage.UsageRow{{HostID: host.ID, HostUsage: u}}); err != nil {
			t.Fatal(err)
		}
	}
	minute := now.Truncate(time.Minute)
	put(storage.UsageMinutes, minute.Add(-10*time.Minute), 0)
	put(storage.UsageMinutes, minute.Add(-3*time.Minute), 30)
	put(storage.UsageMinutes, minute.Add(-30*time.Hour), 70)
	put(storage.UsageHours, now.Truncate(time.Hour).AddDate(0, 0, -60), 90)
	get := func(since, until time.Duration) *HostMetrics {
		t.Helper()
		req := &HostMetricsRequest{HostTarget: HostTarget{Project: "A", HostID: host.ID}, Since: now.Add(-since).Unix(), Until: now.Add(-until).Unix()}
		out, err := f.svc.HostMetrics.Do(t.Context(), f.callers["viewer"], req)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}

	// An hour of minutes: zero is a value, what was not measured is
	// absent, and the gap has no points.
	hour := get(time.Hour, 0)
	if hour.StepSeconds != 60 || len(hour.Points) != 2 || !hour.Recording || hour.Supported {
		t.Fatalf("hour = %+v", hour)
	}
	if p := hour.Points[0]; p.CPU == nil || p.CPU.Max != 0 || p.Memory != nil || p.Disks["/"] != 50 || p.At != minute.Add(-10*time.Minute).Unix() {
		t.Fatalf("point = %+v", p)
	}
	if two := get(48*time.Hour, 0); two.StepSeconds != 600 || len(two.Points) != 2 {
		t.Fatalf("two days = %+v", two)
	}
	// Ninety days come from the hours, in steps.
	if long := get(90*24*time.Hour, 0); long.StepSeconds != 6*3600 || len(long.Points) != 1 || long.Points[0].CPU.Avg != 90 {
		t.Fatalf("90 days = %+v", long)
	}

	if err := f.db.InventoryPolicies().Put(t.Context(), &storage.InventoryPolicy{
		ProjectID: "A", Mode: storage.InventoryModeFull, Skip: map[string]bool{storage.PolicyKindMetrics: true},
	}); err != nil {
		t.Fatal(err)
	}
	if off := get(time.Hour, 0); off.Recording || len(off.Points) != 2 {
		t.Fatalf("switched off: %+v", off)
	}
	for _, r := range []*HostMetricsRequest{{Since: now.Unix(), Until: now.Add(-time.Hour).Unix()}, {Since: -5}} {
		r.HostTarget = HostTarget{Project: "A", HostID: host.ID}
		if _, err := f.svc.HostMetrics.Do(t.Context(), f.callers["viewer"], r); KindOf(err) != apierror.CodeInvalidArgument {
			t.Fatalf("%+v: %v", r, err)
		}
	}
}
