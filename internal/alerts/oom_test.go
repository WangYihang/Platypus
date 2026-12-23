package alerts

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// killed stores a kill on the host, which happened ago, and evaluates it.
func (w *world) killed(ago time.Duration, k storage.OomKill) {
	w.Helper()
	w.kills++
	k.HostID, k.ID = w.host.ID, "boot:"+strconv.Itoa(w.kills)
	k.At, k.Received = w.now.Add(-ago), w.now
	w.must(w.db.OomKills().Insert(w.Context(), []storage.OomKill{k}))
	w.poll()
}

func (w *world) firstSeen(at time.Time) {
	w.Helper()
	_, err := w.db.ExecContext(w.Context(), `UPDATE hosts SET first_seen_at = ? WHERE id = ?`, at.UTC(), w.host.ID)
	w.must(err)
}

var (
	atLimit  = storage.OomKill{Process: "node", MemoryBytes: 511 << 20, Service: "5fd0a1c3b2e4", Container: true, ServiceLimit: true}
	hostFull = storage.OomKill{Process: "postgres", MemoryBytes: 3 << 30, Service: "postgresql.service"}
)

func TestOutOfMemory(t *testing.T) {
	w := newWorld(t, 2)
	w.firstSeen(w.now.Add(-time.Hour))
	w.now = w.now.Add(time.Hour)
	// On from the start, and the first kill of a host counts.
	w.killed(time.Minute, atLimit)
	const limit, full = "node ran out of memory in container 77", "postgres ran out of memory in service postgresql.service"
	w.want(w.titles(storage.AlertOpen), "node ran out of memory in container 5fd0a1c3b2e4")
	if d := w.alerts()[0].Detail; !strings.HasSuffix(d, " UTC, when it used 511 MB. It was at the memory limit of the container.") {
		t.Fatalf("detail = %q", d)
	}
	w.killed(0, hostFull)
	w.killed(0, storage.OomKill{Process: "perl", MemoryBytes: 1 << 20})
	w.want(w.titles(storage.AlertOpen), "node ran out of memory in container 5fd0a1c3b2e4", full, "perl was ended for lack of memory")

	// What restarts for ever is one alert, also with new containers.
	again := atLimit
	for _, again.Service = range []string{"75", "76", "77"} {
		w.killed(0, again)
	}
	// The log cannot be read: only the number is known.
	w.killed(0, storage.OomKill{Kills: 4})
	counts := map[string]int64{}
	for _, a := range w.alerts(storage.AlertOpen) {
		counts[a.Title] = a.Count
	}
	if len(counts) != 3 || counts[limit] != 4 || counts[full] != 1 || counts["Processes were ended for lack of memory"] != 5 {
		t.Fatalf("counts = %v", counts)
	}

	// Evaluating again finds nothing new, and a day without a kill ends it.
	w.timer(23 * time.Hour)
	w.killed(0, hostFull)
	w.timer(2 * time.Hour)
	w.want(w.titles(storage.AlertOpen), full)
	for _, a := range w.alerts(storage.AlertResolved) {
		if a.ResolvedReason != "Not again for 24 hours." {
			t.Fatalf("resolved: %+v", a)
		}
	}
	w.ack(w.alerts(storage.AlertOpen))
	w.timer(25 * time.Hour)
	w.want(w.titles(storage.AlertOpen, storage.AlertAcknowledged))
}

// The names come from the host: they do not open alerts without end.
func TestOutOfMemory_ManyNames(t *testing.T) {
	w := newWorld(t, 1)
	w.now = w.now.Add(time.Hour)
	for i := range 2 * maxOomSubjects {
		w.kills++
		w.must(w.db.OomKills().Insert(w.Context(), []storage.OomKill{{
			HostID: w.host.ID, ID: "boot:" + strconv.Itoa(w.kills), At: w.now.Add(time.Duration(i-1000) * time.Millisecond), Received: w.now,
			Process: "p", Service: "s" + strconv.Itoa(i),
		}}))
	}
	w.poll()
	w.killed(0, storage.OomKill{Process: "p", Service: "one more"})
	w.killed(0, storage.OomKill{Process: "p", Service: "s0"})
	open := w.alerts(storage.AlertOpen)
	if len(open) != maxOomSubjects {
		t.Fatalf("%d alerts, want %d", len(open), maxOomSubjects)
	}
	for _, a := range open {
		if strings.HasSuffix(a.Title, "service s0") && a.Count != 2 {
			t.Errorf("a known one counts %d, want 2", a.Count)
		}
	}
}

// What happened long ago, before the host was added or before the rule was
// on opens nothing, also not later.
func TestOutOfMemory_Old(t *testing.T) {
	w := newWorld(t, 1)
	w.now = w.now.Add(48 * time.Hour)
	w.killed(25*time.Hour, atLimit)
	w.enable(storage.AlertOomKill, false)
	w.killed(0, atLimit)
	w.enable(storage.AlertOomKill, true)
	w.killed(10*time.Minute, hostFull)
	w.want(w.titles())
	w.killed(0, hostFull)
	w.want(w.titles(), "postgres ran out of memory in service postgresql.service")

	w = newWorld(t, 1)
	w.now = w.now.Add(48 * time.Hour)
	w.firstSeen(w.now.Add(-time.Hour))
	w.killed(2*time.Hour, atLimit)
	w.want(w.titles())
}

func TestOutOfMemory_Preview(t *testing.T) {
	w := newWorld(t, 3)
	w.now = w.now.Add(8 * 24 * time.Hour)
	w.killed(7*24*time.Hour+time.Hour, hostFull)
	for _, k := range []storage.OomKill{atLimit, atLimit, {Kills: 2}} {
		w.killed(48*time.Hour, k)
	}
	k := KindOf(storage.AlertOomKill)
	p, err := PreviewRule(t.Context(), w.db, NewRule(w.host.ProjectID, k, k.Params, storage.AlertScope{}), w.now, 0)
	w.must(err)
	if p.Found != 2 || p.Hosts != 1 || p.HostsInScope != 3 || p.FromMs == 0 || len(p.Examples) != 2 {
		t.Fatalf("preview = %+v", p)
	}
}

func TestMemoryPressure(t *testing.T) {
	k := KindOf(storage.AlertUsageHigh)
	p, err := k.Check(Params{Metric: MetricMemoryPressure})
	if err != nil || p.LimitPercent != 10 || p.HighMin != 5 {
		t.Fatalf("defaults = %+v, %v", p, err)
	}
	if p, err := k.Check(Params{Metric: MetricMemoryPressure, LimitPercent: 30, HighMin: 2}); err != nil || p.LimitPercent != 30 || p.HighMin != 2 {
		t.Fatalf("own limits = %+v, %v", p, err)
	}
	w := newWorld(t, 1)
	w.change(w.rule(storage.AlertUsageHigh), func(r *storage.AlertRule) { r.Enabled, r.Params = true, p.JSON() })
	minutes := func(n int, waits float64) {
		for range n {
			w.now = w.now.Add(time.Minute)
			u := storage.HostUsage{At: w.now.Truncate(time.Minute)}
			u.Values[storage.UsageMemory] = &storage.UsageValue{Avg: 99, Max: 99}
			u.Values[storage.UsageMemoryPressure] = &storage.UsageValue{Avg: waits, Max: 60}
			w.must(w.db.HostUsage().Insert(t.Context(), storage.UsageMinutes, []storage.UsageRow{{HostID: w.host.ID, HostUsage: u}}))
			w.must(w.e.Timer(t.Context()))
		}
	}
	minutes(10, 3)
	w.want(w.titles())
	minutes(7, 14)
	w.want(w.titles(storage.AlertOpen), "Waits for memory 14% of the time")
	minutes(1, 0)
	w.want(w.titles(storage.AlertOpen))
}
