package storage_test

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestOomKills(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	proj := seedProject(t, db, "prod", "Production", seedUser(t, db, "admin", user.RoleAdmin))
	a, b := seedHostForInventoryTest(t, db, proj, "alpha"), seedHostForInventoryTest(t, db, proj, "beta")
	start := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	kill := func(host string, n int) storage.OomKill {
		at := start.Add(time.Duration(n) * time.Second)
		return storage.OomKill{
			HostID: host, ID: fmt.Sprintf("boot:%d", n), At: at, Received: at.Add(time.Minute), Process: "perl", PID: 8245,
			MemoryBytes: 1 << 40, Service: "db.service", ServiceLimit: true,
		}
	}
	rows := []storage.OomKill{kill(b.ID, 0)}
	for n := range 510 {
		rows = append(rows, kill(a.ID, n))
	}
	repo := db.OomKills()
	for range 2 { // the second time changes nothing
		if err := repo.Insert(ctx, rows); err != nil {
			t.Fatal(err)
		}
	}
	list := func(host string, limit int) []storage.OomKill {
		t.Helper()
		out, err := repo.List(ctx, host, start, start.Add(time.Hour), limit)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := list(a.ID, 2); !reflect.DeepEqual(got, []storage.OomKill{kill(a.ID, 509), kill(a.ID, 508)}) {
		t.Fatalf("newest = %+v", got)
	}
	if err := repo.Purge(ctx, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := list(a.ID, 1000); len(got) != 500 || got[499].ID != "boot:10" || len(list(b.ID, 10)) != 1 {
		t.Fatalf("%d kept", len(got))
	}
	if err := repo.Purge(ctx, start.Add(500*time.Second)); err != nil {
		t.Fatal(err)
	}
	if len(list(a.ID, 1000)) != 10 || len(list(b.ID, 10)) != 0 {
		t.Fatal("old kills were kept")
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM hosts WHERE id = ?`, a.ID); err != nil {
		t.Fatal(err)
	}
	if len(list(a.ID, 10)) != 0 {
		t.Fatal("kills outlived their host")
	}
}
