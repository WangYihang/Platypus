package storage_test

import (
	"context"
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
