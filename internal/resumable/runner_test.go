package resumable

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// --- fakes ---

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type fakePresence struct {
	mu      sync.Mutex
	offline map[string]bool
}

func (p *fakePresence) Online(agentID string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.offline[agentID]
}

func (p *fakePresence) set(agentID string, online bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.offline == nil {
		p.offline = map[string]bool{}
	}
	p.offline[agentID] = !online
}

// fakeInvoker simulates a plugin that needs `total` segments. Segment
// k (1-based) returns token "t<k>" until the last one. The cumulative
// result is {"items": k}. Hooks let tests inject failures.
type fakeInvoker struct {
	mu    sync.Mutex
	total int
	calls []Segment
	// fail, when set, is consulted before each call; a non-nil error
	// is returned instead of a result.
	fail func(call int, seg Segment) error
	// block, when set, makes the call wait until ctx is done.
	block bool
	// started is signalled when a blocking call begins.
	started chan struct{}
}

func (f *fakeInvoker) InvokeSegment(ctx context.Context, seg Segment) (*SegmentResult, error) {
	f.mu.Lock()
	f.calls = append(f.calls, seg)
	n := len(f.calls)
	fail, block := f.fail, f.block
	f.mu.Unlock()
	if block {
		if f.started != nil {
			f.started <- struct{}{}
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if fail != nil {
		if err := fail(n, seg); err != nil {
			return nil, err
		}
	}
	k := 1
	if seg.Token != "" {
		if _, err := fmt.Sscanf(seg.Token, "t%d", &k); err != nil {
			return nil, &PluginError{Msg: "bad token " + seg.Token}
		}
		k++
	}
	res, _ := json.Marshal(map[string]int{"items": k})
	out := &SegmentResult{Result: res}
	if k < f.total {
		out.Continuation = &Continuation{
			Token:    fmt.Sprintf("t%d", k),
			Progress: &Progress{Done: uint64(k), Total: uint64(f.total), Note: "seg"},
		}
	}
	return out, nil
}

func (f *fakeInvoker) tokens() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.calls))
	for i, c := range f.calls {
		out[i] = c.Token
	}
	return out
}

// --- fixture ---

type fixture struct {
	db       *storage.DB
	clock    *fakeClock
	presence *fakePresence
	inv      *fakeInvoker
	r        *Runner
	project  string
	hostID   string
	agentID  string
}

func newFixture(t *testing.T, total int) *fixture {
	t.Helper()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	u := &user.User{ID: "u1", Username: "alice", PasswordHash: "x", Role: user.RoleAdmin, CreatedAt: time.Now()}
	if err := db.Users().Create(ctx, u); err != nil {
		t.Fatalf("user: %v", err)
	}
	p := &storage.Project{ID: "p1", Name: "P", Slug: "p", CreatedAt: time.Now(), CreatedBy: u.ID}
	if err := db.Projects().Create(ctx, p); err != nil {
		t.Fatalf("project: %v", err)
	}
	h, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: p.ID, MachineID: "m1", Fingerprint: "fp1", Hostname: "h1",
		SeenAt: time.Now(), AgentID: "agent-1", InitialApproval: storage.HostApprovalApproved,
	})
	if err != nil {
		t.Fatalf("host: %v", err)
	}
	// A current agent: it advertises the continuation feature.
	if err := db.Hosts().SetAgentSupport(ctx, "agent-1", &plugincompat.Advertisement{
		Features: []string{plugincompat.FeatureContinuation},
	}); err != nil {
		t.Fatalf("agent support: %v", err)
	}
	f := &fixture{
		db:       db,
		clock:    &fakeClock{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
		presence: &fakePresence{},
		inv:      &fakeInvoker{total: total},
		project:  p.ID,
		hostID:   h.ID,
		agentID:  "agent-1",
	}
	f.r = New(db, f.inv, f.presence,
		WithClock(f.clock),
		WithConfig(Config{MaxConsecutiveFailures: 3, RetryBackoff: 30 * time.Second}),
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
	)
	return f
}

func (f *fixture) start(t *testing.T) *storage.ResumableJob {
	t.Helper()
	j, err := f.r.Start(context.Background(), StartRequest{
		ProjectID: f.project, HostID: f.hostID, AgentID: f.agentID,
		PluginID: "com.example.scan", Method: "scan", Request: []byte(`{"root":"/srv"}`),
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	return j
}

// step runs one tick and waits for the segments it dispatched.
func (f *fixture) step() {
	f.r.Tick(context.Background())
	f.r.Wait()
}

func (f *fixture) job(t *testing.T, id string) *storage.ResumableJob {
	t.Helper()
	j, err := f.db.ResumableJobs().Get(context.Background(), id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	return j
}

// --- tests ---

func TestRunner_MultiSegmentCompletion(t *testing.T) {
	t.Parallel()
	f := newFixture(t, 3)
	var hooked *storage.ResumableJob
	f.r.RegisterCompletionHook("com.example.scan", "scan", func(_ context.Context, j *storage.ResumableJob) error {
		hooked = j
		return nil
	})
	j := f.start(t)

	f.step() // segment 1
	got := f.job(t, j.ID)
	if got.State != storage.ResumableStateRunning || got.Token != "t1" || got.Segments != 1 {
		t.Fatalf("after seg1: %+v", got)
	}
	if got.ProgressDone != 1 || got.ProgressTotal != 3 || got.ProgressNote != "seg" {
		t.Fatalf("progress: %+v", got)
	}

	// The pause (default 5 s) must elapse before segment 2.
	f.step()
	if n := len(f.inv.tokens()); n != 1 {
		t.Fatalf("segment ran before the pause elapsed: %d calls", n)
	}
	f.clock.Advance(5 * time.Second)
	f.step() // segment 2
	f.clock.Advance(5 * time.Second)
	f.step() // segment 3 (final)

	got = f.job(t, j.ID)
	if got.State != storage.ResumableStateDone || got.Segments != 3 || got.Token != "" || got.FinishedAt == 0 {
		t.Fatalf("final: %+v", got)
	}
	if string(got.Result) != `{"items":3}` {
		t.Fatalf("result = %s", got.Result)
	}
	if got.ProgressDone != 3 {
		t.Fatalf("progress done = %d", got.ProgressDone)
	}
	want := []string{"", "t1", "t2"}
	if toks := f.inv.tokens(); fmt.Sprint(toks) != fmt.Sprint(want) {
		t.Fatalf("tokens = %v, want %v", toks, want)
	}
	if hooked == nil || string(hooked.Result) != `{"items":3}` {
		t.Fatalf("completion hook not run with final result: %+v", hooked)
	}
	// The request is stored and sent without a continuation key.
	if string(f.inv.calls[0].Request) != `{"root":"/srv"}` {
		t.Fatalf("request = %s", f.inv.calls[0].Request)
	}
}

func TestRunner_OneActiveJobPerAgentPluginMethod(t *testing.T) {
	t.Parallel()
	f := newFixture(t, 2)
	f.start(t)
	_, err := f.r.Start(context.Background(), StartRequest{
		ProjectID: f.project, HostID: f.hostID, AgentID: f.agentID, PluginID: "com.example.scan", Method: "scan",
	})
	if !errors.Is(err, storage.ErrActiveJobExists) {
		t.Fatalf("second start err = %v, want ErrActiveJobExists", err)
	}
	// A different method on the same plugin is independent.
	if _, err := f.r.Start(context.Background(), StartRequest{
		ProjectID: f.project, HostID: f.hostID, AgentID: f.agentID, PluginID: "com.example.scan", Method: "other",
	}); err != nil {
		t.Fatalf("other method: %v", err)
	}
}

func TestRunner_Cancel(t *testing.T) {
	t.Parallel()
	f := newFixture(t, 5)
	j := f.start(t)
	f.step() // segment 1
	ok, err := f.r.Cancel(context.Background(), j.ID)
	if err != nil || !ok {
		t.Fatalf("cancel = %v, %v", ok, err)
	}
	f.clock.Advance(time.Minute)
	f.step()
	got := f.job(t, j.ID)
	if got.State != storage.ResumableStateCancelled || got.FinishedAt == 0 {
		t.Fatalf("state = %+v", got)
	}
	if n := len(f.inv.tokens()); n != 1 {
		t.Fatalf("segments after cancel: %d calls", n)
	}
	// Cancelling again is a no-op; a new job may start now.
	if ok, err := f.r.Cancel(context.Background(), j.ID); ok || err != nil {
		t.Fatalf("second cancel = %v, %v", ok, err)
	}
	if _, err := f.r.Cancel(context.Background(), "nope"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("unknown cancel err = %v", err)
	}
	f.start(t)
}

func TestRunner_CancelAbortsInflightSegment(t *testing.T) {
	t.Parallel()
	f := newFixture(t, 5)
	f.inv.block = true
	f.inv.started = make(chan struct{}, 1)
	j := f.start(t)
	f.r.Tick(context.Background())
	<-f.inv.started
	if _, err := f.r.Cancel(context.Background(), j.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	f.r.Wait() // returns because the segment's context was cancelled
	got := f.job(t, j.ID)
	if got.State != storage.ResumableStateCancelled || got.Segments != 0 {
		t.Fatalf("state = %+v", got)
	}
}

func TestRunner_AgentOfflineThenBack(t *testing.T) {
	t.Parallel()
	f := newFixture(t, 3)
	j := f.start(t)
	f.step() // segment 1 → token t1

	// Agent goes offline: the due job parks as waiting, not
	// retried every tick.
	f.presence.set(f.agentID, false)
	f.clock.Advance(5 * time.Second)
	f.step()
	got := f.job(t, j.ID)
	if got.State != storage.ResumableStateWaiting || got.Token != "t1" {
		t.Fatalf("offline: %+v", got)
	}
	// Plain ticks, even long past the pause, never dial an offline
	// agent and leave the job parked (it's woken by connect, not by
	// polling).
	f.clock.Advance(time.Hour)
	f.step()
	if n := len(f.inv.tokens()); n != 1 {
		t.Fatalf("invoked an offline agent: %d calls", n)
	}
	if st := f.job(t, j.ID).State; st != storage.ResumableStateWaiting {
		t.Fatalf("still-offline job state = %s; want waiting", st)
	}

	// The invoker can also discover the agent is gone (race with the
	// presence check): the connect wake makes the job due, the segment
	// hits ErrAgentOffline, and it parks again — token kept, no failure.
	f.presence.set(f.agentID, true)
	f.inv.fail = func(call int, _ Segment) error {
		if call == 2 {
			return ErrAgentOffline
		}
		return nil
	}
	f.r.WakeAgent(f.agentID)
	f.step()
	got = f.job(t, j.ID)
	if got.State != storage.ResumableStateWaiting || got.Token != "t1" || got.ConsecutiveFailures != 0 {
		t.Fatalf("invoker offline: %+v", got)
	}

	// Back online for real: the connect wake resumes from t1, not from
	// scratch.
	f.r.WakeAgent(f.agentID)
	f.step() // segment 2
	f.clock.Advance(5 * time.Second)
	f.step() // segment 3
	got = f.job(t, j.ID)
	if got.State != storage.ResumableStateDone || got.Segments != 3 {
		t.Fatalf("final: %+v", got)
	}
	want := []string{"", "t1", "t1", "t2"}
	if toks := f.inv.tokens(); fmt.Sprint(toks) != fmt.Sprint(want) {
		t.Fatalf("tokens = %v, want %v", toks, want)
	}
}

// TestRunner_WaitingJobsParkedUntilWake proves offline jobs park as
// waiting (no per-tick dials) and a reconnect wake resumes them all
// promptly.
func TestRunner_WaitingJobsParkedUntilWake(t *testing.T) {
	t.Parallel()
	f := newFixture(t, 100) // never completes; stays running between segments
	ctx := context.Background()
	var ids []string
	for _, m := range []string{"scan", "m2", "m3"} {
		j, err := f.r.Start(ctx, StartRequest{
			ProjectID: f.project, HostID: f.hostID, AgentID: f.agentID,
			PluginID: "com.example.scan", Method: m, Request: []byte(`{"root":"/srv"}`),
		})
		if err != nil {
			t.Fatalf("start %s: %v", m, err)
		}
		ids = append(ids, j.ID)
	}
	f.step() // segment 1 for all three
	for _, id := range ids {
		if st := f.job(t, id).State; st != storage.ResumableStateRunning {
			t.Fatalf("job %s not running after seg1: %s", id, st)
		}
	}
	callsAfterSeg1 := len(f.inv.tokens())

	// Agent offline: the due jobs park as waiting.
	f.presence.set(f.agentID, false)
	f.clock.Advance(5 * time.Second)
	f.step()
	for _, id := range ids {
		if st := f.job(t, id).State; st != storage.ResumableStateWaiting {
			t.Fatalf("job %s not waiting while offline: %s", id, st)
		}
	}
	// Time passes but less than the safety horizon: still no dials.
	f.clock.Advance(time.Minute)
	f.step()
	if n := len(f.inv.tokens()); n != callsAfterSeg1 {
		t.Fatalf("parked jobs were dialled: %d extra calls", n-callsAfterSeg1)
	}

	// Reconnect wakes them; the next tick dispatches all three.
	f.presence.set(f.agentID, true)
	f.r.WakeAgent(f.agentID)
	f.step()
	if n := len(f.inv.tokens()); n != callsAfterSeg1+len(ids) {
		t.Fatalf("wake didn't resume all jobs: %d calls, want %d", n, callsAfterSeg1+len(ids))
	}
}

func TestRunner_PluginErrorMidJob(t *testing.T) {
	t.Parallel()
	f := newFixture(t, 4)
	f.inv.fail = func(call int, _ Segment) error {
		if call == 2 {
			return &PluginError{Msg: "wasm error: unreachable"}
		}
		return nil
	}
	j := f.start(t)
	f.step()
	f.clock.Advance(5 * time.Second)
	f.step()
	got := f.job(t, j.ID)
	if got.State != storage.ResumableStateFailed || got.Error != "wasm error: unreachable" || got.FinishedAt == 0 {
		t.Fatalf("state = %+v", got)
	}
	// The last good cumulative result is kept.
	if string(got.Result) != `{"items":1}` {
		t.Fatalf("result = %s", got.Result)
	}
	f.clock.Advance(time.Minute)
	f.step()
	if n := len(f.inv.tokens()); n != 2 {
		t.Fatalf("failed job kept running: %d calls", n)
	}
}

func TestRunner_TransientErrorsRetryThenFail(t *testing.T) {
	t.Parallel()
	f := newFixture(t, 3)
	f.inv.fail = func(call int, _ Segment) error {
		if call >= 2 {
			return errors.New("yamux: stream reset")
		}
		return nil
	}
	j := f.start(t)
	f.step()
	for range 3 {
		f.clock.Advance(30 * time.Second)
		f.step()
	}
	got := f.job(t, j.ID)
	if got.State != storage.ResumableStateFailed || got.ConsecutiveFailures != 3 {
		t.Fatalf("state = %+v", got)
	}

	// One transient error followed by success resets the counter.
	f2 := newFixture(t, 2)
	f2.inv.fail = func(call int, _ Segment) error {
		if call == 1 {
			return errors.New("timeout")
		}
		return nil
	}
	j2 := f2.start(t)
	f2.step()
	if got := f2.job(t, j2.ID); got.State != storage.ResumableStatePaused || got.ConsecutiveFailures != 1 {
		t.Fatalf("after transient: %+v", got)
	}
	f2.step() // backoff not elapsed
	if n := len(f2.inv.tokens()); n != 1 {
		t.Fatalf("retried before backoff: %d", n)
	}
	f2.clock.Advance(30 * time.Second)
	f2.step()
	f2.clock.Advance(5 * time.Second)
	f2.step()
	if got := f2.job(t, j2.ID); got.State != storage.ResumableStateDone || got.ConsecutiveFailures != 0 {
		t.Fatalf("final: %+v", got)
	}
}

func TestRunner_PanicIsAFailedSegment(t *testing.T) {
	t.Parallel()
	f := newFixture(t, 1)
	f.inv.fail = func(int, Segment) error { panic("unexpected answer") }
	j := f.start(t)
	f.step()
	if got := f.job(t, j.ID); got.State != storage.ResumableStatePaused || got.ConsecutiveFailures != 1 {
		t.Fatalf("job = %+v", got)
	}
}

func TestRunner_MaxSegmentsGuard(t *testing.T) {
	t.Parallel()
	f := newFixture(t, 1000)
	f.r.cfg.MaxSegments = 2
	j := f.start(t)
	f.step()
	f.clock.Advance(5 * time.Second)
	f.step()
	if got := f.job(t, j.ID); got.State != storage.ResumableStateFailed {
		t.Fatalf("state = %+v", got)
	}
}

func TestRunner_ScheduleFiring(t *testing.T) {
	t.Parallel()
	f := newFixture(t, 2)
	ctx := context.Background()
	start := f.clock.Now()
	sc := &storage.ResumableJobSchedule{
		ID: "s1", ProjectID: f.project, AgentID: f.agentID, PluginID: "com.example.scan", Method: "scan",
		RequestJSON: `{"root":"/srv"}`, PauseMs: 1000, Every: storage.ScheduleEveryDaily, Enabled: true,
		NextRunAt: start.Add(time.Hour).UnixMilli(), CreatedAt: start.UnixMilli(),
	}
	if err := f.db.ResumableJobs().CreateSchedule(ctx, sc); err != nil {
		t.Fatalf("create schedule: %v", err)
	}
	// A project-wide one-off schedule (agent_id "") targets every
	// approved host with an agent.
	once := &storage.ResumableJobSchedule{
		ID: "s2", ProjectID: f.project, PluginID: "com.example.scan", Method: "other",
		RequestJSON: `{}`, PauseMs: 1000, Every: storage.ScheduleEveryOnce, Enabled: true,
		NextRunAt: start.Add(time.Hour).UnixMilli(), CreatedAt: start.UnixMilli(),
	}
	if err := f.db.ResumableJobs().CreateSchedule(ctx, once); err != nil {
		t.Fatalf("create schedule: %v", err)
	}

	f.step()
	if jobs, _ := f.db.ResumableJobs().List(ctx, storage.AllHosts(), storage.ResumableJobFilter{ProjectID: f.project}); len(jobs) != 0 {
		t.Fatalf("schedule fired early: %d jobs", len(jobs))
	}

	f.clock.Advance(time.Hour)
	f.step() // fires both schedules and runs segment 1 of each job
	jobs, err := f.db.ResumableJobs().List(ctx, storage.AllHosts(), storage.ResumableJobFilter{ProjectID: f.project})
	if err != nil || len(jobs) != 2 {
		t.Fatalf("jobs = %d, %v", len(jobs), err)
	}
	for _, j := range jobs {
		if j.HostID != f.hostID || j.AgentID != f.agentID || j.PauseMs != 1000 {
			t.Fatalf("job = %+v", j)
		}
	}
	got, _ := f.db.ResumableJobs().GetSchedule(ctx, "s1")
	if !got.Enabled || got.LastRunAt != start.Add(time.Hour).UnixMilli() ||
		got.NextRunAt != start.Add(25*time.Hour).UnixMilli() {
		t.Fatalf("daily schedule after firing: %+v", got)
	}
	if got, _ := f.db.ResumableJobs().GetSchedule(ctx, "s2"); got.Enabled {
		t.Fatalf("once schedule still enabled: %+v", got)
	}

	// Finish the round; the next daily firing starts a new round with
	// no token.
	f.clock.Advance(time.Second)
	f.step()
	f.clock.Advance(24 * time.Hour)
	f.step()
	jobs, _ = f.db.ResumableJobs().List(ctx, storage.AllHosts(), storage.ResumableJobFilter{ProjectID: f.project, Method: "scan"})
	if len(jobs) != 2 {
		t.Fatalf("daily jobs = %d", len(jobs))
	}
	if jobs[1].State != storage.ResumableStateDone || jobs[0].ScheduleID != "s1" {
		t.Fatalf("rounds = %+v / %+v", jobs[0], jobs[1])
	}
	firstOfRound := 0
	for _, tok := range f.inv.tokens() {
		if tok == "" {
			firstOfRound++
		}
	}
	if firstOfRound != 3 { // daily round 1, once round, daily round 2
		t.Fatalf("fresh-round segments = %d, tokens %v", firstOfRound, f.inv.tokens())
	}
}

func TestRunner_ScheduleSkipsWhileJobActive(t *testing.T) {
	t.Parallel()
	f := newFixture(t, 100)
	ctx := context.Background()
	f.start(t)
	sc := &storage.ResumableJobSchedule{
		ID: "s1", ProjectID: f.project, AgentID: f.agentID, PluginID: "com.example.scan", Method: "scan",
		RequestJSON: `{}`, Every: storage.ScheduleEveryHourly, Enabled: true,
		NextRunAt: f.clock.Now().UnixMilli(), CreatedAt: f.clock.Now().UnixMilli(),
	}
	if err := f.db.ResumableJobs().CreateSchedule(ctx, sc); err != nil {
		t.Fatal(err)
	}
	f.step()
	jobs, _ := f.db.ResumableJobs().List(ctx, storage.AllHosts(), storage.ResumableJobFilter{ProjectID: f.project})
	if len(jobs) != 1 {
		t.Fatalf("jobs = %d", len(jobs))
	}
	if got, _ := f.db.ResumableJobs().GetSchedule(ctx, "s1"); got.LastRunAt == 0 {
		t.Fatalf("schedule not marked fired")
	}
}

func TestRunner_RunLoopStopsOnCancel(t *testing.T) {
	t.Parallel()
	f := newFixture(t, 2)
	f.r.cfg.TickInterval = 5 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { f.r.Run(ctx); close(done) }()
	j := f.start(t) // Start pokes the loop
	deadline := time.Now().Add(5 * time.Second)
	for f.job(t, j.ID).Segments == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
	if got := f.job(t, j.ID); got.Segments != 1 {
		t.Fatalf("segments = %d", got.Segments)
	}
}

func TestNextRun(t *testing.T) {
	t.Parallel()
	prev := time.Date(2026, 1, 1, 3, 0, 0, 0, time.UTC)
	if _, ok := NextRun(storage.ScheduleEveryOnce, prev, prev); ok {
		t.Fatal("once must not repeat")
	}
	next, _ := NextRun(storage.ScheduleEveryWeekly, prev, prev)
	if !next.Equal(prev.Add(7 * 24 * time.Hour)) {
		t.Fatalf("weekly = %v", next)
	}
	// Missed runs collapse to the next future slot.
	now := prev.Add(50 * time.Hour)
	next, _ = NextRun(storage.ScheduleEveryDaily, prev, now)
	if !next.Equal(prev.Add(72 * time.Hour)) {
		t.Fatalf("daily catch-up = %v", next)
	}
}

// --- agent compatibility ---

func TestRunner_RefusesAgentWithoutContinuationFeature(t *testing.T) {
	t.Parallel()
	f := newFixture(t, 3)
	ctx := context.Background()
	// The agent re-advertises as a pre-#406 build: nothing.
	if err := f.db.Hosts().SetAgentSupport(ctx, f.agentID, nil); err != nil {
		t.Fatal(err)
	}
	_, err := f.r.Start(ctx, StartRequest{
		ProjectID: f.project, HostID: f.hostID, AgentID: f.agentID,
		PluginID: "com.example.scan", Method: "scan", Request: []byte(`{}`),
	})
	var nu *NeedsAgentUpgradeError
	if !errors.Is(err, ErrNeedsAgentUpgrade) || !errors.As(err, &nu) ||
		err.Error() != "needs agent upgrade: missing feature plugin_continuation" {
		t.Fatalf("start on legacy agent: err = %v", err)
	}
	if jobs, _ := f.db.ResumableJobs().List(ctx, storage.AllHosts(), storage.ResumableJobFilter{ProjectID: f.project}); len(jobs) != 0 {
		t.Fatalf("refused start persisted %d jobs", len(jobs))
	}
	// Unknown agent (no host row): legacy too.
	if _, err := f.r.Start(ctx, StartRequest{
		ProjectID: f.project, AgentID: "ghost", PluginID: "p", Method: "m",
	}); !errors.Is(err, ErrNeedsAgentUpgrade) {
		t.Fatalf("start on unknown agent: err = %v", err)
	}
	// An advertisement without the flag is refused as well.
	_ = f.db.Hosts().SetAgentSupport(ctx, f.agentID, &plugincompat.Advertisement{HostFunctions: []string{"host_log"}})
	if _, err := f.r.Start(ctx, StartRequest{
		ProjectID: f.project, AgentID: f.agentID, PluginID: "p", Method: "m",
	}); !errors.Is(err, ErrNeedsAgentUpgrade) {
		t.Fatalf("start without the flag: err = %v", err)
	}
	if n := len(f.inv.tokens()); n != 0 {
		t.Fatalf("invoker called %d times", n)
	}
}

func TestRunner_ScheduleFiringOnLegacyAgentRecordsFailedJob(t *testing.T) {
	t.Parallel()
	f := newFixture(t, 3)
	ctx := context.Background()
	_ = f.db.Hosts().SetAgentSupport(ctx, f.agentID, nil)
	sc := &storage.ResumableJobSchedule{
		ID: "s1", ProjectID: f.project, AgentID: f.agentID, PluginID: "com.example.scan", Method: "scan",
		RequestJSON: `{}`, Every: storage.ScheduleEveryHourly, Enabled: true,
		NextRunAt: f.clock.Now().UnixMilli(), CreatedAt: f.clock.Now().UnixMilli(),
	}
	if err := f.db.ResumableJobs().CreateSchedule(ctx, sc); err != nil {
		t.Fatal(err)
	}
	f.step()
	jobs, _ := f.db.ResumableJobs().List(ctx, storage.AllHosts(), storage.ResumableJobFilter{ProjectID: f.project})
	if len(jobs) != 1 || jobs[0].State != storage.ResumableStateFailed ||
		jobs[0].Error != "needs agent upgrade: missing feature plugin_continuation" || jobs[0].ScheduleID != "s1" {
		t.Fatalf("jobs = %+v", jobs)
	}
	if n := len(f.inv.tokens()); n != 0 {
		t.Fatalf("invoker called %d times", n)
	}
	// Once the agent upgrades, the next firing runs.
	_ = f.db.Hosts().SetAgentSupport(ctx, f.agentID, &plugincompat.Advertisement{
		Features: []string{plugincompat.FeatureContinuation},
	})
	f.clock.Advance(time.Hour)
	f.step()
	jobs, _ = f.db.ResumableJobs().List(ctx, storage.AllHosts(), storage.ResumableJobFilter{ProjectID: f.project, State: storage.ResumableStateRunning})
	if len(jobs) != 1 || len(f.inv.tokens()) != 1 {
		t.Fatalf("after upgrade: running jobs = %d, calls = %d", len(jobs), len(f.inv.tokens()))
	}
}

func TestRunner_ActiveJobFailsWhenAgentLosesFeature(t *testing.T) {
	t.Parallel()
	f := newFixture(t, 5)
	ctx := context.Background()
	j := f.start(t)
	f.step() // segment 1
	// The agent is downgraded to a build without the feature.
	_ = f.db.Hosts().SetAgentSupport(ctx, f.agentID, nil)
	f.clock.Advance(time.Minute)
	f.step()
	got := f.job(t, j.ID)
	if got.State != storage.ResumableStateFailed || got.Error != "needs agent upgrade: missing feature plugin_continuation" {
		t.Fatalf("job = %+v", got)
	}
	if n := len(f.inv.tokens()); n != 1 {
		t.Fatalf("invoker called %d times; want 1", n)
	}
}
