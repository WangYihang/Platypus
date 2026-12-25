package alerts

import (
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// used records a minute of host and runs the timer.
func (w *world) used(host *storage.Host, cpu float64, disks map[string]float64) {
	w.Helper()
	w.now = w.now.Add(time.Minute)
	u := storage.HostUsage{At: w.now.Truncate(time.Minute), Disks: disks}
	u.Values[storage.UsageCPU] = &storage.UsageValue{Avg: cpu, Max: 100}
	w.must(w.db.HostUsage().Insert(w.Context(), storage.UsageMinutes, []storage.UsageRow{{HostID: host.ID, HostUsage: u}}))
	w.must(w.e.Timer(w.Context()))
}

func (w *world) usedFor(minutes int, disks map[string]float64) {
	w.Helper()
	for range minutes {
		w.used(w.host, 50, disks)
	}
}

func TestUsageHigh(t *testing.T) {
	w := newWorld(t, 2)
	w.enable(storage.AlertUsageHigh, false)
	full := map[string]float64{"/": 40, "/var": 91.2, "/data": 95}
	w.usedFor(20, full) // before the rule is on
	w.enable(storage.AlertUsageHigh, true)
	w.usedFor(14, full)
	w.want(w.titles())
	w.usedFor(2, full)
	w.want(w.titles(storage.AlertOpen), "Disk /data is 95% full", "Disk /var is 91% full")
	if d := w.alerts()[0].Detail; !strings.HasPrefix(d, "At 90% or more for 15 min, up to ") {
		t.Fatalf("detail = %q", d)
	}
	w.usedFor(3, full)
	if a := w.alerts(); len(a) != 2 || a[0].Count != 1 {
		t.Fatalf("still full: %+v", a)
	}
	w.ack(w.alerts())

	// Nothing recorded: nobody knows, nothing changes.
	w.timer(time.Hour)
	w.want(w.titles(storage.AlertAcknowledged), "Disk /data is 95% full", "Disk /var is 91% full")

	// A disk that hangs hides all of them, and just below is not over.
	w.usedFor(2, nil)
	w.usedFor(2, map[string]float64{"/": 40, "/var": 88, "/data": 89.9})
	w.want(w.titles(storage.AlertResolved))
	// /var is emptied, /data unmounted.
	w.usedFor(1, map[string]float64{"/": 40, "/var": 60})
	reasons := map[string]string{}
	for _, a := range w.alerts(storage.AlertResolved) {
		reasons[a.Title] = a.ResolvedReason
	}
	if len(reasons) != 2 || reasons["Disk /var is 91% full"] != "Down to 60%." || reasons["Disk /data is 95% full"] != "The host no longer reports it." {
		t.Fatalf("resolved: %v", reasons)
	}

	// Full again within the hour: the same alert, now 93%.
	w.usedFor(16, map[string]float64{"/var": 93})
	if a := w.alerts(storage.AlertOpen); len(a) != 1 || a[0].Count != 2 || a[0].Title != "Disk /var is 93% full" {
		t.Fatalf("full again: %+v", a)
	}
	w.now = w.now.Add(time.Minute)
	w.e.UsageEvery = func() time.Duration { return 0 }
	w.must(w.e.Timer(t.Context()))
	w.want(w.titles(storage.AlertOpen), "Disk /var is 93% full")
}

// Usage that goes up and down opens nothing, and neither does one of which
// too little is known.
func TestUsageHigh_NotSustained(t *testing.T) {
	w := newWorld(t, 2)
	rule := w.rule(storage.AlertUsageHigh)
	w.change(rule, func(r *storage.AlertRule) {
		r.Enabled = true
		r.Params = Params{Metric: MetricCPU, LimitPercent: 80, HighMin: 10}.JSON()
	})
	for i := range 30 {
		cpu := 95.0
		if i%9 == 8 {
			cpu = 20
		}
		w.used(w.host, cpu, nil)
	}
	w.want(w.titles())
	other := w.fleet.Hosts[0][1]
	for range 12 {
		w.now = w.now.Add(time.Minute) // every second minute is missing
		w.used(other, 95, nil)
	}
	w.want(w.titles())
	for range 9 {
		w.used(other, 95, nil)
	}
	w.want(w.titles(storage.AlertOpen), "CPU is 95% busy")
}

func TestUsageHigh_Preview(t *testing.T) {
	w := newWorld(t, 3)
	w.usedFor(15, map[string]float64{"/": 92, "/b": 99, "/c": 12})
	k := KindOf(storage.AlertUsageHigh)
	for _, c := range []struct {
		params       Params
		found, hosts int
	}{{Params{}, 2, 1}, {Params{LimitPercent: 95}, 1, 1}, {Params{Metric: MetricCPU, LimitPercent: 50}, 1, 1}, {Params{Metric: MetricMemory, LimitPercent: 5}, 0, 0}, {Params{HighMin: 60}, 0, 0}} {
		p, err := k.Check(c.params)
		w.must(err)
		got, err := PreviewRule(t.Context(), w.db, NewRule(w.host.ProjectID, k, p, storage.AlertScope{}), w.now, time.Minute)
		w.must(err)
		if got.Found != c.found || got.Hosts != c.hosts || got.HostsInScope != 3 || len(got.Examples) != c.found {
			t.Errorf("%+v: %+v", c.params, got)
		}
	}
	if _, err := k.Check(Params{Metric: "swap", LimitPercent: 101, HighMin: 1441}); err == nil || strings.Count(err.Error(), "\n") != 2 {
		t.Errorf("bad limits: %v", err)
	}
	if _, err := KindOf(storage.AlertHostOffline).Check(Params{Metric: MetricCPU}); err == nil {
		t.Error("a metric on another kind")
	}
}
