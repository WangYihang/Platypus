package operations

import (
	"context"
	"errors"
	"maps"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Readings that found no free place (docs/design/waiting-refreshes.md). Each is
// a queued task of its host. Every replica starts them when it has a place, in
// the order of storage.QueuedInTurn.

// maxReadWait is how long one waits. What was asked for longer ago is hardly
// looked at any more.
const maxReadWait = time.Hour

// waitingReads is what one server process knows of them.
type waitingReads struct {
	mu sync.Mutex
	// starting: startReads runs. again: it was called meanwhile, and what it
	// was called for may be stored after the last look.
	starting, again bool
	// away is since when the host of a task was offline at its turn. Only
	// startReads uses it.
	away map[string]time.Time
}

// hasWaitedKey in a context marks a reading that the runner starts: it has a
// place, and a task that wants the result.
type hasWaitedKey struct{}

// readingNow is since when something is read or waits to be, then as task waits.
type readingNow struct {
	unix  int64
	waits string
}

// readingOnHost is what is read from a host, or waits to be, and what is done
// to it. The tasks come first: one that starts between the two is in both.
func (s *Service) readingOnHost(ctx context.Context, hostID string) (map[string]readingNow, []storage.HostAct, error) {
	tasks, err := s.db.BulkTasks().ActiveReads(ctx, taskKindInventoryRead, hostID)
	if err != nil {
		return nil, nil, err
	}
	reads, acts, err := s.db.HostWork().OnHost(ctx, hostID)
	out := map[string]readingNow{}
	for read, t := range tasks {
		out[read] = readingNow{unix: t.SinceMs / 1000}
		if t.Waits {
			out[read] = readingNow{unix: t.SinceMs / 1000, waits: t.TaskID}
		}
	}
	for read, since := range reads {
		out[read] = readingNow{unix: since.Unix()}
	}
	return out, acts, err
}

// placeToRead takes a place for a reading. If none becomes free soon, one that
// may be a task is stored and waits, which StillReading says.
func (s *Service) placeToRead(ctx context.Context, c *Call, host *storage.Host, read string, task bool) (done func(), err error) {
	if ctx.Value(hasWaitedKey{}) != nil {
		return func() {}, nil
	}
	if !task || !s.follows {
		return s.reading.take(ctx)
	}
	if done := s.reading.free(); done != nil {
		return done, nil
	}
	if !s.bulk.readsWait() { // else it would go before those that wait
		soon, cancel := context.WithTimeout(ctx, s.readWait)
		defer cancel()
		if done, err := s.reading.wait(soon); err == nil {
			return done, nil
		}
	}
	on, err := s.readLater(context.WithoutCancel(ctx), c, host, read)
	if err == nil {
		return nil, s.stillReading(c, on)
	}
	if _, refused := errors.AsType[*refusedWrite](err); refused || KindOf(err) != apierror.CodeInternal {
		return nil, err
	}
	// As without a KEK. Then it is as for an action.
	log.L.WarnContext(ctx, "waiting_read.not_stored", "read", read, "error", err.Error(), "cause", errors.Unwrap(err))
	return s.reading.take(ctx)
}

// readLater stores a reading that waits for a place, or returns the one that
// waits or goes on already.
func (s *Service) readLater(ctx context.Context, c *Call, host *storage.Host, read string) (*StillReading, error) {
	ctx, cancel := context.WithTimeout(ctx, bulkDBTimeout)
	defer cancel()
	if !s.bulk.online(host.AgentID) {
		return nil, collectErr(&core.ErrAgentNotConnected{AgentID: host.AgentID})
	}
	reading, _, err := s.db.HostWork().OnHost(ctx, host.ID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "look what is read", Err: err}
	}
	if since, ok := reading[read]; ok {
		return &StillReading{Read: read, SinceUnix: since.Unix()}, nil
	}
	again, _ := ctx.Value(retryKey{}).(retryAs)
	t := &storage.BulkTask{
		ID: again.id, RetryOf: again.of, ProjectID: host.ProjectID, Kind: taskKindInventoryRead, Title: read, MaxConcurrency: 1, OneWaiting: true,
		CreatedBy: c.Caller.UserID, TokenID: c.Caller.accessToken(), HostUser: c.hostAs().Name(), CreatedAt: time.Now().UnixMilli(),
	}
	if t.ID == "" {
		t.ID = uuid.NewString()
	}
	err = s.db.BulkTasks().Create(ctx, t, "", taskHosts([]*storage.Host{host}))
	same, waits := errors.AsType[*storage.BulkTaskWaitsError](err)
	switch {
	case waits:
		t.ID, t.CreatedAt = same.ID, same.CreatedAt
	case errors.Is(err, storage.ErrBulkTaskRetrying):
		return nil, Errorf(apierror.CodeConflict, "a retry of this task is still running")
	case err != nil:
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "store the task", Err: err}
	default:
		s.bulk.changed(t)
	}
	c.setMeta("waiting_task", t.ID)
	s.bulk.startReads()
	return &StillReading{Read: read, SinceUnix: t.CreatedAt / 1000, WaitingTaskID: t.ID}, nil
}

// beginRead notes that something is read. One that has waited lets another that
// came first end, and then reads again.
func (s *Service) beginRead(ctx context.Context, c *Call, host *storage.Host, read string, hasWaited bool) (id string, since time.Time, err error) {
	for {
		id, since, err = s.db.HostWork().BeginRead(ctx, host, c.Caller.UserID, read, time.Now())
		if err != nil || id != "" || !hasWaited {
			return id, since, err
		}
		select {
		case <-ctx.Done():
			return "", since, ctx.Err()
		case <-time.After(bulkPoll):
		}
	}
}

// readKind is a reading: followed, if it had a place at once, or run here after
// it waited for one.
func (b *BulkTasks) readKind() bulkKind {
	return bulkKind{
		action: authz.InventoryRefresh, lookOnly: true, retry: (*Service).retryRead,
		prepare: func(_ context.Context, t *storage.BulkTask, _ string) (*bulkWork, error) {
			read := b.hosts.readAgain[t.Title]
			if read == nil {
				return nil, errors.New("unknown reading")
			}
			return &bulkWork{timeout: inventory.FileCheckTimeout + bulkSettleGrace, run: func(ctx context.Context, h *storage.Host, _ authz.HostUser, _ func(string)) bulkOutcome {
				caller, err := storedCaller(ctx, b.db, t.CreatedBy, t.TokenID, OriginREST)
				if err == nil {
					err = read(context.WithValue(ctx, hasWaitedKey{}, true), caller, HostTarget{Project: t.ProjectID, HostID: h.ID})
				}
				how := followedEnd{err: err}
				return how.outcome(t.Kind, &storage.BulkTaskHost{AgentID: h.AgentID})
			}}, nil
		},
	}
}

// readsWait is whether readings wait here for a place.
func (b *BulkTasks) readsWait() bool {
	b.reads.mu.Lock()
	defer b.reads.mu.Unlock()
	return b.reads.starting
}

// tendReads gives up the readings that waited too long, and has the others
// started.
func (b *BulkTasks) tendReads(ctx context.Context) {
	waiting, err := b.db.BulkTasks().QueuedInTurn(ctx, taskKindInventoryRead)
	if err != nil {
		if ctx.Err() == nil {
			log.L.WarnContext(ctx, "waiting_read.list_failed", "error", err.Error())
		}
		return
	}
	left := len(waiting)
	for _, q := range waiting {
		if time.Since(time.UnixMilli(q.CreatedAt)) > maxReadWait {
			left--
			_, _ = b.closeQueued(ctx, storage.AllHosts(), &storage.BulkTask{ID: q.ID, ProjectID: q.ProjectID, Kind: taskKindInventoryRead},
				storage.BulkFailed, bulkCodeServerBusy, "not sent: the server had no free place for an hour", "")
		}
	}
	if left > 0 {
		b.startReads()
	}
}

// startReads starts the readings that wait, each once a place is free, until
// none is left that can start. Run looks again every bulkTick.
func (b *BulkTasks) startReads() {
	b.reads.mu.Lock()
	defer b.reads.mu.Unlock()
	b.reads.again = b.reads.starting
	if b.reads.starting || b.Drain.Draining() {
		return
	}
	b.reads.starting = true
	go func() {
		ctx, end := b.Drain.UntilBegin(context.Background())
		defer end()
		for b.startRead(ctx) || b.lookAgain(ctx) {
		}
	}()
}

// lookAgain is whether startReads was called since it began or last looked
// again. If not, it ends.
func (b *BulkTasks) lookAgain(ctx context.Context) bool {
	b.reads.mu.Lock()
	defer b.reads.mu.Unlock()
	again := b.reads.again && ctx.Err() == nil
	b.reads.starting, b.reads.again = again, false
	return again
}

// startRead waits for a place and starts the reading whose turn it is then. It
// returns whether to go on.
func (b *BulkTasks) startRead(ctx context.Context) bool {
	if b.nextRead(ctx) == "" {
		return false
	}
	done, err := b.hosts.reading.wait(ctx)
	if err != nil {
		return false
	}
	id := b.nextRead(ctx) // another replica may have been quicker, or somebody cancelled
	if id == "" {
		done()
		return false
	}
	tracked := b.Drain.Track()
	free := func() { tracked(); done() }
	work := context.WithoutCancel(ctx) // a stopping server lets it end
	t, what, err := b.load(work, id)
	var hosts []*storage.BulkTaskHost
	if err == nil {
		hosts, err = b.claim(work, t, what, nil)
	}
	if err != nil {
		log.L.WarnContext(ctx, "waiting_read.not_started", "task_id", id, "error", err.Error())
	}
	if len(hosts) == 0 {
		free()
		return err == nil && ctx.Err() == nil
	}
	go func() {
		defer free()
		b.runHost(work, t, what, hosts[0])
	}()
	b.changed(t)
	return true
}

// nextRead is the task whose turn it is, "" for none. A host that is offline is
// passed over for bulkReconnectWait, as after a restart of the server.
func (b *BulkTasks) nextRead(ctx context.Context) string {
	waiting, err := b.db.BulkTasks().QueuedInTurn(ctx, taskKindInventoryRead)
	if err != nil {
		if ctx.Err() == nil {
			log.L.WarnContext(ctx, "waiting_read.list_failed", "error", err.Error())
		}
		return ""
	}
	away := map[string]time.Time{}
	for _, q := range waiting {
		since, ok := b.reads.away[q.ID]
		if !ok {
			since = time.Now()
		}
		if b.online(q.AgentID) || time.Since(since) >= bulkReconnectWait {
			maps.Copy(b.reads.away, away)
			return q.ID
		}
		away[q.ID] = since
	}
	b.reads.away = away
	return ""
}
