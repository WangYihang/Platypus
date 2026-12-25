package alerts

import (
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

const day = 24 * time.Hour

// diskAt stores hours of a host: from from until until, a value each.
func (w *world) diskAt(host *storage.Host, from, until time.Time, disks func(at time.Time) map[string]float64) {
	w.Helper()
	var rows []storage.UsageRow
	for at := from; at.Before(until); at = at.Add(time.Hour) {
		rows = append(rows, storage.UsageRow{HostID: host.ID, HostUsage: storage.HostUsage{At: at, Disks: disks(at)}})
	}
	w.must(w.db.HostUsage().Insert(w.Context(), storage.UsageHours, rows))
}

// growing is a world at 01:00 whose first host has for 17 days, up to midnight,
// had a /db that grows by 2.1 points a day to 87%, and a / that does not grow.
func growing(t *testing.T, hosts int) (w *world, midnight time.Time, disks func(time.Time) map[string]float64) {
	w = newWorld(t, hosts)
	midnight = time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	disks = func(at time.Time) map[string]float64 {
		return map[string]float64{"/": 40, "/db": 87 + 2.1*at.Sub(midnight).Hours()/24}
	}
	w.diskAt(w.host, midnight.Add(-17*day), midnight, disks)
	w.now = midnight.Add(time.Hour)
	w.e = w.engine() // the other has looked at the disks of the real time
	return w, midnight, disks
}

func (w *world) look(at time.Time, engines ...*Engine) {
	w.Helper()
	w.now = at
	for _, e := range append(engines, w.e) {
		w.must(e.Timer(w.Context()))
	}
}

const dbFull = "Disk /db will be full around 2026-12-31"

func TestDiskFilling(t *testing.T) {
	w, midnight, disks := growing(t, 2)
	// Two servers that both think they lead open one alert, and the next day's
	// estimate changes nothing.
	w.look(w.now, w.engine())
	w.want(w.titles(storage.AlertOpen), dbFull)
	a := w.alerts()[0]
	if a.Detail != "87% used, and 2.1 percentage points more each day over the last 17 days." || a.HostID != w.host.ID || a.Severity != storage.SeverityMedium {
		t.Fatalf("alert = %+v", a)
	}
	w.diskAt(w.host, midnight, midnight.Add(day), disks)
	w.look(midnight.Add(25*time.Hour), w.engine())
	if a := w.alerts(); len(a) != 1 || a[0].Count != 1 || a[0].Title != dbFull {
		t.Fatalf("a day later: %+v", a)
	}
	// While nothing comes in, nobody knows.
	w.look(midnight.Add(4 * day))
	w.want(w.titles(storage.AlertOpen), dbFull)
}

func TestDiskFilling_Ends(t *testing.T) {
	for name, c := range map[string]struct {
		disks  map[string]float64
		reason string // "" while it goes on
	}{
		"cleaned up":           {map[string]float64{"/": 40, "/db": 60}, "At 60%, and no longer expected to be full soon."},
		"enlarged to double":   {map[string]float64{"/": 40, "/db": 43.6}, "At 44%, and no longer expected to be full soon."},
		"unmounted":            {map[string]float64{"/": 40}, "The host no longer reports it."},
		"goes on":              {map[string]float64{"/": 40, "/db": 87.1}, ""},
		"no disk measured":     {nil, ""},
		"full, so it stops":    {map[string]float64{"/": 40, "/db": 100}, ""},
		"another disk is full": {map[string]float64{"/": 100, "/db": 87.1}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			w, midnight, _ := growing(t, 1)
			w.look(midnight.Add(time.Hour))
			w.want(w.titles(storage.AlertOpen), dbFull)
			w.diskAt(w.host, midnight.Add(2*time.Hour), midnight.Add(3*time.Hour), func(time.Time) map[string]float64 { return c.disks })
			w.look(midnight.Add(3*time.Hour + 31*time.Minute))
			state := storage.AlertOpen
			if c.reason != "" {
				state = storage.AlertResolved
			}
			if a := w.alerts(state); len(a) != 1 || a[0].ResolvedReason != c.reason {
				t.Fatalf("alerts = %+v", w.alerts())
			}
		})
	}
}

// Nothing is said of a host without 17 days of data, of a disk that High usage
// already tells of, outside the scope of the rule and when it is full later
// than the rule looks. A changed rule looks at once.
func TestDiskFilling_Silent(t *testing.T) {
	w, midnight, disks := growing(t, 2)
	w.diskAt(w.fleet.Hosts[0][1], midnight.Add(-16*day), midnight, disks)
	high := w.rule(storage.AlertUsageHigh)
	r := rule{high, KindOf(storage.AlertUsageHigh).Params}
	full := r.raise(w.host.ID, "x", "/db", storage.SeverityHigh, r.usageTitle("/db", 91), nil)
	w.must(w.db.Alerts().Apply(t.Context(), storage.AlertChanges{Raise: []storage.AlertRaise{full}}, w.now))
	w.look(w.now)
	w.want(w.titles(storage.AlertOpen), "Disk /db is 91% full")

	w.must(w.db.Alerts().Apply(t.Context(), storage.AlertChanges{Resolve: []storage.AlertResolve{r.over(full.Subject, notFilling(nil, ""))}}, w.now))
	filling := w.rule(storage.AlertDiskFilling)
	for _, c := range []struct {
		within int
		scope  string
		want   []string
	}{{3, "", nil}, {14, "role=other", nil}, {7, "", []string{dbFull}}} {
		w.now = w.now.Add(time.Minute)
		w.change(filling, func(r *storage.AlertRule) {
			r.Params, r.Scope.Tag = Params{WithinDays: c.within}.JSON(), c.scope
		})
		w.look(w.now)
		w.want(w.titles(storage.AlertOpen), c.want...)
	}
}

func TestDiskFilling_Preview(t *testing.T) {
	w, _, _ := growing(t, 3)
	k := KindOf(storage.AlertDiskFilling)
	for within, found := range map[int]int{0: 1, 3: 0} {
		p, err := k.Check(Params{WithinDays: within})
		w.must(err)
		got, err := PreviewRule(t.Context(), w.db, NewRule(w.host.ProjectID, k, p, storage.AlertScope{}), w.now, time.Minute)
		w.must(err)
		if got.Found != found || got.Hosts != found || got.HostsInScope != 3 || len(got.Examples) != found {
			t.Errorf("within %d days: %+v", within, got)
		}
	}
	if _, err := k.Check(Params{WithinDays: 15}); err == nil || !strings.Contains(err.Error(), "within_days must be 1 to 14") {
		t.Errorf("15 days: %v", err)
	}
}

// High usage is on in a new project, and as it was in one that is there.
func TestUsageHighOnForNewProjects(t *testing.T) {
	w := newWorld(t, 1)
	if !w.rule(storage.AlertUsageHigh).Enabled {
		t.Error("off in a new project")
	}
	w.enable(storage.AlertUsageHigh, false)
	// The rule of this release is new for the project.
	_, err := w.db.ExecContext(t.Context(), `DELETE FROM alert_rules WHERE kind = ?`, storage.AlertDiskFilling)
	w.must(err)
	w.must(w.e.Timer(t.Context()))
	if w.rule(storage.AlertUsageHigh).Enabled || !w.rule(storage.AlertDiskFilling).Enabled {
		t.Error("after the upgrade High usage is on, or Disk filling up is not")
	}
}
