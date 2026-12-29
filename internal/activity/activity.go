// Package activity writes to the activity log, from HTTP handlers and from
// everything else, so it does not know gin. internal/api adds the caller's
// address, the request id and the project.
package activity

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/metrics"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	// activityQueueCap is how many rows wait while the database is busy or gone.
	activityQueueCap = 4096
	// queueWait is how long a caller waits for a place in a full queue.
	queueWait = 3 * time.Second
	// tryFor is how long one try to write a row may take.
	tryFor = 2 * time.Second
	// moreFor is what each further row adds: some take several statements, and
	// the database may be far away.
	moreFor = 50 * time.Millisecond
	// atOnce is how many waiting rows are written together. While all want the
	// database, a turn at it takes long, and one row for each is too slow.
	atOnce = 200
	// The pause between two tries doubles. While the server ends it stays short.
	firstPause   = 100 * time.Millisecond
	longestPause = 5 * time.Second
	endingPause  = 500 * time.Millisecond
	// noteLost is how long CloseWithin stays to name what was not written.
	noteLost = time.Second
)

// Input is the caller-facing payload. Every field is optional; Record
// fills in defaults (at, actor_type, outcome) when the caller leaves
// them empty. Fields left zero serialise as NULL / empty in storage.
type Input struct {
	ProjectID    *string // nil = global event
	ActorType    string
	ActorUser    string
	ActorIP      string
	ActorUA      string
	ActorTokenID string
	Category     string
	Action       string
	TargetType   string
	TargetID     string
	TargetLabel  string
	Outcome      string
	Error        string
	DurationMs   *int64
	RequestID    string
	SessionID    string
	Meta         any // marshalled to JSON; pass a string to skip re-marshalling
	FullCommand  string
	Tells        []storage.AccountEvent

	At time.Time
}

// Recorder writes rows beside its callers, in their order, those that wait
// together. It tries a row again until it is written, the database refuses it, or the server ends. A row
// that is lost is named in the server's log and counted.
type Recorder struct {
	write     func(context.Context, []*storage.Activity) error // all or none; nil without a database
	tryFor    time.Duration
	queue     chan *storage.Activity
	left      atomic.Int64  // rows that are neither written nor lost
	closing   chan struct{} // closed by Close: write what is queued, and end
	closeOnce sync.Once
	ctx       context.Context // ends when there is no more time to write
	giveUp    context.CancelFunc
	wg        sync.WaitGroup
}

// New returns a recorder on db, whose writer runs until Close.
func New(db *storage.DB) *Recorder {
	if db == nil {
		return start(nil, activityQueueCap, tryFor)
	}
	return start(db.Activities().RecordAll, activityQueueCap, tryFor)
}

func start(write func(context.Context, []*storage.Activity) error, cap int, tryFor time.Duration) *Recorder {
	r := &Recorder{write: write, tryFor: tryFor, queue: make(chan *storage.Activity, cap), closing: make(chan struct{})}
	r.ctx, r.giveUp = context.WithCancel(context.Background())
	if write != nil {
		r.wg.Go(r.writer)
	}
	return r
}

// Record queues one row. If the queue is full it waits a few seconds; then the
// row is lost, as after Close.
func (r *Recorder) Record(in Input) { r.RecordWithContext(context.Background(), in) }

// RecordWithContext is Record, but waits no longer than ctx.
func (r *Recorder) RecordWithContext(ctx context.Context, in Input) {
	if r == nil || r.write == nil {
		return
	}
	ev := buildActivity(in)
	if r.ending() {
		lost(ev, metrics.ActivityServerEnded, nil)
		return
	}
	r.left.Add(1)
	select {
	case r.queue <- ev:
		return
	default:
	}
	full := time.NewTimer(queueWait)
	defer full.Stop()
	select {
	case r.queue <- ev:
	case <-full.C:
		r.left.Add(-1)
		lost(ev, metrics.ActivityQueueFull, nil)
	case <-ctx.Done():
		r.left.Add(-1)
		lost(ev, metrics.ActivityQueueFull, ctx.Err())
	case <-r.closing:
		r.left.Add(-1)
		lost(ev, metrics.ActivityServerEnded, nil)
	}
}

func (r *Recorder) ending() bool {
	select {
	case <-r.closing:
		return true
	default:
		return false
	}
}

// Write stores one row before it returns, for an event that must not go on
// unrecorded. It returns the id of the row, for
// storage.ActivityRepo.Complete.
func Write(ctx context.Context, db *storage.DB, in Input) (int64, error) {
	ev := buildActivity(in)
	err := db.Activities().Record(ctx, ev)
	return ev.ID, err
}

// Time runs fn, measures duration, and records a row based on fn's
// return value. The caller's error is returned unchanged; audit-write
// errors are swallowed (via the recorder's log-on-fail policy).
func (r *Recorder) Time(in Input, fn func() error) error {
	start := time.Now().UTC()
	err := fn()
	dur := time.Since(start).Milliseconds()
	in.DurationMs = &dur
	if in.At.IsZero() {
		in.At = start
	}
	if err != nil {
		if in.Outcome == "" {
			in.Outcome = storage.OutcomeError
		}
		if in.Error == "" {
			in.Error = err.Error()
		}
	} else if in.Outcome == "" {
		in.Outcome = storage.OutcomeSuccess
	}
	r.Record(in)
	return err
}

// Flush waits until no row is left to write, or ctx ends.
func (r *Recorder) Flush(ctx context.Context) {
	if r == nil {
		return
	}
	t := time.NewTicker(25 * time.Millisecond)
	defer t.Stop()
	for r.left.Load() > 0 {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Close writes what is queued and ends the writer. It may be called again.
func (r *Recorder) Close() { r.CloseWithin(context.Background()) }

// CloseWithin is Close, but when ctx ends, what is not written then is lost.
func (r *Recorder) CloseWithin(ctx context.Context) {
	if r == nil {
		return
	}
	r.closeOnce.Do(func() { close(r.closing) })
	written := make(chan struct{})
	go func() {
		r.wg.Wait()
		close(written)
	}()
	select {
	case <-written:
		return
	case <-ctx.Done():
		r.giveUp()
	}
	select {
	case <-written:
	case <-time.After(noteLost):
	}
}

// writer writes the rows in their order.
func (r *Recorder) writer() {
	for {
		select {
		case ev := <-r.queue:
			r.persist(r.waiting(ev))
		case <-r.closing:
			for {
				select {
				case ev := <-r.queue:
					r.persist(r.waiting(ev))
				default:
					return
				}
			}
		}
	}
}

// waiting is evs with the rows that wait behind them.
func (r *Recorder) waiting(evs ...*storage.Activity) []*storage.Activity {
	for len(evs) < atOnce {
		select {
		case ev := <-r.queue:
			evs = append(evs, ev)
		default:
			return evs
		}
	}
	return evs
}

// persist writes evs, however often it has to try: fewer after a failure, more
// once those that failed are past. So one row does not keep the others, and
// while nothing can be saved one row at a time is tried. A row is there twice if
// the answer to its commit was lost.
func (r *Recorder) persist(evs []*storage.Activity) {
	var late []*storage.Activity // took too long, while the row behind did not
	failed := 0                  // how many of the next rows were in the last failure
	size, first, slow, pause := len(evs), 0, 0, firstPause
	for len(evs)+len(late) > 0 {
		if r.ctx.Err() != nil {
			lostAll(append(late, evs...))
			return
		}
		if len(evs) == 0 {
			evs, late, size = late, nil, 1
		}
		n := min(size, len(evs)-first)
		timeUp, err := r.try(evs[first : first+n])
		if err == nil {
			r.left.Add(-int64(n))
			late = append(late, evs[:first]...)
			evs = evs[first+n:]
			if failed -= first + n; failed <= 0 {
				size = min(2*size, atOnce)
			}
			first, slow, pause = 0, 0, firstPause
			continue
		}
		size, failed = max(1, n/4), n
		if storage.IsRefused(err) {
			evs, first = r.refused(evs, first, n, err)
			continue
		}
		if pause == firstPause {
			log.L.Warn("activity.not_written_yet", "action", evs[first].Action, "waiting", len(late)+len(evs)+len(r.queue), "error", err.Error())
		}
		evs, first, slow = r.next(evs, slow, first == 0 && n == 1 && timeUp)
		r.rest(pause)
		pause = min(2*pause, longestPause)
	}
}

// lostAll names the rows for which the server had no more time.
func lostAll(evs []*storage.Activity) {
	for _, ev := range evs {
		lost(ev, metrics.ActivityServerEnded, nil)
	}
}

// refused drops the row that the database refuses, if it was tried alone.
func (r *Recorder) refused(evs []*storage.Activity, first, n int, err error) ([]*storage.Activity, int) {
	if n > 1 {
		return evs, first
	}
	r.left.Add(-1)
	lost(evs[first], metrics.ActivityRefused, err)
	return slices.Delete(evs, first, first+1), 0
}

// next is which row to try after a failure. When the first one alone took too
// long twice, it is the one behind: is it the row, or the database?
func (r *Recorder) next(evs []*storage.Activity, slow int, tooLong bool) ([]*storage.Activity, int, int) {
	if !tooLong {
		return evs, 0, slow
	}
	if slow++; slow == 1 {
		return evs, 0, slow
	}
	evs = r.waiting(evs...)
	return evs, min(1, len(evs)-1), slow
}

// try reports also whether the time was up.
func (r *Recorder) try(evs []*storage.Activity) (timeUp bool, err error) {
	ctx, cancel := context.WithTimeout(r.ctx, r.tryFor+time.Duration(len(evs)-1)*moreFor)
	defer cancel()
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("%w: panic: %v", storage.ErrRefused, p)
		}
	}()
	err = r.write(ctx, evs)
	return ctx.Err() != nil, err
}

// rest waits for the next try, which comes at once when the server begins to end.
func (r *Recorder) rest(pause time.Duration) {
	closing := r.closing
	if r.ending() {
		closing, pause = nil, min(pause, endingPause)
	}
	t := time.NewTimer(pause)
	defer t.Stop()
	select {
	case <-t.C:
	case <-closing:
	case <-r.ctx.Done():
	}
}

// lost names a row that is not in the activity log. Its meta and command stay
// out, as they may hold more than the server's log should.
func lost(ev *storage.Activity, why string, err error) {
	metrics.ActivityLost(why)
	attrs := []any{
		"why", why, "action", ev.Action, "target_type", ev.TargetType, "target_id", ev.TargetID, "target", ev.TargetLabel,
		"actor", ev.ActorUser, "actor_type", ev.ActorType, "outcome", ev.Outcome, "at", ev.At, "request_id", ev.RequestID,
	}
	if err != nil {
		attrs = append(attrs, "error", err.Error())
	}
	log.L.Error("activity.lost", attrs...)
}

// buildActivity converts Input into the storage row. Shared by all
// entry points so default handling stays in one place.
func buildActivity(in Input) *storage.Activity {
	return &storage.Activity{
		At:           firstNonZero(in.At, time.Now().UTC()),
		ProjectID:    in.ProjectID,
		ActorType:    defaultStr(in.ActorType, storage.ActorTypeSystem),
		ActorUser:    in.ActorUser,
		ActorIP:      in.ActorIP,
		ActorUA:      in.ActorUA,
		ActorTokenID: in.ActorTokenID,
		Category:     in.Category,
		Action:       in.Action,
		TargetType:   in.TargetType,
		TargetID:     in.TargetID,
		TargetLabel:  in.TargetLabel,
		Outcome:      defaultStr(in.Outcome, storage.OutcomeSuccess),
		Error:        in.Error,
		DurationMs:   in.DurationMs,
		RequestID:    in.RequestID,
		SessionID:    in.SessionID,
		Meta:         marshalMeta(in.Meta),
		FullCommand:  in.FullCommand,
		Tells:        in.Tells,
	}
}

// marshalMeta normalises Meta to the stored TEXT column. A string is
// trusted verbatim so callers can pass pre-encoded JSON; everything
// else is json-marshalled.
func marshalMeta(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	b, err := json.Marshal(v)
	if err != nil {
		log.Error("activity: marshal meta: %v", err)
		return ""
	}
	return string(b)
}

func firstNonZero(a, b time.Time) time.Time {
	if !a.IsZero() {
		return a
	}
	return b
}

func defaultStr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// --- Package-level singleton -------------------------------------------------

var (
	recorderPtr atomic.Pointer[Recorder]
	recorderMu  sync.Mutex
)

// SetRecorder installs the process-wide recorder. Safe to call multiple
// times (later calls win). In production main.go calls it once at
// startup; tests can install a recorder against an in-memory DB.
func SetRecorder(r *Recorder) {
	recorderMu.Lock()
	defer recorderMu.Unlock()
	recorderPtr.Store(r)
}

// GetRecorder returns the installed recorder or nil. Chiefly useful for
// tests to assert a write happened or swap the recorder out.
func GetRecorder() *Recorder {
	return recorderPtr.Load()
}

// Record writes via the singleton. If no recorder is installed (e.g. a
// unit test that skipped main.go wiring) the call is a no-op.
func Record(in Input) {
	if r := recorderPtr.Load(); r != nil {
		r.Record(in)
	}
}

// RecordWithContext is the context-aware variant of Record.
func RecordWithContext(ctx context.Context, in Input) {
	if r := recorderPtr.Load(); r != nil {
		r.RecordWithContext(ctx, in)
	}
}

// Time wraps fn with duration measurement and records via the singleton.
// Returns fn's error unchanged.
func Time(in Input, fn func() error) error {
	if r := recorderPtr.Load(); r != nil {
		return r.Time(in, fn)
	}
	return fn()
}
