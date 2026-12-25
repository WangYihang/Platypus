package storage_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestResumableJobsRepo(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	u := seedUser(t, db, "alice", user.RoleAdmin)
	p := seedProject(t, db, "prod", "Prod", u)
	repo := db.ResumableJobs()

	mk := func(id, method, state string) *storage.ResumableJob {
		return &storage.ResumableJob{
			ID: id, ProjectID: p.ID, HostID: "h1", AgentID: "a1", PluginID: "pl", Method: method,
			RequestJSON: "{}", State: state, PauseMs: 5000, CreatedAt: 1, UpdatedAt: 1, NextRunAt: 1,
			ProgressTotal: 1 << 63, // clamped, not overflowed
		}
	}
	if err := repo.Create(ctx, mk("j1", "scan", storage.ResumableStateRunning)); err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(ctx, mk("j2", "scan", storage.ResumableStatePaused)); !errors.Is(err, storage.ErrActiveJobExists) {
		t.Fatalf("second active = %v", err)
	}
	// Terminal rows do not count against the one-active rule.
	if err := repo.Create(ctx, mk("j3", "scan", storage.ResumableStateDone)); err != nil {
		t.Fatal(err)
	}

	j, err := repo.Get(ctx, "j1")
	if err != nil {
		t.Fatal(err)
	}
	j.Token, j.Segments, j.Result = "t1", 1, []byte(`{"x":1}`)
	if ok, err := repo.UpdateActive(ctx, j, true); !ok || err != nil {
		t.Fatalf("update = %v, %v", ok, err)
	}
	if ok, err := repo.Cancel(ctx, "j1", time.UnixMilli(5)); !ok || err != nil {
		t.Fatalf("cancel = %v, %v", ok, err)
	}
	// A late segment write after cancel is discarded.
	j.Token = "t2"
	if ok, _ := repo.UpdateActive(ctx, j, true); ok {
		t.Fatal("update after cancel applied")
	}
	got, _ := repo.Get(ctx, "j1")
	if got.State != storage.ResumableStateCancelled || got.Token != "t1" || string(got.Result) != `{"x":1}` || got.FinishedAt != 5 {
		t.Fatalf("got = %+v", got)
	}
	if _, err := repo.Cancel(ctx, "missing", time.Now()); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("cancel missing = %v", err)
	}

	list, err := repo.List(ctx, storage.AllHosts(), storage.ResumableJobFilter{ProjectID: p.ID, State: storage.ResumableStateDone})
	if err != nil || len(list) != 1 || list[0].ID != "j3" || list[0].Result != nil {
		t.Fatalf("list = %v, %v", list, err)
	}
	if active, _ := repo.ListActive(ctx); len(active) != 0 {
		t.Fatalf("active = %d", len(active))
	}

	sc := &storage.ResumableJobSchedule{
		ID: "s1", ProjectID: p.ID, PluginID: "pl", Method: "scan", RequestJSON: "{}",
		Every: storage.ScheduleEveryDaily, Enabled: true, NextRunAt: 100, CreatedAt: 1,
	}
	if err := repo.CreateSchedule(ctx, sc); err != nil {
		t.Fatal(err)
	}
	if due, _ := repo.DueSchedules(ctx, time.UnixMilli(99)); len(due) != 0 {
		t.Fatalf("due early = %d", len(due))
	}
	if due, _ := repo.DueSchedules(ctx, time.UnixMilli(100)); len(due) != 1 {
		t.Fatalf("due = %d", len(due))
	}
	if err := repo.MarkScheduleFired(ctx, "s1", time.UnixMilli(100), 200, false); err != nil {
		t.Fatal(err)
	}
	if due, _ := repo.DueSchedules(ctx, time.UnixMilli(1000)); len(due) != 0 {
		t.Fatalf("disabled schedule due")
	}
	if err := repo.DeleteSchedule(ctx, "other-project", "s1"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("cross-project delete = %v", err)
	}
	if err := repo.DeleteSchedule(ctx, p.ID, "s1"); err != nil {
		t.Fatal(err)
	}
}
