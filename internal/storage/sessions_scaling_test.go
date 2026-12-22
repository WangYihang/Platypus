package storage_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// TestSessions_KeysetPagination walks every session for a project in
// fixed-size pages and asserts the union is the full set, in
// newest-first order, with no gaps or repeats (#431).
func TestSessions_KeysetPagination(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	u := seedUser(t, db, "alice", user.RoleAdmin)
	p := seedProject(t, db, "prod", "Prod", u)
	h := seedHost(t, db, p.ID, "m1")
	repo := db.Sessions()

	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	const total = 25
	for i := 0; i < total; i++ {
		s := &storage.Session{
			ID: fmt.Sprintf("s-%02d", i), ProjectID: p.ID, IngressAddr: "a", HostID: h.ID,
			ConnectedAt: base.Add(time.Duration(i) * time.Minute),
		}
		if err := repo.Insert(ctx, s); err != nil {
			t.Fatalf("insert %d: %v", i, err)
		}
	}

	var seen []string
	cursor := ""
	pages := 0
	for {
		page, next, err := repo.ListForProject(ctx, p.ID, storage.SessionListOpts{PageOpts: storage.PageOpts{Limit: 10, Cursor: cursor}})
		if err != nil {
			t.Fatalf("page %d: %v", pages, err)
		}
		pages++
		for _, s := range page {
			seen = append(seen, s.ID)
		}
		if next == "" {
			break
		}
		cursor = next
		if pages > 10 {
			t.Fatal("pagination did not terminate")
		}
	}
	if len(seen) != total {
		t.Fatalf("saw %d rows across pages; want %d (%v)", len(seen), total, seen)
	}
	// Newest-first, strictly descending, no repeats.
	for i := 1; i < len(seen); i++ {
		if seen[i] >= seen[i-1] {
			t.Fatalf("order/dup violation at %d: %v", i, seen)
		}
	}
	if seen[0] != "s-24" || seen[total-1] != "s-00" {
		t.Fatalf("bounds wrong: first=%s last=%s", seen[0], seen[total-1])
	}
}

// TestSessions_DeleteClosedOlderThan prunes only closed sessions past
// the cutoff, never live ones (#431 retention).
func TestSessions_DeleteClosedOlderThan(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	u := seedUser(t, db, "alice", user.RoleAdmin)
	p := seedProject(t, db, "prod", "Prod", u)
	h := seedHost(t, db, p.ID, "m1")
	repo := db.Sessions()

	now := time.Now().UTC()
	mk := func(id string, connected time.Time, closed bool) {
		s := &storage.Session{ID: id, ProjectID: p.ID, IngressAddr: "a", HostID: h.ID, ConnectedAt: connected}
		if err := repo.Insert(ctx, s); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
		if closed {
			if err := repo.MarkDisconnected(ctx, id); err != nil {
				t.Fatalf("disconnect %s: %v", id, err)
			}
		}
	}
	// Two closed rows (disconnected ~now), one live. Move the "old"
	// one's disconnected_at into the past directly.
	mk("old-closed", now.Add(-200*24*time.Hour), true)
	mk("recent-closed", now, true)
	mk("live", now, false)
	if _, err := db.ExecContext(ctx,
		`UPDATE sessions SET disconnected_at = ? WHERE id = 'old-closed'`,
		now.Add(-200*24*time.Hour)); err != nil {
		t.Fatalf("backdate: %v", err)
	}

	n, err := repo.DeleteClosedOlderThan(ctx, now.Add(-100*24*time.Hour))
	if err != nil {
		t.Fatalf("DeleteClosedOlderThan: %v", err)
	}
	if n != 1 {
		t.Fatalf("pruned %d; want 1", n)
	}
	if _, err := repo.Get(ctx, "old-closed"); err == nil {
		t.Fatal("old-closed survived prune")
	}
	for _, id := range []string{"recent-closed", "live"} {
		if _, err := repo.Get(ctx, id); err != nil {
			t.Fatalf("%s wrongly pruned: %v", id, err)
		}
	}
}
