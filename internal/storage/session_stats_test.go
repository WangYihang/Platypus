package storage_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestSessions_StatsAndSearch(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	u := seedUser(t, db, "alice", user.RoleAdmin)
	p := seedProject(t, db, "prod", "Prod", u)
	other := seedProject(t, db, "stage", "Stage", u)
	web := seedHost(t, db, p.ID, "web")
	dbh := seedHost(t, db, p.ID, "db")
	far := seedHost(t, db, other.ID, "far")
	if _, err := db.ExecContext(ctx, `UPDATE hosts SET hostname = ?, primary_alias = ? WHERE id = ?`, "web-01", "Front_Door", web.ID); err != nil {
		t.Fatal(err)
	}
	repo := db.Sessions()
	from := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	insert := func(id, project, host string, at time.Time) {
		t.Helper()
		if err := repo.Insert(ctx, &storage.Session{
			ID: id, ProjectID: project, HostID: host, IngressAddr: "in:9443", User: "Root",
			RemoteAddr: "198.51.100.9:4000", ConnectedAt: at,
		}); err != nil {
			t.Fatal(err)
		}
	}
	insert("before", p.ID, web.ID, from.Add(-time.Nanosecond*1000))
	insert("first", p.ID, web.ID, from)
	// Another zone names the same instant: 11:30 UTC.
	insert("zoned", p.ID, web.ID, from.Add(90*time.Minute).In(time.FixedZone("", 5*3600+1800)))
	insert("edge", p.ID, dbh.ID, from.Add(2*time.Hour))
	insert("last", p.ID, web.ID, from.Add(2*time.Hour+59*time.Minute+59*time.Second+999*time.Millisecond))
	insert("elsewhere", other.ID, far.ID, from)
	if err := repo.End(ctx, "first", storage.EndedByPeer, nil); err != nil {
		t.Fatal(err)
	}

	hours, err := repo.HourlyCounts(ctx, storage.AllHosts(), p.ID, from, 3)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []int{1, 1, 2} {
		if hours[i].Count != want || !hours[i].Start.Equal(from.Add(time.Duration(i)*time.Hour)) {
			t.Fatalf("hour %d = %+v, want %d", i, hours[i], want)
		}
	}
	top, err := repo.TopHosts(ctx, storage.AllHosts(), p.ID, from, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(top) != 2 || top[0] != (storage.SessionHost{HostID: web.ID, Hostname: "web-01", Alias: "Front_Door", Count: 3}) || top[1].Count != 1 {
		t.Fatalf("top hosts = %+v", top)
	}
	if top, err = repo.TopHosts(ctx, storage.AllHosts(), p.ID, from, 1); err != nil || len(top) != 1 {
		t.Fatalf("top 1 = %+v %v", top, err)
	}
	// Four sessions opened since from, one of them closed again (just now).
	events, err := repo.RecentEvents(ctx, storage.AllHosts(), p.ID, from, 10)
	if err != nil || len(events) != 5 {
		t.Fatalf("events = %+v %v", events, err)
	}
	if e := events[0]; e.SessionID != "first" || !e.Closed || time.Since(e.At) > time.Minute || e.Alias != "Front_Door" {
		t.Fatalf("newest event = %+v", e)
	}
	if e := events[4]; e.SessionID != "first" || e.Closed || !e.At.Equal(from) || e.Hostname != "web-01" {
		t.Fatalf("oldest event = %+v", e)
	}
	if events, err = repo.RecentEvents(ctx, storage.AllHosts(), p.ID, from, 2); err != nil || len(events) != 2 || events[1].SessionID != "last" {
		t.Fatalf("two events = %+v %v", events, err)
	}
	open, err := repo.OpenByHost(ctx, storage.AllHosts(), p.ID)
	if err != nil || len(open) != 2 || open[web.ID] != 3 || open[dbh.ID] != 1 {
		t.Fatalf("open = %v %v", open, err)
	}

	for q, want := range map[string][]string{
		"ZON":        {"zoned"},
		"web-01":     {"last", "zoned", "first", "before"},
		"front_door": {"last", "zoned", "first", "before"},
		"front%door": nil,
		"root":       {"last", "edge", "zoned", "first", "before"},
		"51.100.9":   {"last", "edge", "zoned", "first", "before"},
		"far":        nil,
	} {
		rows, _, err := repo.ListForProject(ctx, storage.AllHosts(), p.ID, storage.SessionListOpts{Query: q})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, s := range rows {
			got = append(got, s.ID)
		}
		if !slices.Equal(got, want) {
			t.Errorf("search %q = %v, want %v", q, got, want)
		}
	}
}
