package storage

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

func mkScript(t *testing.T, db *DB, projectID string, at time.Time) *Script {
	t.Helper()
	s := &Script{
		ProjectID: projectID, Name: "Clean", Text: "rm /tmp/hunter2", Interpreter: "bash", TimeoutSec: 300, UpdatedBy: "alice", TokenID: "tok",
		Schedule: Schedule{Every: EveryDay, At: "03:00", TimeZone: "UTC"}, NextRunAt: at.UnixMilli(),
	}
	if err := db.Scripts().Create(context.Background(), s, 2, at.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	return s
}

func getScript(t *testing.T, db *DB, id string) *Script {
	t.Helper()
	s, err := db.Scripts().Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// The text is sealed, an outdated copy overwrites nothing, and a save keeps
// the time of the next run only while the schedule does.
func TestScriptSaves(t *testing.T) {
	db, pid := openBulkDB(t)
	ctx, repo, now := context.Background(), db.Scripts(), time.UnixMilli(1_700_000_000_000)
	s := mkScript(t, db, pid, now)
	var body string
	if err := db.QueryRowContext(ctx, `SELECT body FROM scripts`).Scan(&body); err != nil || body == "" || body == s.Text {
		t.Errorf("stored text %q, %v; want it sealed", body, err)
	}
	mine, old := getScript(t, db, s.ID), getScript(t, db, s.ID)
	if mine.Text != s.Text || mine.Schedule != s.Schedule || mine.CreatedBy != "alice" {
		t.Errorf("read %+v", mine)
	}
	mine.Text, mine.UpdatedBy, mine.TokenID, mine.NextRunAt = "true", "bob", "", 7
	if err := repo.Update(ctx, mine, now); err != nil {
		t.Fatal(err)
	}
	if err := repo.Update(ctx, old, now); !errors.Is(err, ErrScriptChanged) {
		t.Errorf("saving an outdated copy: %v", err)
	}
	if got := getScript(t, db, s.ID); got.Text != "true" || got.UpdatedBy != "bob" || got.TokenID != "" || got.NextRunAt != now.UnixMilli() {
		t.Errorf("after the save %+v", got)
	}
	mine.Schedule.At, mine.NextRunAt = "04:00", 9
	if err := repo.Update(ctx, mine, now); err != nil || getScript(t, db, s.ID).NextRunAt != 9 {
		t.Errorf("a new time does not count: %v", err)
	}

	mkScript(t, db, pid, now)
	if err := repo.Create(ctx, &Script{ProjectID: pid, Interpreter: "sh"}, 2, now); !errors.Is(err, ErrTooManyScripts) {
		t.Errorf("a third of two scripts: %v", err)
	}
}

// Of two servers one starts a due run, and neither once the script was saved.
func TestScriptAdvance(t *testing.T) {
	db, pid := openBulkDB(t)
	ctx, repo, now := context.Background(), db.Scripts(), time.UnixMilli(1_700_000_000_000)
	s := mkScript(t, db, pid, now)
	if due, err := repo.Due(ctx, now.Add(-time.Second)); err != nil || len(due) != 0 {
		t.Errorf("due too early: %v, %v", due, err)
	}
	due, err := repo.Due(ctx, now)
	if err != nil || len(due) != 1 {
		t.Fatalf("due: %v, %v", due, err)
	}
	next := now.Add(24 * time.Hour)
	for i, want := range []bool{true, false} {
		if won, err := repo.Advance(ctx, due[0], next); err != nil || won != want {
			t.Errorf("server %d: %v, %v, want %v", i, won, err, want)
		}
	}
	if err := repo.Skip(ctx, s, ScriptSkippedOverlap, now.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if got := getScript(t, db, s.ID); got.NextRunAt != next.UnixMilli() || got.Skipped != ScriptSkippedOverlap || got.SkippedAt != now.UnixMilli() {
		t.Errorf("after a skip %+v", got)
	}
	if err := repo.Stop(ctx, s, now); err != nil {
		t.Fatal(err)
	}
	stopped := getScript(t, db, s.ID)
	if stopped.StoppedAt != now.UnixMilli() || stopped.NextRunAt != 0 || stopped.Schedule.Every == "" {
		t.Errorf("stopped %+v", stopped)
	}
	stopped.NextRunAt = next.UnixMilli()
	if err := repo.Update(ctx, stopped, now); err != nil {
		t.Fatal(err)
	}
	if got := getScript(t, db, s.ID); got.StoppedAt != 0 || got.NextRunAt != next.UnixMilli() || got.Skipped != "" {
		t.Errorf("saved again %+v", got)
	}
	// s is outdated now.
	if won, err := repo.Advance(ctx, &Script{ID: s.ID, Revision: s.Revision, NextRunAt: next.UnixMilli()}, now); err != nil || won {
		t.Errorf("an outdated script advanced: %v, %v", won, err)
	}
}

func mkScriptRun(t *testing.T, db *DB, pid, id, script string, scheduled bool, at int64, stopAfter int, hosts ...string) {
	t.Helper()
	rows := make([]*BulkTaskHost, len(hosts))
	for i, state := range hosts {
		rows[i] = &BulkTaskHost{HostID: fmt.Sprint(i), AgentID: fmt.Sprint(i), State: state}
	}
	if err := db.BulkTasks().Create(context.Background(), &BulkTask{
		ID: id, ProjectID: pid, Kind: "exec", MaxConcurrency: 2, StopAfter: stopAfter, ScriptID: script, Scheduled: scheduled, CreatedAt: at,
	}, "", rows); err != nil {
		t.Fatal(err)
	}
}

// Only scheduled runs that ended are dropped, the oldest first.
func TestScriptRuns(t *testing.T) {
	db, pid := openBulkDB(t)
	ctx, repo := context.Background(), db.BulkTasks()
	for i := range int64(4) {
		mkScriptRun(t, db, pid, fmt.Sprintf("night%d", i), "s1", true, i+1, 0, BulkSucceeded)
	}
	mkScriptRun(t, db, pid, "open", "s1", true, 1, 0, "")
	mkScriptRun(t, db, pid, "hand", "s1", false, 1, 0, BulkFailed)
	mkScriptRun(t, db, pid, "other", "s2", true, 1, 0, BulkFailed)
	if err := repo.KeepScheduled(ctx, "s1", 2); err != nil {
		t.Fatal(err)
	}
	tasks, _, err := repo.List(ctx, AllHosts(), BulkTaskFilter{ProjectID: pid, Kinds: []string{"exec"}, ScriptID: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, x := range tasks {
		ids = append(ids, x.ID)
	}
	if want := []string{"night3", "night2", "open", "hand"}; !slices.Equal(ids, want) {
		t.Errorf("kept %v, want %v", ids, want)
	}
	latest, err := repo.LatestOfScripts(ctx, AllHosts(), []string{"s1", "s2", "s3"})
	if err != nil || len(latest) != 2 || latest["s1"].ID != "night3" || latest["s2"].Counts[BulkFailed] != 1 {
		t.Errorf("latest %+v, %v", latest, err)
	}
	if last, err := repo.LastScheduled(ctx, "s1"); err != nil || last.ID != "night3" || !last.Scheduled {
		t.Errorf("last scheduled %+v, %v", last, err)
	}
	if last, err := repo.LastScheduled(ctx, "s3"); err != nil || last != nil {
		t.Errorf("last scheduled of none %+v, %v", last, err)
	}
	for script, want := range map[string]bool{"s1": true, "s2": false} {
		if got, err := repo.ScriptRuns(ctx, script); err != nil || got != want {
			t.Errorf("%s runs: %v, %v", script, got, err)
		}
	}
}

// Failed and unknown hosts stop a task, offline ones do not. What runs goes on.
func TestBulkStopAfter(t *testing.T) {
	db, pid := openBulkDB(t)
	ctx, repo, now := context.Background(), db.BulkTasks(), time.Now()
	mkScriptRun(t, db, pid, "t1", "", false, now.UnixMilli(), 2, "", "", "", "", "")
	settle := func(h *BulkTaskHost, state string) {
		t.Helper()
		h.State = state
		if _, _, err := repo.Settle(ctx, h, now); err != nil {
			t.Fatal(err)
		}
	}
	first := claimAll(t, db, "t1", "s/1")
	settle(first[0], BulkOffline)
	settle(first[1], BulkFailed)
	second := claimAll(t, db, "t1", "s/1")
	if len(second) != 2 {
		t.Fatalf("one failure stopped it: claimed %d", len(second))
	}
	if _, err := repo.SettleLost(ctx, "s/1", time.Time{}, now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	task, err := repo.Get(ctx, AllHosts(), "t1")
	if err != nil || task.StopAfter != 2 || task.FinishedAt == 0 || task.Codes[BulkCodeStopped] != 1 || task.CancelledAt != 0 {
		t.Errorf("after the second: %+v, %v", task, err)
	}
	if h, _ := repo.Host(ctx, AllHosts(), "t1", 4); h.State != BulkCancelled {
		t.Errorf("the last host is %s", h.State)
	}
}
