package storage_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// queryPlan runs EXPLAIN QUERY PLAN and joins the detail rows so a
// test can assert which index a query seeks.
func queryPlan(t *testing.T, db *storage.DB, q string, args ...any) string {
	t.Helper()
	rows, err := db.QueryContext(context.Background(), q, args...)
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var details []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatalf("scan plan: %v", err)
		}
		details = append(details, detail)
	}
	return strings.Join(details, "; ")
}

// insertJob is a terse helper for the scaling tests.
func insertJob(t *testing.T, repo *storage.ResumableJobsRepo, projectID, id, method, state string, nextRunAt, finishedAt int64) {
	t.Helper()
	j := &storage.ResumableJob{
		ID: id, ProjectID: projectID, HostID: "h1", AgentID: "a1", PluginID: "pl", Method: method,
		RequestJSON: "{}", State: state, PauseMs: 5000, CreatedAt: 1, UpdatedAt: 1,
		NextRunAt: nextRunAt, FinishedAt: finishedAt,
	}
	if err := repo.Create(context.Background(), j); err != nil {
		t.Fatalf("create %s: %v", id, err)
	}
}

// TestListDue_ReadsOnlyDueRows proves a tick with thousands of parked
// `waiting` jobs reads only the handful that are actually due (#432):
// the due scan is bounded by the limit and seeks the partial index
// rather than scanning the whole table.
func TestListDue_ReadsOnlyDueRows(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	u := seedUser(t, db, "alice", user.RoleAdmin)
	p := seedProject(t, db, "prod", "Prod", u)
	repo := db.ResumableJobs()

	const far = int64(1_000_000_000_000) // parked well in the future
	const now = int64(10_000)
	// 3000 waiting jobs parked in the future — none due.
	for i := 0; i < 3000; i++ {
		insertJob(t, repo, p.ID, fmt.Sprintf("park-%d", i), fmt.Sprintf("m%d", i), storage.ResumableStateWaiting, far, 0)
	}
	// 5 running jobs due now.
	for i := 0; i < 5; i++ {
		insertJob(t, repo, p.ID, fmt.Sprintf("due-%d", i), fmt.Sprintf("due-m%d", i), storage.ResumableStateRunning, now-1, 0)
	}

	due, err := repo.ListDue(ctx, now, 8)
	if err != nil {
		t.Fatalf("ListDue: %v", err)
	}
	if len(due) != 5 {
		t.Fatalf("ListDue returned %d rows; want 5 due", len(due))
	}
	for _, j := range due {
		if !strings.HasPrefix(j.ID, "due-") {
			t.Fatalf("ListDue returned a parked row: %+v", j)
		}
	}

	// The limit caps rows read even when more are due.
	for i := 0; i < 20; i++ {
		insertJob(t, repo, p.ID, fmt.Sprintf("due2-%d", i), fmt.Sprintf("due2-m%d", i), storage.ResumableStateRunning, now-1, 0)
	}
	capped, err := repo.ListDue(ctx, now, 8)
	if err != nil {
		t.Fatalf("ListDue capped: %v", err)
	}
	if len(capped) != 8 {
		t.Fatalf("ListDue with limit 8 returned %d; want 8", len(capped))
	}

	// The plan seeks the partial due index and needs no sort step.
	if storage.OnPostgres() {
		return // EXPLAIN QUERY PLAN is SQLite's
	}
	plan := queryPlan(t, db, `
		EXPLAIN QUERY PLAN
		SELECT id, agent_id, state, next_run_at FROM resumable_jobs
		 WHERE state IN ('running','paused','waiting') AND next_run_at <= ?
		 ORDER BY next_run_at ASC LIMIT ?`, now, 8)
	if !strings.Contains(plan, "idx_resumable_jobs_active_due") {
		t.Fatalf("due scan plan = %q; want a seek on idx_resumable_jobs_active_due", plan)
	}
	if strings.Contains(plan, "SCAN resumable_jobs") || strings.Contains(plan, "TEMP B-TREE") {
		t.Fatalf("due scan plan = %q; want no full scan and no sort", plan)
	}
}

// TestPanelQuery_UsesAgentPluginMethodIndex proves the per-host/plugin/
// method panel query seeks its dedicated index (#432).
func TestPanelQuery_UsesAgentPluginMethodIndex(t *testing.T) {
	storage.SkipOnPostgres(t, "EXPLAIN QUERY PLAN is SQLite's")
	db := newTestDB(t)
	plan := queryPlan(t, db, `
		EXPLAIN QUERY PLAN
		SELECT id FROM resumable_jobs
		 WHERE agent_id = ? AND plugin_id = ? AND method = ?
		 ORDER BY created_at DESC, id DESC LIMIT ?`, "a1", "pl", "scan", 20)
	if !strings.Contains(plan, "idx_resumable_jobs_agent_plugin_method") {
		t.Fatalf("panel plan = %q; want a seek on idx_resumable_jobs_agent_plugin_method", plan)
	}
}

// TestDeleteFinishedOlderThan prunes only terminal rows past the
// cutoff, never active ones (#432 retention).
func TestDeleteFinishedOlderThan(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	u := seedUser(t, db, "alice", user.RoleAdmin)
	p := seedProject(t, db, "prod", "Prod", u)
	repo := db.ResumableJobs()

	insertJob(t, repo, p.ID, "old-done", "m1", storage.ResumableStateDone, 1, 100)
	insertJob(t, repo, p.ID, "old-failed", "m2", storage.ResumableStateFailed, 1, 150)
	insertJob(t, repo, p.ID, "new-done", "m3", storage.ResumableStateDone, 1, 5000)
	insertJob(t, repo, p.ID, "active", "m4", storage.ResumableStateWaiting, 9_999_999, 0)

	n, err := repo.DeleteFinishedOlderThan(ctx, 1000)
	if err != nil {
		t.Fatalf("DeleteFinishedOlderThan: %v", err)
	}
	if n != 2 {
		t.Fatalf("pruned %d; want 2 (the two finished before cutoff)", n)
	}
	for _, id := range []string{"old-done", "old-failed"} {
		if _, err := repo.Get(ctx, id); err == nil {
			t.Fatalf("%s survived the prune", id)
		}
	}
	for _, id := range []string{"new-done", "active"} {
		if _, err := repo.Get(ctx, id); err != nil {
			t.Fatalf("%s was wrongly pruned: %v", id, err)
		}
	}
}

// TestMarkWaitingAndWake covers the offline→waiting park and the
// connect wake that makes jobs due again (#432).
func TestMarkWaitingAndWake(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	u := seedUser(t, db, "alice", user.RoleAdmin)
	p := seedProject(t, db, "prod", "Prod", u)
	repo := db.ResumableJobs()

	insertJob(t, repo, p.ID, "j1", "scan", storage.ResumableStateRunning, 10, 0)

	ok, err := repo.MarkWaiting(ctx, "j1", "agent offline", 1_000_000, 500)
	if err != nil || !ok {
		t.Fatalf("MarkWaiting = %v, %v", ok, err)
	}
	got, _ := repo.Get(ctx, "j1")
	if got.State != storage.ResumableStateWaiting || got.NextRunAt != 1_000_000 || got.Error != "agent offline" {
		t.Fatalf("after MarkWaiting: %+v", got)
	}

	// Not due yet.
	if due, _ := repo.ListDue(ctx, 999_999, 0); len(due) != 0 {
		t.Fatalf("waiting job was due before its horizon")
	}

	woke, err := repo.WakeAgentJobs(ctx, "a1", 2000)
	if err != nil || woke != 1 {
		t.Fatalf("WakeAgentJobs = %d, %v; want 1", woke, err)
	}
	got, _ = repo.Get(ctx, "j1")
	if got.NextRunAt != 2000 || got.State != storage.ResumableStateWaiting {
		t.Fatalf("after wake: %+v", got)
	}
	if due, _ := repo.ListDue(ctx, 2000, 0); len(due) != 1 || due[0].ID != "j1" {
		t.Fatalf("woken job not due: %+v", due)
	}

	// Waking a different agent touches nothing.
	if woke, _ := repo.WakeAgentJobs(ctx, "other", 3000); woke != 0 {
		t.Fatalf("woke %d for an unrelated agent; want 0", woke)
	}
}
