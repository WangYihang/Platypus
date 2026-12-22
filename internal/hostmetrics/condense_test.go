package hostmetrics

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

func TestCondenser(t *testing.T) {
	f := newHubFixture(t)
	host := f.hosts[0]
	c := NewCondenser(f.db, f.conf, slog.New(slog.DiscardHandler))
	put := func(at time.Time, v float64) {
		t.Helper()
		u := storage.HostUsage{At: at}
		u.Values[storage.UsageCPU] = &storage.UsageValue{Avg: v, Max: v}
		if err := f.db.HostUsage().Insert(t.Context(), storage.UsageMinutes, []storage.UsageRow{{HostID: host.ID, HostUsage: u}}); err != nil {
			t.Fatal(err)
		}
	}
	sweep := func(now time.Time) {
		t.Helper()
		c.now = func() time.Time { return now }
		if err := c.Sweep(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(table storage.UsageTable, want ...float64) {
		t.Helper()
		rows, err := f.db.HostUsage().List(t.Context(), table, host.ID, time.Unix(0, 0), start.AddDate(1, 0, 0))
		if err != nil {
			t.Fatal(err)
		}
		got := []float64{}
		for _, r := range rows {
			got = append(got, r.Values[storage.UsageCPU].Avg)
		}
		if len(got) != len(want) {
			t.Fatalf("got %v, want %v", got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("got %v, want %v", got, want)
			}
		}
	}

	put(start, 10)
	put(start.Add(59*time.Minute), 20)
	// Two hours without the agent.
	put(start.Add(3*time.Hour), 40)

	sweep(start.Add(time.Hour + settle - time.Minute)) // samples may still come
	expect(storage.UsageHours)
	sweep(start.Add(time.Hour + settle))
	expect(storage.UsageHours, 15)
	sweep(start.Add(4*time.Hour + settle))
	sweep(start.Add(4*time.Hour + settle)) // again: nothing twice
	expect(storage.UsageHours, 15, 40)     // no hour for the gap
	expect(storage.UsageMinutes, 10, 20, 40)

	// Minutes go after their days, hours stay for ever.
	f.conf.minutes.Store(7)
	sweep(start.AddDate(0, 0, 7).Add(time.Hour))
	expect(storage.UsageMinutes, 40)
	sweep(start.AddDate(0, 0, 300))
	expect(storage.UsageMinutes)
	expect(storage.UsageHours, 15, 40)
	f.conf.hours.Store(300)
	sweep(start.AddDate(0, 0, 300).Add(2 * time.Hour))
	expect(storage.UsageHours, 40)
}

// The server was down for longer than minutes are kept: they are
// condensed before they are deleted.
func TestCondenser_CondensesBeforeItDeletes(t *testing.T) {
	f := newHubFixture(t)
	f.conf.minutes.Store(1)
	u := storage.HostUsage{At: start}
	u.Values[storage.UsageCPU] = &storage.UsageValue{Avg: 5, Max: 5}
	if err := f.db.HostUsage().Insert(t.Context(), storage.UsageMinutes, []storage.UsageRow{{HostID: f.hosts[0].ID, HostUsage: u}}); err != nil {
		t.Fatal(err)
	}
	c := NewCondenser(f.db, f.conf, slog.New(slog.DiscardHandler))
	c.now = func() time.Time { return start.AddDate(0, 0, 90) }
	if err := c.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	for table, want := range map[storage.UsageTable]int{storage.UsageMinutes: 0, storage.UsageHours: 1} {
		rows, err := f.db.HostUsage().List(t.Context(), table, f.hosts[0].ID, start.Add(-time.Hour), start.Add(time.Hour))
		if err != nil || len(rows) != want {
			t.Fatalf("%v: %d rows, %v; want %d", table, len(rows), err, want)
		}
	}
}
