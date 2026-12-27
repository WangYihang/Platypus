package operations

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

func TestTopologyHistory(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	ctx := t.Context()
	noon := time.Now().UTC().Truncate(time.Hour).Add(-24 * time.Hour)
	at := func(min int) time.Time { return noon.Add(time.Duration(min) * time.Minute) }
	begin := func(host string, min int, way storage.SessionWay) {
		t.Helper()
		s := &storage.Session{ID: uuid.NewString(), ProjectID: "A", HostID: host, ConnectedAt: at(min)}
		if err := f.db.Sessions().Begin(ctx, s, way); err != nil {
			t.Fatal(err)
		}
	}
	db, web := f.dbA.ID, f.hostA.ID
	begin(web, -300, storage.SessionWay{})
	begin(web, -200, storage.SessionWay{}) // the last one before
	begin(db, -100, storage.SessionWay{Through: f.hostA.AgentID})
	begin(db, 10, storage.SessionWay{Why: "silent", Quiet: time.Minute})
	begin(db, 20, storage.SessionWay{Through: "ag-gone", Why: "faster", Better: &storage.BetterWay{WasRTTMS: 240, RTTMS: 35, WasLoad: 2}})
	begin(db, 90, storage.SessionWay{}) // after the end

	show := func(res *TopologyHistoryResult) (out []string) {
		for _, l := range res.Links {
			via := "?"
			if l.Via != nil {
				via = map[string]string{db: "db", web: "web"}[*l.Via]
			}
			if l.ThroughAnother {
				via = "another"
			}
			end := "-"
			if l.End != nil {
				end = fmt.Sprint(l.End.Sub(noon).Minutes())
			}
			out = append(out, fmt.Sprintf("%s %v-%s via %q %s", map[string]string{db: "db", web: "web"}[l.HostID], l.Start.Sub(noon).Minutes(), end, via, l.Why))
			if l.Better != nil {
				out[len(out)-1] += fmt.Sprint(" ", *l.Better)
			}
		}
		slices.Sort(out)
		return out
	}
	req := &TopologyHistoryRequest{Project: "A", From: at(0), To: at(60)}
	res, err := f.svc.TopologyHistory.Do(ctx, f.callers["viewer"], req)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := show(res), []string{`db -100-9 via "web" `, `db 10-20 via "" silent`, `db 20-90 via "another" faster {240 35 2 0}`, `web -200-- via "" `}; !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}

	if _, err := f.svc.TopologyHistory.Do(ctx, f.callers["viewer"], &TopologyHistoryRequest{Project: "A", From: at(1), To: at(1)}); err == nil {
		t.Error("no time was taken")
	}
	counts, err := f.db.Sessions().CountWays(ctx, storage.AllHosts(), "A", at(0), at(60), 6)
	if err != nil || !slices.Equal(counts, []int{0, 1, 1, 0, 0, 0}) {
		t.Errorf("counts %v, %v", counts, err)
	}
}

// A time that no page asks for is refused.
func TestTopologyHistory_BadTime(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	day := func(year, day int) time.Time { return time.Date(year, 1, day, 0, 0, 0, 0, time.UTC) }
	for name, c := range map[string]struct {
		from, to time.Time
		ok       bool
	}{
		"400 days":     {day(2025, 1), day(2025, 401), true},
		"a day more":   {day(2025, 1), day(2025, 402), false},
		"all time":     {day(1970, 1), day(9999, 1), false},
		"before 1970":  {day(1969, 1), day(1969, 2), false},
		"far future":   {day(9999, 364), day(9999, 368), false},
		"over 292 yrs": {day(-5000, 1), day(12000, 1), false},
	} {
		if _, err := f.svc.TopologyHistory.Do(t.Context(), f.callers["viewer"], &TopologyHistoryRequest{Project: "A", From: c.from, To: c.to}); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A host that connects again and again does not hide the others.
func TestTopologyHistory_ManyOfOneHost(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	start := time.Now().UTC().Truncate(time.Hour).Add(-2 * time.Hour)
	const more = 3
	insert := func(host string, sec int) {
		t.Helper()
		at := start.Add(time.Duration(sec) * time.Second)
		if err := f.db.Sessions().Insert(t.Context(), &storage.Session{ID: uuid.NewString(), ProjectID: "A", HostID: host, ConnectedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	for i := range storage.MaxWaysOfHost + more {
		insert(f.hostA.ID, i)
	}
	for _, sec := range []int{-10, 1} {
		insert(f.hostA.ID, sec)
		insert(f.dbA.ID, sec)
	}
	res, err := f.svc.TopologyHistory.Do(t.Context(), f.callers["viewer"], &TopologyHistoryRequest{Project: "A", From: start, To: start.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	var of, other []storage.WayRow
	for _, l := range res.Links {
		if l.HostID == f.hostA.ID {
			of = append(of, l.WayRow)
		} else {
			other = append(other, l.WayRow)
		}
	}
	if len(other) != 2 || !slices.Equal(res.Cut, []string{f.hostA.ID}) {
		t.Errorf("%d links of the other host, cut %v", len(other), res.Cut)
	}
	if len(of) != storage.MaxWaysOfHost || !of[0].Start.Equal(start.Add(more*time.Second)) {
		t.Errorf("%d links from %v on, want the newest", len(of), of[0].Start)
	}
}

// After a stop a host has a minute, from when the first one is back.
// The topology, the list, the page of the host and the counts say the same.
func TestHosts_Waiting(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	ctx := t.Context()
	at := time.Now().UTC().Truncate(time.Second)
	begin := func(host string, at time.Time) {
		t.Helper()
		if err := f.db.Sessions().Begin(ctx, &storage.Session{ID: uuid.NewString(), ProjectID: "A", HostID: host, ConnectedAt: at}, storage.SessionWay{}); err != nil {
			t.Fatal(err)
		}
	}
	waits := func(now time.Time) bool {
		t.Helper()
		f.svc.now = func() time.Time { return now }
		res, err := f.svc.Topology.Do(ctx, f.callers["viewer"], &ProjectRequest{Project: "A"})
		if err != nil {
			t.Fatal(err)
		}
		if res.Waiting[f.hostA.ID] {
			t.Error("the host that is back waits")
		}
		waiting := res.Waiting[f.dbA.ID]
		list, err := f.svc.ListHosts.Do(ctx, f.callers["viewer"], &ListHostsRequest{Project: "A"})
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range list.Hosts {
			if h.Waiting != (waiting && h.ID == f.dbA.ID) {
				t.Errorf("list: %s waits: %v", h.ID, h.Waiting)
			}
		}
		one, err := f.svc.GetHost.Do(ctx, f.callers["viewer"], &GetHostRequest{HostTarget{HostID: f.dbA.ID}})
		if err != nil || one.Waiting != waiting {
			t.Errorf("host: %+v, %v", one, err)
		}
		sum, err := f.svc.HostSummary.Do(ctx, f.callers["viewer"], &ProjectRequest{Project: "A"})
		if err != nil {
			t.Fatal(err)
		}
		named := slices.ContainsFunc(sum.RecentlyOfflineHosts, func(h storage.HostRef) bool { return h.ID == f.dbA.ID })
		if (sum.Waiting == 1) != waiting || waiting && named || sum.Online+sum.Waiting+sum.Offline != sum.Approved {
			t.Errorf("counts: %+v", sum)
		}
		return waiting
	}
	begin(f.hostA.ID, at.Add(-time.Hour))
	begin(f.dbA.ID, at.Add(-time.Hour))
	if waits(at) {
		t.Error("it waits before the server stopped")
	}
	if _, err := f.db.Sessions().StampOpenAuditRowsClosed(ctx); err != nil {
		t.Fatal(err)
	}
	f.svc.started = at.Add(10 * time.Minute)
	begin(f.hostA.ID, at.Add(12*time.Minute))
	if !waits(at.Add(12*time.Minute + 50*time.Second)) {
		t.Error("it does not wait 50 s after the first one is back")
	}
	if waits(at.Add(13*time.Minute + 10*time.Second)) {
		t.Error("it still waits after 70 s")
	}
}

// Rows of two servers whose clocks differ.
func TestInOrder(t *testing.T) {
	at := func(s int64) time.Time { return time.Unix(s, 0) }
	end := at(12)
	rows := inOrder([]storage.WayRow{{HostID: "b", Start: at(1)}, {HostID: "a", Start: at(10)}, {HostID: "a", Start: at(5), End: &end}})
	if rows[0].HostID != "a" || !rows[0].End.Equal(at(10)) || rows[1].End != nil || rows[2].End != nil {
		t.Errorf("%+v", rows)
	}
}
