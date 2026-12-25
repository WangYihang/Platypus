package storage_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestHostPreparations(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	project := seedProject(t, db, "prod", "Production", admin)
	proj := project.ID
	a, b := seedHostForInventoryTest(t, db, project, "alpha"), seedHostForInventoryTest(t, db, project, "beta")
	start := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	repo := db.HostPreparations()
	round := func(host string, n int) *storage.HostPreparation {
		at := start.Add(time.Duration(n) * time.Minute).UnixMilli()
		return &storage.HostPreparation{
			ID: fmt.Sprintf("%s-%d", host, n), HostID: host, ProjectID: proj, Kind: storage.PreparationFirst, Writer: "link-1",
			StartedAt: at, UpdatedAt: at, Seq: int64(n), PreparationBody: storage.PreparationBody{
				Plugins: []storage.PreparedPlugin{{ID: "p", Version: "1", StartedAt: at}, {ID: "q", Version: "1"}},
			},
		}
	}
	save := func(p *storage.HostPreparation, want bool) {
		t.Helper()
		p.Count()
		if mine, err := repo.Save(ctx, p); err != nil || mine != want {
			t.Fatalf("save %s = %v, %v; want %v", p.ID, mine, err, want)
		}
	}
	revision := func() int64 {
		t.Helper()
		rev, _, err := db.Hosts().HostListRevision(ctx, storage.AllHosts(), proj)
		if err != nil {
			t.Fatal(err)
		}
		return rev
	}
	for n := range 7 {
		save(round(a.ID, n), true)
	}
	if err := repo.Prune(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if kept, err := repo.List(ctx, a.ID); err != nil || len(kept) != storage.PreparationsKept || kept[0].Seq != 6 || kept[0].Plugins[1].ID != "q" {
		t.Fatalf("kept %d, %v", len(kept), err)
	}

	// The list of hosts changes with the counts, not when a round is renewed.
	p, rev := round(a.ID, 6), revision()
	p.UpdatedAt += 10_000
	save(p, true)
	if got := revision(); got != rev {
		t.Errorf("renewed: revision %d, want %d", got, rev)
	}
	p.Plugins[0].EndedAt = p.UpdatedAt
	save(p, true)
	if got := revision(); got != rev+1 || p.Done != 1 {
		t.Errorf("one plugin more: revision %d, want %d", got, rev+1)
	}

	// The link that took the round over writes it, and the other no longer.
	if err := repo.Take(ctx, p.ID, "link-2"); err != nil {
		t.Fatal(err)
	}
	save(p, false)
	p.Writer = "link-2"
	save(p, true)

	now := time.UnixMilli(p.UpdatedAt).Add(time.Second)
	current := func(at time.Time) *storage.HostPreparation {
		t.Helper()
		m, err := repo.Current(ctx, []string{a.ID, b.ID}, at)
		if err != nil || len(m) > 1 {
			t.Fatalf("%d current, %v", len(m), err)
		}
		return m[a.ID]
	}
	if got := current(now); got == nil || got.Seq != 6 || got.Done != 1 || got.Plugins != nil {
		t.Errorf("running: %+v", got)
	}
	if got := current(now.Add(storage.PreparationStale)); got != nil {
		t.Errorf("a round that nobody writes is still shown: %+v", got)
	}
	p.EndedAt = p.UpdatedAt
	p.Plugins[1].StartedAt, p.Plugins[1].EndedAt, p.Plugins[1].Code = p.EndedAt, p.EndedAt, "load_failed"
	save(p, true)
	if got := current(now.Add(time.Hour)); got == nil || got.Failed != 1 {
		t.Errorf("failed: %+v", got)
	}
	// Somebody installs the plugin by hand.
	if err := repo.Settle(ctx, a.ID, "q"); err != nil {
		t.Fatal(err)
	}
	if got := current(now.Add(time.Hour)); got != nil {
		t.Errorf("settled: %+v", got)
	}

	if _, err := db.ExecContext(ctx, `UPDATE hosts SET approval_status = 'approved'`); err != nil {
		t.Fatal(err)
	}
	save(round(b.ID, 20), true)
	recent, err := repo.Recent(ctx, storage.AllHosts(), proj, 10)
	if err != nil || len(recent) != 2 || recent[0].HostID != b.ID || recent[0].HostName != "beta" || recent[1].Seq != 6 {
		t.Fatalf("recent: %d, %v", len(recent), err)
	}
	if err := db.HostAnnotations().SetTag(ctx, b.ID, proj, "team", "web", admin.ID, now.Unix()); err != nil {
		t.Fatal(err)
	}
	reach := storage.LimitedHosts(map[string]storage.HostLimit{proj: {"team=db"}})
	if recent, err = repo.Recent(ctx, reach, proj, 10); err != nil || len(recent) != 0 {
		t.Fatalf("out of reach: %d, %v", len(recent), err)
	}
}

func TestPreparationForgetsOldAttempts(t *testing.T) {
	p := &storage.HostPreparation{}
	for n := range 8 {
		p.Plugins = append(p.Plugins, storage.PreparedPlugin{ID: "p", Attempt: n + 1, EndedAt: 1, Code: "x"})
	}
	p.Plugins = append(p.Plugins, storage.PreparedPlugin{ID: "q", EndedAt: 1})
	p.Trim()
	p.Count()
	if len(p.Plugins) != 6 || p.Plugins[0].Attempt != 4 || p.Total != 2 || p.Done != 1 || p.Failed != 1 {
		t.Errorf("%d attempts from %d on, %d/%d/%d", len(p.Plugins), p.Plugins[0].Attempt, p.Total, p.Done, p.Failed)
	}
}
