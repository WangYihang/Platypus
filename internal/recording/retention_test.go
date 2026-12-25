package recording

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/objstore/objstoretest"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/user"
)

// fakePolicy is a fixed recording switch and retention window.
type fakePolicy struct {
	enabled bool
	days    int
}

func (p fakePolicy) RecordingEnabled() bool      { return p.enabled }
func (p fakePolicy) RecordingRetentionDays() int { return p.days }

// seedProjectDB is seedProject on the backend the run targets (SQLite,
// or PostgreSQL with PLATYPUS_TEST_DB=postgres).
func seedProjectDB(t *testing.T) *storage.DB {
	t.Helper()
	db := storagetest.OpenDB(t)
	ctx := context.Background()
	if err := db.Users().Create(ctx, &user.User{ID: "u1", Username: "admin", PasswordHash: "hash", Role: user.RoleAdmin}); err != nil {
		t.Fatal(err)
	}
	if err := db.Projects().Create(ctx, &storage.Project{ID: "p1", Name: "P", Slug: "p", CreatedBy: "u1"}); err != nil {
		t.Fatal(err)
	}
	return db
}

// With recording turned off a session is not recorded: no row, no
// spool file, no cast.
func TestRecordingTurnedOff(t *testing.T) {
	ctx := context.Background()
	db := seedProjectDB(t)
	store, _ := objstore.NewLocal(t.TempDir())
	policy := &fakePolicy{enabled: false}
	m := NewWithStore(db, store, "recordings/", t.TempDir(), true).WithPolicy(policy)
	if m.Enabled() {
		t.Fatal("Enabled() with recording turned off")
	}
	sess, err := m.Begin(ctx, BeginInput{ProjectID: "p1", HostID: "h1", Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	sess.WriteOutput([]byte("secret\r\n"))
	sess.Finish(ctx, "")
	if sess.ID() != "" || sess.SpoolPath() != "" {
		t.Fatalf("turned-off session has id %q, spool %q", sess.ID(), sess.SpoolPath())
	}
	if n, err := db.TerminalRecordings().Count(ctx, storage.AllHosts(), storage.RecordingFilter{}); err != nil || n != 0 {
		t.Fatalf("rows = %d, %v; want 0", n, err)
	}

	// Turned back on, the next session is recorded again.
	policy.enabled = true
	sess, err = m.Begin(ctx, BeginInput{ProjectID: "p1", HostID: "h1", Cols: 80, Rows: 24})
	if err != nil || sess.ID() == "" {
		t.Fatalf("Begin after turning on = %q, %v", sess.ID(), err)
	}
	sess.Finish(ctx, "boom")
}

func testRetention(t *testing.T, store objstore.Store) {
	ctx := context.Background()
	db := seedProjectDB(t)
	rec := activity.New(db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })

	m := NewWithStore(db, store, "recordings/", t.TempDir(), true).WithPolicy(fakePolicy{enabled: true, days: 30})
	now := time.Now().UTC()
	for _, r := range []struct {
		id, status string
		age        time.Duration
	}{
		{"old-done", storage.RecordingStatusCompleted, 40 * 24 * time.Hour},
		{"old-failed-nocast", storage.RecordingStatusFailed, 45 * 24 * time.Hour},
		{"old-live", storage.RecordingStatusRecording, 60 * 24 * time.Hour},
		{"new-done", storage.RecordingStatusCompleted, time.Hour},
	} {
		if err := db.TerminalRecordings().Create(ctx, &storage.TerminalRecording{
			ID: r.id, ProjectID: "p1", HostID: "h1", FilePath: r.id + ".cast",
			Status: r.status, SizeBytes: 10, StartedAt: now.Add(-r.age),
		}); err != nil {
			t.Fatal(err)
		}
		if r.id == "old-failed-nocast" {
			continue // a cast that never reached the store
		}
		body := "{}\n"
		if _, err := store.Put(ctx, "recordings/"+r.id+".cast", strings.NewReader(body), int64(len(body)), objstore.PutOptions{}); err != nil {
			t.Fatal(err)
		}
	}

	res := NewReaper(m, nil).Sweep(ctx)
	if res.Count != 2 || res.Bytes != 20 || res.Projects["p1"] != 2 {
		t.Fatalf("sweep = %+v, want 2 recordings of p1", res)
	}
	for id, kept := range map[string]bool{"old-done": false, "old-failed-nocast": false, "old-live": true, "new-done": true} {
		_, err := db.TerminalRecordings().Get(ctx, id)
		if kept != (err == nil) {
			t.Errorf("row %s: kept=%v, err=%v", id, kept, err)
		}
		_, err = store.Stat(ctx, "recordings/"+id+".cast")
		if id != "old-failed-nocast" && kept != !errors.Is(err, objstore.ErrNotExist) {
			t.Errorf("cast %s: kept=%v, err=%v", id, kept, err)
		}
	}
	if again := NewReaper(m, nil).Sweep(ctx); again.Count != 0 {
		t.Fatalf("second sweep deleted %d", again.Count)
	}

	// One activity row for the sweep, none for the empty second one.
	rec.Close()
	rows, _, err := db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{Actions: []string{"recording.retention_delete"}})
	if err != nil || len(rows) != 1 {
		t.Fatalf("activity rows = %d, %v; want 1", len(rows), err)
	}
	var meta struct {
		Deleted       int `json:"deleted"`
		RetentionDays int `json:"retention_days"`
	}
	if err := json.Unmarshal([]byte(rows[0].Meta), &meta); err != nil || meta.Deleted != 2 || meta.RetentionDays != 30 {
		t.Fatalf("activity meta = %s, %v", rows[0].Meta, err)
	}
	if rows[0].ActorType != storage.ActorTypeSystem || rows[0].Outcome != storage.OutcomeSuccess {
		t.Fatalf("activity = %+v", rows[0])
	}
}

func TestRecordingRetentionLocalStore(t *testing.T) {
	l, err := objstore.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	testRetention(t, l)
}

func TestRecordingRetentionS3Store(t *testing.T) { testRetention(t, objstoretest.S3(t)) }

// Retention 0 keeps everything.
func TestRecordingRetentionOff(t *testing.T) {
	t.Run("keeps recordings", testRetentionOffKeeps)
	t.Run("no query and no activity", testRetentionOffIdle)
}

// testRetentionOffIdle sweeps a manager over a closed database: any
// query would fail and be recorded as an error activity row.
func testRetentionOffIdle(t *testing.T) {
	ctx := context.Background()
	auditDB := seedProjectDB(t)
	rec := activity.New(auditDB)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })

	db := seedProjectDB(t)
	_ = db.Close()
	store, _ := objstore.NewLocal(t.TempDir())
	m := NewWithStore(db, store, "recordings/", t.TempDir(), true).WithPolicy(fakePolicy{enabled: true, days: 0})
	if res := NewReaper(m, nil).Sweep(ctx); res.Count != 0 {
		t.Fatalf("retention 0 deleted %d", res.Count)
	}
	rec.Close()
	rows, _, err := auditDB.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{Actions: []string{"recording.retention_delete"}})
	if err != nil || len(rows) != 0 {
		t.Fatalf("activity rows = %d, %v; want 0", len(rows), err)
	}
}

func testRetentionOffKeeps(t *testing.T) {
	ctx := context.Background()
	db := seedProjectDB(t)
	store, _ := objstore.NewLocal(t.TempDir())
	m := NewWithStore(db, store, "recordings/", t.TempDir(), true).WithPolicy(fakePolicy{enabled: true})
	if err := db.TerminalRecordings().Create(ctx, &storage.TerminalRecording{
		ID: "ancient", ProjectID: "p1", HostID: "h1", FilePath: "ancient.cast",
		Status: storage.RecordingStatusCompleted, StartedAt: time.Now().Add(-1000 * 24 * time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	if res := NewReaper(m, nil).Sweep(ctx); res.Count != 0 {
		t.Fatalf("retention 0 deleted %d", res.Count)
	}
	if _, err := db.TerminalRecordings().Get(ctx, "ancient"); err != nil {
		t.Fatal(err)
	}
}
