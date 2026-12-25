package operations

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/resumable"
	"github.com/WangYihang/Platypus/internal/storage"
)

// doneInvoker finishes every job in one segment.
type doneInvoker struct{}

func (doneInvoker) InvokeSegment(context.Context, resumable.Segment) (*resumable.SegmentResult, error) {
	return &resumable.SegmentResult{Result: []byte(`{}`)}, nil
}

// scheduleFixture is the operations fixture with a real runner whose
// schedules start their jobs through ScheduledStart, and the activity
// log recorded.
type scheduleFixture struct {
	*fixture
	runner *resumable.Runner
	rec    *activity.Recorder
}

func newScheduleFixture(t *testing.T) *scheduleFixture {
	t.Helper()
	f := &scheduleFixture{fixture: newFixture(t)}
	f.runner = resumable.New(f.db, doneInvoker{}, nil,
		resumable.WithConfig(resumable.Config{DefaultPause: time.Millisecond}),
		resumable.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
	f.svc = New(Deps{DB: f.db, Resumable: f.runner})
	f.runner.SetScheduledStart(f.svc.ScheduledStart)
	if err := f.db.Hosts().SetAgentSupport(context.Background(), f.dbA.AgentID, &plugincompat.Advertisement{
		Features: []string{plugincompat.FeatureContinuation},
	}); err != nil {
		t.Fatal(err)
	}
	f.rec = activity.New(f.db)
	activity.SetRecorder(f.rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })
	return f
}

// schedule stores a due daily schedule on db-a created by userID.
func (f *scheduleFixture) schedule(t *testing.T, id, userID string) {
	t.Helper()
	now := time.Now().UnixMilli()
	if err := f.db.ResumableJobs().CreateSchedule(context.Background(), &storage.ResumableJobSchedule{
		ID: id, ProjectID: "A", AgentID: f.dbA.AgentID, PluginID: "p-" + id, Method: "m", RequestJSON: "{}",
		PauseMs: 1, Every: "daily", Enabled: true, NextRunAt: now - 1000, CreatedBy: userID, CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
}

func (f *scheduleFixture) tick(t *testing.T) {
	t.Helper()
	f.runner.Tick(context.Background())
	f.runner.Wait()
}

func (f *scheduleFixture) jobsOf(t *testing.T, scheduleID string) []*storage.ResumableJob {
	t.Helper()
	jobs, err := f.db.ResumableJobs().List(context.Background(), storage.AllHosts(), storage.ResumableJobFilter{ProjectID: "A", PluginID: "p-" + scheduleID})
	if err != nil {
		t.Fatal(err)
	}
	return jobs
}

// A firing runs as the schedule's creator, through the start
// operation: the job is theirs and the start is audited with origin
// "schedule".
func TestScheduleFiringRunsAsCreator(t *testing.T) {
	f := newScheduleFixture(t)
	op := f.callers["operator"]
	f.schedule(t, "s-ok", op.UserID)
	f.tick(t)

	jobs := f.jobsOf(t, "s-ok")
	if len(jobs) != 1 || jobs[0].CreatedBy != op.UserID || jobs[0].ScheduleID != "s-ok" {
		t.Fatalf("jobs = %+v", jobs)
	}
	sc, err := f.db.ResumableJobs().GetSchedule(context.Background(), "s-ok")
	if err != nil || !sc.Enabled || sc.DisabledReason != "" {
		t.Fatalf("schedule = %+v, %v", sc, err)
	}
	f.rec.Close()
	row := startRow(t, f.db, storage.OutcomeSuccess)
	if row.ActorUser != op.UserID || !strings.Contains(row.Meta, `"origin":"schedule"`) || !strings.Contains(row.Meta, `"schedule_id":"s-ok"`) {
		t.Fatalf("audit row = %+v", row)
	}
}

// A creator who lost access (no longer a member, a role without
// rpc:invoke, a deleted account, no creator at all) gets no job: the
// firing is refused and audited as denied, and the schedule is
// disabled with the reason.
func TestScheduleFiringReauthorizesCreator(t *testing.T) {
	f := newScheduleFixture(t)
	ctx := context.Background()
	op, viewer := f.callers["operator"], f.callers["viewer"]
	f.schedule(t, "s-removed", op.UserID)
	f.schedule(t, "s-viewer", viewer.UserID)
	f.schedule(t, "s-ghost", "u-gone")
	f.schedule(t, "s-nobody", "")
	if err := f.db.Projects().RemoveMember(ctx, "A", op.UserID); err != nil {
		t.Fatal(err)
	}
	f.tick(t)

	for id, reason := range map[string]string{
		"s-removed": "insufficient project role",
		"s-viewer":  "insufficient project role",
		"s-ghost":   "insufficient project role",
		"s-nobody":  "unauthenticated",
	} {
		if jobs := f.jobsOf(t, id); len(jobs) != 0 {
			t.Errorf("%s started %d jobs", id, len(jobs))
		}
		sc, err := f.db.ResumableJobs().GetSchedule(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if sc.Enabled || !strings.Contains(sc.DisabledReason, reason) || sc.LastRunAt == 0 {
			t.Errorf("%s = enabled %v, reason %q, last run %d; want disabled for %q", id, sc.Enabled, sc.DisabledReason, sc.LastRunAt, reason)
		}
	}
	f.rec.Close()
	if row := startRow(t, f.db, storage.OutcomeDenied); !strings.Contains(row.Meta, `"origin":"schedule"`) {
		t.Fatalf("denied row = %+v", row)
	}

	// A disabled schedule does not fire again.
	f.tick(t)
	if jobs := f.jobsOf(t, "s-removed"); len(jobs) != 0 {
		t.Fatalf("disabled schedule fired: %+v", jobs)
	}
}

// A schedule for all hosts is for those that its creator sees now; one for a
// host that they do not see stops, as one for a host that is gone.
func TestScheduleFiringOfALimit(t *testing.T) {
	f := newScheduleFixture(t)
	ctx, op := t.Context(), f.callers["operator"]
	web := mkTestHost(t, f.fixture, "A", "web", "ag-web")
	if err := f.db.Hosts().Approve(ctx, web.ID, "u-a-admin", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Hosts().SetAgentSupport(ctx, web.AgentID, &plugincompat.Advertisement{Features: []string{plugincompat.FeatureContinuation}}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.HostAnnotations().SetTag(ctx, web.ID, "A", "role", "web", "admin", 1); err != nil {
		t.Fatal(err)
	}
	f.schedule(t, "s-all", op.UserID)
	f.schedule(t, "s-hidden", op.UserID)
	for _, q := range []string{
		`UPDATE resumable_job_schedules SET agent_id = '' WHERE id = 's-all'`,
		`UPDATE project_members SET host_tags = '["role=web"]' WHERE user_id = '` + op.UserID + `'`,
	} {
		if _, err := f.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	f.tick(t)
	if jobs := f.jobsOf(t, "s-all"); len(jobs) != 1 || jobs[0].HostID != web.ID {
		t.Errorf("for all hosts: %+v", jobs)
	}
	if jobs := f.jobsOf(t, "s-hidden"); len(jobs) != 0 {
		t.Errorf("for the hidden host: %+v", jobs)
	}
	for id, on := range map[string]bool{"s-all": true, "s-hidden": false} {
		if sc, err := f.db.ResumableJobs().GetSchedule(ctx, id); err != nil || sc.Enabled != on {
			t.Errorf("%s = %+v, %v", id, sc, err)
		}
	}
}

// startRow returns a resumable_job.start row of project A with outcome.
func startRow(t *testing.T, db *storage.DB, outcome string) *storage.Activity {
	t.Helper()
	pid := "A"
	rows, _, err := db.Activities().List(context.Background(), storage.AllHosts(), storage.ActivityFilter{ProjectID: &pid, Actions: []string{"resumable_job.start"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.Outcome == outcome {
			return r
		}
	}
	t.Fatalf("no %s start row in %+v", outcome, rows)
	return nil
}
