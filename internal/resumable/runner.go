package resumable

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/metrics"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/telemetry"
)

// Clock abstracts time so tests can drive the runner deterministically.
type Clock interface{ Now() time.Time }

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

// Config tunes the runner. Zero fields take the defaults below.
type Config struct {
	// DefaultPause is the wait between two segments of a job that did
	// not ask for a specific pause. Default 5 s.
	DefaultPause time.Duration
	// TickInterval is how often Run looks for due work. Default 1 s.
	TickInterval time.Duration
	// SegmentTimeout bounds one segment end to end (the plugin's own
	// max_invocation_ms normally fires first). Default 15 min.
	SegmentTimeout time.Duration
	// MaxConcurrentSegments bounds segments in flight server-wide.
	// Default 8.
	MaxConcurrentSegments int
	// MaxConsecutiveFailures fails a job after this many transient
	// errors in a row. Default 5.
	MaxConsecutiveFailures int
	// RetryBackoff is the wait after a transient error. Default 30 s.
	RetryBackoff time.Duration
	// MaxSegments fails a job that keeps asking for more work, so a
	// plugin bug cannot loop forever. Default 10000.
	MaxSegments int
	// WaitingRecheck is the horizon a job whose agent is offline is
	// parked for. The agent-connect event normally wakes it sooner;
	// this is the slow safety net if that event is missed. Default
	// 5 min.
	WaitingRecheck time.Duration
}

func (c Config) withDefaults() Config {
	if c.DefaultPause <= 0 {
		c.DefaultPause = 5 * time.Second
	}
	if c.TickInterval <= 0 {
		c.TickInterval = time.Second
	}
	if c.SegmentTimeout <= 0 {
		c.SegmentTimeout = 15 * time.Minute
	}
	if c.MaxConcurrentSegments <= 0 {
		c.MaxConcurrentSegments = 8
	}
	if c.MaxConsecutiveFailures <= 0 {
		c.MaxConsecutiveFailures = 5
	}
	if c.RetryBackoff <= 0 {
		c.RetryBackoff = 30 * time.Second
	}
	if c.MaxSegments <= 0 {
		c.MaxSegments = 10000
	}
	if c.WaitingRecheck <= 0 {
		c.WaitingRecheck = 5 * time.Minute
	}
	return c
}

// CompletionHook runs with the final result of a job right before the job
// is stored as done, so who sees it done finds what the hook stored. After a
// crash in between it runs again. Typed consumers use it to persist the
// result in their own tables (e.g. ConfigAudit → host_config_audits). An
// error is recorded on the job but does not change its state.
type CompletionHook func(ctx context.Context, job *storage.ResumableJob) error

// StartRequest describes a job to start.
type StartRequest struct {
	ProjectID  string
	HostID     string
	AgentID    string
	PluginID   string
	Method     string
	Request    []byte
	Pause      time.Duration // 0 = Config.DefaultPause
	ScheduleID string
	CreatedBy  string
	// Task, if set, follows the job in the list of tasks.
	Task *storage.BulkTask
}

// Runner drives resumable jobs. Construct with New, then call Run in a
// goroutine. Start / Cancel are safe from any goroutine.
type Runner struct {
	db       *storage.DB
	inv      Invoker
	presence Presence
	clock    Clock
	cfg      Config
	logger   *slog.Logger

	hooksMu sync.RWMutex
	hooks   map[AdapterKey]CompletionHook

	mu       sync.Mutex
	inflight map[string]context.CancelFunc
	wg       sync.WaitGroup
	sem      chan struct{}
	wake     chan struct{}

	// Cluster relays: with several replicas only the leader runs
	// segments, so a wake or cancel taken on another replica is passed
	// on. Nil on a single server.
	onWake   func()
	onCancel func(ids []string)

	// scheduled starts a schedule's jobs; nil starts them directly.
	scheduled ScheduledStart

	// mayRun is asked before each segment; nil allows all.
	mayRun func(ctx context.Context, job *storage.ResumableJob) error

	onChange func(projectID, jobID, method string)
}

// SetOnChange has fn called after each change of a job that no schedule
// started. Call it at startup, before Run.
func (r *Runner) SetOnChange(fn func(projectID, jobID, method string)) { r.onChange = fn }

func (r *Runner) changed(job *storage.ResumableJob) {
	if r.onChange != nil && job.ScheduleID == "" {
		r.onChange(job.ProjectID, job.ID, job.Method)
	}
}

// changedNow is changed for jobs that are not at hand.
func (r *Runner) changedNow(ctx context.Context, ids ...string) {
	for _, id := range ids {
		if job, err := r.db.ResumableJobs().Get(ctx, id); err == nil {
			r.changed(job)
		}
	}
}

// ErrNotAllowed marks a job whose creator may no longer run it: it fails.
var ErrNotAllowed = errors.New("the user who started this may no longer do it")

// SetMayRun makes the runner ask fn before each segment. Call it at startup,
// before Run. An error that is not an ErrNotAllowed leaves the job for the next
// tick.
func (r *Runner) SetMayRun(fn func(ctx context.Context, job *storage.ResumableJob) error) {
	r.mayRun = fn
}

// ScheduledStart starts one job of a schedule, as its creator: one who may no
// longer start jobs there does not keep them running. The error then wraps
// ErrFiringDenied.
type ScheduledStart func(ctx context.Context, sc *storage.ResumableJobSchedule, req StartRequest) (*storage.ResumableJob, error)

// ErrHostHidden marks a firing on a host that the schedule's creator does not
// see now. A schedule for all hosts goes on with the others.
var ErrHostHidden = fmt.Errorf("%w: the host is not one of theirs", ErrFiringDenied)

// ErrFiringDenied marks a schedule firing its creator is no longer
// allowed to start: the runner skips it and disables the schedule,
// keeping the error as the schedule's DisabledReason.
var ErrFiringDenied = errors.New("schedule creator not allowed")

// SetScheduledStart makes schedules start their jobs through fn. Call
// it at startup, before Run.
func (r *Runner) SetScheduledStart(fn ScheduledStart) { r.scheduled = fn }

// Option customises a Runner.
type Option func(*Runner)

// WithClock overrides the clock (tests).
func WithClock(c Clock) Option { return func(r *Runner) { r.clock = c } }

// WithConfig overrides the tuning knobs.
func WithConfig(c Config) Option { return func(r *Runner) { r.cfg = c.withDefaults() } }

// WithLogger overrides the logger.
func WithLogger(l *slog.Logger) Option { return func(r *Runner) { r.logger = l } }

// WithClusterRelay passes wakes and cancels taken on this replica to
// the others: onWake when new work is due, onCancel with the
// ids of jobs cancelled here, whose segment may run on the leader.
// The receiving side calls Nudge and AbortLocal.
func WithClusterRelay(onWake func(), onCancel func(ids []string)) Option {
	return func(r *Runner) { r.onWake, r.onCancel = onWake, onCancel }
}

// New builds a Runner. presence may be nil, in which case every agent
// is assumed online and offline agents are detected by the invoker
// returning ErrAgentOffline.
func New(db *storage.DB, inv Invoker, presence Presence, opts ...Option) *Runner {
	r := &Runner{
		db:       db,
		inv:      inv,
		presence: presence,
		clock:    realClock{},
		cfg:      Config{}.withDefaults(),
		logger:   slog.Default(),
		hooks:    map[AdapterKey]CompletionHook{},
		inflight: map[string]context.CancelFunc{},
		wake:     make(chan struct{}, 1),
	}
	for _, o := range opts {
		o(r)
	}
	r.logger = r.logger.With(slog.String("component", "resumable.runner"))
	r.sem = make(chan struct{}, r.cfg.MaxConcurrentSegments)
	return r
}

// Config returns the effective configuration.
func (r *Runner) Config() Config { return r.cfg }

// RegisterCompletionHook registers h for jobs of (pluginID, method).
func (r *Runner) RegisterCompletionHook(pluginID, method string, h CompletionHook) {
	r.hooksMu.Lock()
	defer r.hooksMu.Unlock()
	r.hooks[AdapterKey{pluginID, method}] = h
}

// ValidateRequest normalises req and lets the invoker reject it.
func (r *Runner) ValidateRequest(pluginID, method string, req []byte) ([]byte, error) {
	norm, err := NormalizeRequest(req)
	if err != nil {
		return nil, err
	}
	if v, ok := r.inv.(RequestValidator); ok {
		if err := v.ValidateRequest(pluginID, method, norm); err != nil {
			return nil, err
		}
	}
	return norm, nil
}

// Start persists a new running job, due immediately. Returns
// storage.ErrActiveJobExists when the (agent, plugin, method) already
// has an active job, and a *NeedsAgentUpgradeError (errors.Is
// ErrNeedsAgentUpgrade) when the agent lacks RequiredFeature.
func (r *Runner) Start(ctx context.Context, req StartRequest) (*storage.ResumableJob, error) {
	if req.ProjectID == "" || req.AgentID == "" || req.PluginID == "" || req.Method == "" {
		return nil, errors.New("resumable: project, agent, plugin and method are required")
	}
	norm, err := r.ValidateRequest(req.PluginID, req.Method, req.Request)
	if err != nil {
		return nil, err
	}
	if err := r.checkAgentSupport(ctx, req.AgentID); err != nil {
		return nil, err
	}
	pause := req.Pause
	if pause <= 0 {
		pause = r.cfg.DefaultPause
	}
	now := r.clock.Now().UnixMilli()
	job := &storage.ResumableJob{
		ID:          uuid.NewString(),
		ProjectID:   req.ProjectID,
		HostID:      req.HostID,
		AgentID:     req.AgentID,
		PluginID:    req.PluginID,
		Method:      req.Method,
		RequestJSON: string(norm),
		State:       storage.ResumableStateRunning,
		PauseMs:     pause.Milliseconds(),
		ScheduleID:  req.ScheduleID,
		CreatedBy:   req.CreatedBy,
		CreatedAt:   now,
		UpdatedAt:   now,
		NextRunAt:   now,
	}
	if err := r.db.ResumableJobs().CreateFollowed(ctx, job, req.Task); err != nil {
		return nil, err
	}
	r.logger.Info("job.start", "job_id", job.ID, "agent_id", job.AgentID,
		"plugin_id", job.PluginID, "method", job.Method, "schedule_id", job.ScheduleID)
	r.changed(job)
	r.poke()
	return job, nil
}

// Cancel cancels an active job and aborts its in-flight segment, if
// any. Returns (false, nil) when the job had already finished and
// storage.ErrNotFound when it does not exist.
func (r *Runner) Cancel(ctx context.Context, id string) (bool, error) {
	ok, err := r.db.ResumableJobs().Cancel(ctx, id, r.clock.Now())
	if err != nil || !ok {
		return ok, err
	}
	r.AbortLocal([]string{id})
	if r.onCancel != nil {
		r.onCancel([]string{id})
	}
	r.changedNow(ctx, id)
	r.logger.Info("job.cancel", "job_id", id)
	return true, nil
}

// AbortLocal aborts the segments of ids running on this replica, if
// any. Another replica calls it (through the bus) for jobs it
// cancelled.
func (r *Runner) AbortLocal(ids []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, id := range ids {
		if cancel := r.inflight[id]; cancel != nil {
			cancel()
		}
	}
}

// ReasonHostArchived is the error recorded on jobs cancelled because
// their host was archived.
const ReasonHostArchived = "host archived"

// CancelForHost cancels every running or paused job of hostID,
// recording reason on each, and aborts any segment in flight. Returns
// how many jobs it cancelled.
func (r *Runner) CancelForHost(ctx context.Context, hostID, reason string) (int, error) {
	ids, err := r.db.ResumableJobs().CancelActiveForHost(ctx, hostID, reason, r.clock.Now())
	if err != nil {
		return 0, err
	}
	r.AbortLocal(ids)
	if len(ids) > 0 && r.onCancel != nil {
		r.onCancel(ids)
	}
	for _, id := range ids {
		r.logger.Info("job.cancel", "job_id", id, "host_id", hostID, "reason", reason)
	}
	r.changedNow(ctx, ids...)
	return len(ids), nil
}

func (r *Runner) poke() {
	r.Nudge()
	if r.onWake != nil {
		r.onWake()
	}
}

// Nudge makes this replica's tick loop run now; another replica calls
// it (through the bus) after waking or starting jobs.
func (r *Runner) Nudge() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// Run ticks until ctx is cancelled, then waits for in-flight segments
// (whose contexts derive from ctx) to return.
func (r *Runner) Run(ctx context.Context) {
	ticker := time.NewTicker(r.cfg.TickInterval)
	defer ticker.Stop()
	defer r.wg.Wait()
	for {
		r.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-r.wake:
		}
	}
}

// Wait blocks until every dispatched segment has returned. Tests use it
// after Tick.
func (r *Runner) Wait() { r.wg.Wait() }

// Tick fires due schedules and dispatches due segments. Segments run in
// their own goroutines; Tick does not wait for them.
func (r *Runner) Tick(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	r.fireSchedules(ctx)
	// Only read as many due rows as there are free segment slots, so a
	// tick with thousands of parked `waiting` jobs touches only the
	// genuinely due rows. The slot count is a hint; the sem
	// send below enforces the real bound.
	free := cap(r.sem) - len(r.sem)
	if free <= 0 {
		return // saturated; the rest wait for a later tick
	}
	now := r.clock.Now().UnixMilli()
	jobs, err := r.db.ResumableJobs().ListDue(ctx, now, free)
	if err != nil {
		r.logger.Warn("list due jobs", "error", err.Error())
		return
	}
	for _, j := range jobs {
		if r.isInflight(j.ID) {
			continue
		}
		if !r.online(j.AgentID) {
			// Park it until the agent connects (which wakes it) or the
			// safety horizon elapses, so it stops coming back every
			// tick. Re-park even an already-waiting row whose horizon
			// lapsed while the agent is still offline.
			r.markWaiting(ctx, j.ID, now)
			continue
		}
		select {
		case r.sem <- struct{}{}:
		default:
			return // saturated; the rest wait for a later tick
		}
		r.dispatch(ctx, j.ID)
	}
}

// WakeAgent makes an agent's parked waiting jobs due now and nudges the
// tick loop, so a reconnect resumes them promptly instead of waiting
// for the safety horizon. Wired to the agent-connect event.
func (r *Runner) WakeAgent(agentID string) {
	if agentID == "" {
		return
	}
	n, err := r.db.ResumableJobs().WakeAgentJobs(context.Background(), agentID, r.clock.Now().UnixMilli())
	if err != nil {
		r.logger.Warn("wake agent jobs", "agent_id", agentID, "error", err.Error())
		return
	}
	if n > 0 {
		r.logger.Info("job.wake", "agent_id", agentID, "woken", n)
		r.poke()
	}
}

func (r *Runner) online(agentID string) bool {
	return r.presence == nil || r.presence.Online(agentID)
}

func (r *Runner) isInflight(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.inflight[id]
	return ok
}

// markWaiting parks a due job whose agent is offline, pushing its
// next_run_at to the safety-recheck horizon so the tick stops seeing it
// until the agent connects (WakeAgent) or that horizon elapses.
func (r *Runner) markWaiting(ctx context.Context, id string, now int64) {
	next := now + r.cfg.WaitingRecheck.Milliseconds()
	if _, err := r.db.ResumableJobs().MarkWaiting(ctx, id, "agent offline", next, now); err != nil {
		r.logger.Warn("wait job", "job_id", id, "error", err.Error())
	}
	r.changedNow(ctx, id)
}

// dispatch claims the job and runs one segment in a goroutine. The
// caller holds one semaphore slot, released when the segment ends.
func (r *Runner) dispatch(ctx context.Context, id string) {
	segCtx, cancel := context.WithTimeout(ctx, r.cfg.SegmentTimeout)
	r.mu.Lock()
	if _, busy := r.inflight[id]; busy {
		r.mu.Unlock()
		cancel()
		<-r.sem
		return
	}
	r.inflight[id] = cancel
	r.mu.Unlock()

	r.wg.Go(func() {
		defer func() { <-r.sem }()
		defer func() {
			// Release the claim only after the row is written so the
			// next Tick never dispatches with a stale token.
			r.mu.Lock()
			delete(r.inflight, id)
			r.mu.Unlock()
			cancel()
		}()
		r.runSegmentTraced(ctx, segCtx, id)
	})
}

// runSegmentTraced runs one segment under a resumable.segment span
// (a new trace per segment); the agent RPC it makes is a child.
func (r *Runner) runSegmentTraced(parent, segCtx context.Context, id string) {
	parent, span := telemetry.Tracer().Start(parent, "resumable.segment",
		trace.WithAttributes(attribute.String("platypus.job_id", id)))
	defer span.End()
	r.runSegment(parent, trace.ContextWithSpan(segCtx, span), id)
}

func (r *Runner) runSegment(parent, segCtx context.Context, id string) {
	repo := r.db.ResumableJobs()
	// Re-read under the claim: the row listed by Tick may predate a
	// segment that finished in between.
	job, err := repo.Get(parent, id)
	if err != nil {
		if !errors.Is(err, storage.ErrNotFound) {
			r.logger.Warn("load job", "job_id", id, "error", err.Error())
		}
		return
	}
	if !storage.IsActiveResumableState(job.State) || job.NextRunAt > r.clock.Now().UnixMilli() {
		return
	}
	if !r.allowed(parent, job) {
		return
	}

	trace.SpanFromContext(parent).SetAttributes(
		attribute.String("platypus.agent_id", job.AgentID),
		attribute.String("platypus.plugin_id", job.PluginID),
		attribute.String("platypus.plugin_method", job.Method),
		attribute.Int("platypus.job_segment", job.Segments+1),
	)
	var res *SegmentResult
	invErr := log.Guard("a job's segment", func() (err error) {
		res, err = r.inv.InvokeSegment(segCtx, Segment{
			JobID: job.ID, AgentID: job.AgentID, PluginID: job.PluginID, Method: job.Method,
			Request: []byte(job.RequestJSON), Token: job.Token,
		})
		return err
	})
	if parent.Err() != nil {
		// Server shutting down: leave the row as it was; the job
		// resumes from the same token after restart.
		return
	}
	now := r.clock.Now()
	nowMs := now.UnixMilli()
	job.UpdatedAt = nowMs
	withResult := false
	var pluginErr *PluginError

	switch {
	case errors.Is(invErr, ErrAgentOffline):
		// Agent dropped between the online check and the RPC. Park it
		// as waiting (not paused-due-now) so it resumes on reconnect
		// instead of being retried every tick.
		job.State = storage.ResumableStateWaiting
		job.Error = "agent offline"
		job.NextRunAt = now.Add(r.cfg.WaitingRecheck).UnixMilli()
	case errors.As(invErr, &pluginErr):
		job.State = storage.ResumableStateFailed
		job.Error = pluginErr.Msg
		job.FinishedAt = nowMs
	case invErr != nil:
		job.ConsecutiveFailures++
		job.Error = invErr.Error()
		if job.ConsecutiveFailures >= r.cfg.MaxConsecutiveFailures {
			job.State = storage.ResumableStateFailed
			job.Error = fmt.Sprintf("%d consecutive failures, last: %s", job.ConsecutiveFailures, invErr.Error())
			job.FinishedAt = nowMs
		} else {
			job.State = storage.ResumableStatePaused
			job.NextRunAt = now.Add(r.cfg.RetryBackoff).UnixMilli()
		}
	default:
		withResult = true
		job.Segments++
		job.ConsecutiveFailures = 0
		job.Error = ""
		job.Result = res.Result
		if p := res.Continuation; p != nil && p.Progress != nil {
			job.ProgressDone, job.ProgressTotal, job.ProgressNote = p.Progress.Done, p.Progress.Total, p.Progress.Note
		}
		switch {
		case res.Continuation.More() && job.Segments >= r.cfg.MaxSegments:
			job.State = storage.ResumableStateFailed
			job.Error = fmt.Sprintf("plugin still asked for more work after %d segments", job.Segments)
			job.FinishedAt = nowMs
		case res.Continuation.More():
			job.State = storage.ResumableStateRunning
			job.Token = res.Continuation.Token
			job.NextRunAt = now.Add(time.Duration(job.PauseMs) * time.Millisecond).UnixMilli()
		default:
			job.State = storage.ResumableStateDone
			job.Token = ""
			job.FinishedAt = nowMs
			if job.ProgressTotal > 0 {
				job.ProgressDone = job.ProgressTotal
			}
		}
	}

	if job.State == storage.ResumableStateDone {
		r.runHook(parent, job)
	}
	updated, err := repo.UpdateActive(parent, job, withResult)
	if err != nil {
		r.logger.Warn("save segment", "job_id", job.ID, "error", err.Error())
		return
	}
	if !updated {
		// Cancelled while the segment ran: discard its outcome.
		return
	}
	metrics.ResumableSegment(segmentOutcome(invErr), job.State == storage.ResumableStateFailed)
	r.changed(job)
	endSegmentSpan(trace.SpanFromContext(parent), segmentOutcome(invErr), job.State)
	r.logger.Info("job.segment", "job_id", job.ID, "agent_id", job.AgentID,
		"plugin_id", job.PluginID, "method", job.Method, "state", job.State,
		"segments", job.Segments, "progress_done", job.ProgressDone,
		"progress_total", job.ProgressTotal, "error", job.Error)
}

// allowed reports whether a job may go on. One whose creator may no longer run
// it, and one whose agent is too old for it, fails here with the reason.
func (r *Runner) allowed(ctx context.Context, job *storage.ResumableJob) bool {
	var err error
	if r.mayRun != nil {
		err = r.mayRun(ctx, job)
	}
	if err == nil {
		err = r.checkAgentSupport(ctx, job.AgentID)
	}
	if err == nil {
		return true
	}
	if !errors.Is(err, ErrNeedsAgentUpgrade) && !errors.Is(err, ErrNotAllowed) {
		r.logger.Warn("check job", "job_id", job.ID, "error", err.Error())
		return false
	}
	now := r.clock.Now().UnixMilli()
	job.State, job.Error, job.UpdatedAt, job.FinishedAt = storage.ResumableStateFailed, err.Error(), now, now
	if _, uerr := r.db.ResumableJobs().UpdateActive(ctx, job, false); uerr != nil {
		r.logger.Warn("save segment", "job_id", job.ID, "error", uerr.Error())
	}
	r.changed(job)
	r.logger.Info("job.refused", "job_id", job.ID, "agent_id", job.AgentID, "reason", err.Error())
	metrics.ResumableSegment("refused", true)
	return false
}

// segmentOutcome classifies an InvokeSegment error for metrics.
func segmentOutcome(invErr error) string {
	var pluginErr *PluginError
	switch {
	case invErr == nil:
		return "ok"
	case errors.Is(invErr, ErrAgentOffline):
		return "agent_offline"
	case errors.As(invErr, &pluginErr):
		return "plugin_error"
	}
	return "transient_error"
}

func (r *Runner) runHook(ctx context.Context, job *storage.ResumableJob) {
	r.hooksMu.RLock()
	h := r.hooks[AdapterKey{job.PluginID, job.Method}]
	r.hooksMu.RUnlock()
	if h == nil {
		return
	}
	if err := log.Guard("a job's completion hook", func() error { return h(ctx, job) }); err != nil {
		r.logger.Warn("completion hook", "job_id", job.ID, "error", err.Error())
		job.Error = "completion hook: " + err.Error()
	}
}

// --- schedules ---

// NextRun returns the first due time strictly after now for a
// schedule with cadence every that was due at prev. A "once" schedule
// has no next run (ok = false). Missed runs (server down) collapse
// into one: the schedule fires once and moves to the next future slot.
func NextRun(every string, prev, now time.Time) (time.Time, bool) {
	var step time.Duration
	switch every {
	case storage.ScheduleEveryHourly:
		step = time.Hour
	case storage.ScheduleEveryDaily:
		step = 24 * time.Hour
	case storage.ScheduleEveryWeekly:
		step = 7 * 24 * time.Hour
	default:
		return time.Time{}, false
	}
	next := prev.Add(step)
	if !next.After(now) {
		missed := now.Sub(next)/step + 1
		next = next.Add(missed * step)
	}
	return next, true
}

// ValidEvery reports whether every is a supported cadence.
func ValidEvery(every string) bool {
	switch every {
	case storage.ScheduleEveryOnce, storage.ScheduleEveryHourly,
		storage.ScheduleEveryDaily, storage.ScheduleEveryWeekly:
		return true
	}
	return false
}

func (r *Runner) fireSchedules(ctx context.Context) {
	now := r.clock.Now()
	repo := r.db.ResumableJobs()
	due, err := repo.DueSchedules(ctx, now)
	if err != nil {
		r.logger.Warn("list due schedules", "error", err.Error())
		return
	}
	for _, sc := range due {
		denied := r.fireSchedule(ctx, sc)
		next, again := NextRun(sc.Every, time.UnixMilli(sc.NextRunAt), now)
		nextMs := sc.NextRunAt
		if again {
			nextMs = next.UnixMilli()
		}
		if err := repo.MarkScheduleFired(ctx, sc.ID, now, nextMs, again && denied == nil); err != nil {
			r.logger.Warn("mark schedule fired", "schedule_id", sc.ID, "error", err.Error())
		}
		if denied != nil {
			r.disableSchedule(ctx, sc, denied)
		}
	}
}

// disableSchedule stops a schedule whose creator may no longer start
// its jobs, recording why.
func (r *Runner) disableSchedule(ctx context.Context, sc *storage.ResumableJobSchedule, reason error) {
	r.logger.Warn("schedule.denied", "schedule_id", sc.ID, "created_by", sc.CreatedBy, "reason", reason.Error())
	if err := r.db.ResumableJobs().DisableSchedule(ctx, sc.ID, reason.Error()); err != nil {
		r.logger.Warn("disable schedule", "schedule_id", sc.ID, "error", err.Error())
	}
}

// startScheduled starts one job of sc.
func (r *Runner) startScheduled(ctx context.Context, sc *storage.ResumableJobSchedule, req StartRequest) (*storage.ResumableJob, error) {
	if r.scheduled != nil {
		return r.scheduled(ctx, sc, req)
	}
	return r.Start(ctx, req)
}

type target struct{ hostID, agentID string }

func (r *Runner) scheduleTargets(ctx context.Context, sc *storage.ResumableJobSchedule) ([]target, error) {
	hosts := r.db.Hosts()
	if sc.AgentID != "" {
		h, err := hosts.GetByAgentID(ctx, sc.AgentID)
		if err != nil {
			return nil, err
		}
		if h.ProjectID != sc.ProjectID || h.ArchivedAt != nil {
			return nil, nil
		}
		return []target{{h.ID, h.AgentID}}, nil
	}
	list, err := hosts.ListByProject(ctx, storage.AllHosts(), sc.ProjectID)
	if err != nil {
		return nil, err
	}
	out := make([]target, 0, len(list))
	for _, h := range list {
		// ListByProject already drops archived hosts; the check keeps
		// that guarantee local to the schedule.
		if h.AgentID == "" || h.ArchivedAt != nil || (h.ApprovalStatus != "" && h.ApprovalStatus != storage.HostApprovalApproved) {
			continue
		}
		out = append(out, target{h.ID, h.AgentID})
	}
	return out, nil
}

// fireSchedule starts sc's jobs. It stops at, and returns, the first
// firing its creator is not allowed (ErrFiringDenied).
func (r *Runner) fireSchedule(ctx context.Context, sc *storage.ResumableJobSchedule) error {
	targets, err := r.scheduleTargets(ctx, sc)
	if err != nil {
		r.logger.Warn("schedule targets", "schedule_id", sc.ID, "error", err.Error())
		return nil
	}
	for _, t := range targets {
		_, err := r.startScheduled(ctx, sc, StartRequest{
			ProjectID: sc.ProjectID, HostID: t.hostID, AgentID: t.agentID,
			PluginID: sc.PluginID, Method: sc.Method, Request: []byte(sc.RequestJSON),
			Pause: time.Duration(sc.PauseMs) * time.Millisecond, ScheduleID: sc.ID, CreatedBy: sc.CreatedBy,
		})
		switch {
		case errors.Is(err, ErrHostHidden): // left out
		case errors.Is(err, ErrFiringDenied):
			return err
		case errors.Is(err, storage.ErrActiveJobExists):
			r.logger.Info("schedule.skip_active", "schedule_id", sc.ID, "agent_id", t.agentID)
		case errors.Is(err, ErrNeedsAgentUpgrade):
			r.recordRefusedFiring(ctx, sc, t, err)
		case err != nil:
			r.logger.Warn("schedule.start", "schedule_id", sc.ID, "agent_id", t.agentID, "error", err.Error())
		}
	}
	return nil
}

// recordRefusedFiring stores a schedule firing the agent cannot run as
// a failed job carrying the reason, so the operator sees it in the job
// list instead of the schedule silently doing nothing for that agent.
func (r *Runner) recordRefusedFiring(ctx context.Context, sc *storage.ResumableJobSchedule, t target, reason error) {
	now := r.clock.Now().UnixMilli()
	job := &storage.ResumableJob{
		ID: uuid.NewString(), ProjectID: sc.ProjectID, HostID: t.hostID, AgentID: t.agentID,
		PluginID: sc.PluginID, Method: sc.Method, RequestJSON: sc.RequestJSON,
		State: storage.ResumableStateFailed, Error: reason.Error(), PauseMs: sc.PauseMs,
		ScheduleID: sc.ID, CreatedBy: sc.CreatedBy,
		CreatedAt: now, UpdatedAt: now, NextRunAt: now, FinishedAt: now,
	}
	if job.RequestJSON == "" {
		job.RequestJSON = "{}"
	}
	if err := r.db.ResumableJobs().Create(ctx, job); err != nil {
		r.logger.Warn("schedule.refused", "schedule_id", sc.ID, "agent_id", t.agentID, "error", err.Error())
		return
	}
	r.logger.Info("schedule.refused", "schedule_id", sc.ID, "agent_id", t.agentID,
		"job_id", job.ID, "reason", reason.Error())
}

// endSegmentSpan records a segment's outcome and the job state it
// left behind.
func endSegmentSpan(span trace.Span, outcome, state string) {
	span.SetAttributes(
		attribute.String("platypus.segment_outcome", outcome),
		attribute.String("platypus.job_state", state),
	)
	if outcome != "ok" {
		span.SetStatus(codes.Error, outcome)
	}
}
