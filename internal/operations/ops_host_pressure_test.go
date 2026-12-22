package operations

import (
	"reflect"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

func TestHostMetrics_Pressure(t *testing.T) {
	f := newFixture(t)
	now := time.Date(2026, 5, 10, 12, 0, 30, 0, time.UTC)
	f.svc.now = func() time.Time { return now }
	host := f.hostA
	u := storage.HostUsage{At: now.Add(-10 * time.Minute).Truncate(time.Minute)}
	u.Values[storage.UsageMemoryPressure] = &storage.UsageValue{Avg: 25, Max: 60}
	for i := range 12 {
		u.Services = append(u.Services, storage.ServiceUsage{Name: string(rune('a' + i)), CPU: float64(i)})
	}
	u.Services = append(u.Services, storage.ServiceUsage{Name: "9d3a540648b0", Container: true, Memory: 50})
	if err := f.db.HostUsage().Insert(t.Context(), storage.UsageMinutes, []storage.UsageRow{{HostID: host.ID, HostUsage: u}}); err != nil {
		t.Fatal(err)
	}
	known := storage.OomKill{HostID: host.ID, ID: "1", At: now.Add(-time.Minute), Process: "perl", PID: 8, MemoryBytes: 4096, Service: "db.service", ServiceLimit: true}
	if err := f.db.OomKills().Insert(t.Context(), []storage.OomKill{
		known, {HostID: host.ID, ID: "2", At: now.Add(-2 * time.Minute), Kills: 3}, {HostID: host.ID, ID: "3", At: now.Add(-2 * time.Hour)},
	}); err != nil {
		t.Fatal(err)
	}
	res, err := f.svc.HostMetrics.Do(t.Context(), f.callers["viewer"], &HostMetricsRequest{HostTarget: HostTarget{Project: "A", HostID: host.ID}})
	if err != nil {
		t.Fatal(err)
	}
	want := []OomKill{
		{At: known.At.Unix(), Process: "perl", PID: 8, MemoryBytes: 4096, Service: "db.service", ServiceLimit: true, Count: 1},
		{At: now.Add(-2 * time.Minute).Unix(), Count: 3},
	}
	if !reflect.DeepEqual(res.OomKills, want) {
		t.Errorf("kills = %+v", res.OomKills)
	}
	p := res.Points[0]
	if p.CPUPressure != nil || !reflect.DeepEqual(p.MemoryPressure, &MetricsValue{Avg: 25, Max: 60}) {
		t.Errorf("pressure = %+v", p)
	}
	if len(p.Services) != servicesShown || !p.Services[0].Container || p.Services[1].Name != "l" {
		t.Errorf("services = %+v", p.Services)
	}
}
