package storage_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// ListFinishedBefore returns the finished recordings started before the
// cutoff, oldest first, never one still in progress (#519).
func TestRecordingsListFinishedBefore(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	p := seedProject(t, db, "rec", "Rec", seedUser(t, db, "alice", user.RoleAdmin))
	now := time.Now().UTC()
	for _, r := range []struct {
		id, status string
		age        time.Duration
	}{
		{"old-done", storage.RecordingStatusCompleted, 40 * 24 * time.Hour},
		{"older-failed", storage.RecordingStatusFailed, 50 * 24 * time.Hour},
		{"old-live", storage.RecordingStatusRecording, 60 * 24 * time.Hour},
		{"new-done", storage.RecordingStatusCompleted, time.Hour},
	} {
		if err := db.TerminalRecordings().Create(ctx, &storage.TerminalRecording{
			ID: r.id, ProjectID: p.ID, HostID: "h1", FilePath: r.id + ".cast",
			Status: r.status, StartedAt: now.Add(-r.age),
		}); err != nil {
			t.Fatal(err)
		}
	}
	cutoff := now.Add(-30 * 24 * time.Hour)
	got, err := db.TerminalRecordings().ListFinishedBefore(ctx, cutoff, 10)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, r := range got {
		ids = append(ids, r.ID)
	}
	if len(ids) != 2 || ids[0] != "older-failed" || ids[1] != "old-done" {
		t.Fatalf("ids = %v, want [older-failed old-done]", ids)
	}
	if got, _ := db.TerminalRecordings().ListFinishedBefore(ctx, cutoff, 1); len(got) != 1 {
		t.Fatalf("limit 1 returned %d rows", len(got))
	}
}

// Every order of the list walks all rows once, rows of equal value too,
// and a cursor does not resume another order.
func TestRecordingsListOrders(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	alice := seedUser(t, db, "alice", user.RoleAdmin)
	p := seedProject(t, db, "rec", "Rec", alice)
	host := seedHost(t, db, p.ID, "m1")
	at := time.Now().UTC().Truncate(time.Second)
	repo := db.TerminalRecordings()
	const total = 7
	for i := range total {
		if err := repo.Create(ctx, &storage.TerminalRecording{
			ID: fmt.Sprintf("r%d", i), ProjectID: p.ID, HostID: host.ID, UserID: alice.ID, FilePath: "x",
			Status: storage.RecordingStatusCompleted, StartedAt: at.Add(time.Duration(i/3) * time.Hour),
			DurationMs: int64(i / 2), SizeBytes: int64(i % 3),
		}); err != nil {
			t.Fatal(err)
		}
	}
	walk := func(f storage.RecordingFilter) (ids []string, first string) {
		t.Helper()
		f.ProjectID, f.Limit = p.ID, 2
		for {
			rows, next, err := repo.List(ctx, f)
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range rows {
				ids = append(ids, r.ID)
			}
			if first == "" {
				first = next
			}
			if f.Cursor = next; next == "" || len(ids) > total {
				return ids, first
			}
		}
	}
	up := []string{"r0", "r1", "r2", "r3", "r4", "r5", "r6"}
	down := slices.Clone(up)
	slices.Reverse(down)
	got, cursor := walk(storage.RecordingFilter{})
	if !slices.Equal(got, down) {
		t.Errorf("newest first: %v", got)
	}
	for _, by := range []string{"started_at", "duration"} {
		if got, _ := walk(storage.RecordingFilter{SortOpts: storage.SortOpts{Sort: by}}); !slices.Equal(got, up) {
			t.Errorf("%s: %v", by, got)
		}
		if got, _ := walk(storage.RecordingFilter{SortOpts: storage.SortOpts{Sort: by, Desc: true}}); !slices.Equal(got, down) {
			t.Errorf("%s desc: %v", by, got)
		}
	}
	if got, _ := walk(storage.RecordingFilter{SortOpts: storage.SortOpts{Sort: "size"}}); len(got) != total {
		t.Errorf("size: %v", got)
	}
	for _, q := range []string{"ALI", host.Hostname, "r%"} {
		want := total
		if q == "r%" {
			want = 0
		}
		if got, _ := walk(storage.RecordingFilter{Q: q}); len(got) != want {
			t.Errorf("q=%q: %v", q, got)
		}
	}
	_, _, err := repo.List(ctx, storage.RecordingFilter{
		SortOpts: storage.SortOpts{Sort: "size"}, PageOpts: storage.PageOpts{Cursor: cursor},
	})
	if !errors.Is(err, storage.ErrInvalidCursor) {
		t.Errorf("another order's cursor: %v", err)
	}
	if _, _, err = repo.List(ctx, storage.RecordingFilter{SortOpts: storage.SortOpts{Sort: "x"}}); !errors.Is(err, storage.ErrInvalidSort) {
		t.Errorf("unknown sort: %v", err)
	}
}

func TestHostNames(t *testing.T) {
	db := newTestDB(t)
	p := seedProject(t, db, "rec", "Rec", seedUser(t, db, "alice", user.RoleAdmin))
	a, b := seedHost(t, db, p.ID, "m1"), seedHost(t, db, p.ID, "m2")
	if _, err := db.ExecContext(context.Background(), `UPDATE hosts SET primary_alias = 'web' WHERE id = ?`, b.ID); err != nil {
		t.Fatal(err)
	}
	got, err := db.Hosts().Names(context.Background(), []string{a.ID, b.ID, "gone"})
	if err != nil || len(got) != 2 || got[a.ID] != a.Hostname || got[b.ID] != "web" {
		t.Fatalf("names = %v, %v", got, err)
	}
}
