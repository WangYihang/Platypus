package activity

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

type fakeRetention struct {
	audit    int
	jobs     int
	sessions int
	bulk     int
	alerts   int
	reports  int

	inspections int
}

func (f fakeRetention) AuditRetentionDays() int         { return f.audit }
func (f fakeRetention) ResumableJobRetentionDays() int  { return f.jobs }
func (f fakeRetention) ClosedSessionRetentionDays() int { return f.sessions }
func (f fakeRetention) BulkTaskRetentionDays() int      { return f.bulk }
func (f fakeRetention) AlertRetentionDays() int         { return f.alerts }
func (f fakeRetention) ReportRetentionDays() int        { return f.reports }
func (f fakeRetention) InspectionRetentionDays() int    { return f.inspections }

// TestReaper_SweepPrunesFinishedJobs proves the existing retention
// reaper also prunes finished resumable jobs per the setting,
// leaving active jobs and recent finished jobs alone. 0 days disables
// the sweep.
func TestReaper_SweepPrunesFinishedJobs(t *testing.T) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()

	admin := &user.User{ID: "u1", Username: "a", PasswordHash: "h", Role: user.RoleAdmin, CreatedAt: time.Now().UTC()}
	if err := db.Users().Create(ctx, admin); err != nil {
		t.Fatalf("user: %v", err)
	}
	proj := &storage.Project{ID: "p1", Name: "P", Slug: "p", CreatedAt: time.Now().UTC(), CreatedBy: admin.ID}
	if err := db.Projects().Create(ctx, proj); err != nil {
		t.Fatalf("project: %v", err)
	}
	repo := db.ResumableJobs()
	oldMs := time.Now().UTC().Add(-100 * 24 * time.Hour).UnixMilli()
	nowMs := time.Now().UTC().UnixMilli()
	mk := func(id, method, state string, finished int64) {
		j := &storage.ResumableJob{
			ID: id, ProjectID: proj.ID, HostID: "h", AgentID: "a", PluginID: "pl", Method: method,
			RequestJSON: "{}", State: state, PauseMs: 5000, CreatedAt: 1, UpdatedAt: 1, NextRunAt: 1, FinishedAt: finished,
		}
		if err := repo.Create(ctx, j); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
	}
	mk("old", "m1", storage.ResumableStateDone, oldMs)
	mk("recent", "m2", storage.ResumableStateDone, nowMs)
	mk("active", "m3", storage.ResumableStateRunning, 0)

	r := NewReaper(db, fakeRetention{audit: 0, jobs: 30}, slog.Default())
	r.sweep(ctx)

	if _, err := repo.Get(ctx, "old"); err == nil {
		t.Fatal("old finished job not pruned")
	}
	for _, id := range []string{"recent", "active"} {
		if _, err := repo.Get(ctx, id); err != nil {
			t.Fatalf("%s wrongly pruned: %v", id, err)
		}
	}

	// Disabled retention (0) leaves even old finished jobs in place.
	mk("old2", "m4", storage.ResumableStateFailed, oldMs)
	r0 := NewReaper(db, fakeRetention{audit: 0, jobs: 0}, slog.Default())
	r0.sweep(ctx)
	if _, err := repo.Get(ctx, "old2"); err != nil {
		t.Fatalf("retention disabled but old2 pruned: %v", err)
	}
}

// Finished bulk tasks are kept forever by default and pruned once an
// admin sets a limit; unfinished ones never are.
func TestReaper_SweepPrunesFinishedBulkTasks(t *testing.T) {
	t.Setenv(cryptobox.EnvVar, strings.Repeat("5a", 32))
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	uid, err := storage.EnsureSystemUser(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	proj, err := storage.EnsureDefaultProject(ctx, db, uid)
	if err != nil {
		t.Fatal(err)
	}
	for id, ended := range map[string]time.Duration{"old": 100 * 24 * time.Hour, "recent": time.Hour, "open": 0} {
		if err := db.BulkTasks().Create(ctx, &storage.BulkTask{ID: id, ProjectID: proj.ID, Kind: "exec", Title: "x", Request: "{}", MaxConcurrency: 1, CreatedBy: uid, CreatedAt: 1},
			"", []*storage.BulkTaskHost{{HostID: "h", AgentID: "a"}}); err != nil {
			t.Fatal(err)
		}
		if ended > 0 {
			if _, _, err := db.BulkTasks().CloseQueued(ctx, storage.AllHosts(), id, storage.BulkCancelled, "", "", "", time.Now().Add(-ended)); err != nil {
				t.Fatal(err)
			}
		}
	}
	left := func() (n int) {
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM bulk_tasks`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	NewReaper(db, fakeRetention{}, slog.Default()).sweep(ctx)
	if n := left(); n != 3 {
		t.Fatalf("%d tasks left with retention off, want 3", n)
	}
	NewReaper(db, fakeRetention{bulk: 30}, slog.Default()).sweep(ctx)
	if _, err := db.BulkTasks().Get(ctx, storage.AllHosts(), "old"); !errors.Is(err, storage.ErrNotFound) || left() != 2 {
		t.Errorf("old task: %v, %d left; want it gone and 2 left", err, left())
	}
}

// TestReaper_SweepPrunesHostReports: reports older than the setting are
// deleted; with 0, the default, all are kept.
func TestReaper_SweepPrunesHostReports(t *testing.T) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx, now := context.Background(), time.Now()
	owner := &user.User{ID: "u-1", Username: "u1", PasswordHash: "x", Role: user.RoleAdmin, CreatedAt: now}
	if err := db.Users().Create(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if err := db.Projects().Create(ctx, &storage.Project{ID: "p-1", Slug: "p-1", Name: "p-1", CreatedAt: now, CreatedBy: owner.ID}); err != nil {
		t.Fatal(err)
	}
	host, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{ProjectID: "p-1", Fingerprint: "f", Hostname: "h"})
	if err != nil {
		t.Fatal(err)
	}
	for id, days := range map[string]int{"old": 40, "new": 20} {
		if err := db.HostReports().Create(ctx, &storage.HostReport{ID: id, ProjectID: "p-1", HostID: host.ID, CreatedAtMs: now.AddDate(0, 0, -days).UnixMilli(), Payload: []byte("{}")}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ days, left int }{{0, 2}, {30, 1}} {
		NewReaper(db, fakeRetention{reports: tc.days}, slog.Default()).sweep(ctx)
		if _, _, total, err := db.HostReports().List(ctx, host.ID, storage.PageOpts{}); err != nil || total != tc.left {
			t.Errorf("%d days: %d reports left, want %d (%v)", tc.days, total, tc.left, err)
		}
	}
}
