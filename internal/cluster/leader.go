package cluster

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/WangYihang/Platypus/internal/metrics"
	"github.com/WangYihang/Platypus/internal/storage"
)

// LeaderLease is the lease whose holder runs the singleton work.
const LeaderLease = "leader"

// Task is singleton work: it runs on the leader only, until its
// context ends (the lease was lost or the server stops).
type Task struct {
	Name string
	Run  func(ctx context.Context)
}

// Elector runs the registered tasks while this replica holds a DB
// lease. A single-replica server uses NewLocalElector, which runs them
// unconditionally.
//
// The lease is renewed every TTL/3. A replica that cannot renew (the
// lease changed hands, or the database is unreachable until the lease
// would expire by its own clock) cancels its tasks and waits for them
// to return before it competes again, so at most one replica runs them
// at a time, give or take clock skew between replicas, which must stay
// well under the TTL.
type Elector struct {
	db     *storage.DB
	name   string
	holder string
	ttl    time.Duration
	logger *slog.Logger
	local  bool

	mu     sync.Mutex
	tasks  []Task
	resign chan struct{}
	once   sync.Once

	leader atomic.Bool
	epoch  atomic.Int64
}

// NewElector builds an elector for the named lease.
func NewElector(db *storage.DB, name, holder string, ttl time.Duration, logger *slog.Logger) *Elector {
	if logger == nil {
		logger = slog.Default()
	}
	return &Elector{db: db, name: name, holder: holder, ttl: ttl, logger: logger, resign: make(chan struct{})}
}

// NewLocalElector is the single-replica elector: always the leader.
func NewLocalElector() *Elector {
	return &Elector{local: true, resign: make(chan struct{}), logger: slog.Default()}
}

// Add registers singleton work. Call before Run.
func (e *Elector) Add(name string, run func(ctx context.Context)) {
	e.mu.Lock()
	e.tasks = append(e.tasks, Task{Name: name, Run: run})
	e.mu.Unlock()
}

// IsLeader reports whether this replica runs the singleton work now.
func (e *Elector) IsLeader() bool { return e.leader.Load() }

// Resign gives the lease up (Drain): the tasks stop and this replica
// stops competing, so another one takes over without waiting for the
// TTL.
func (e *Elector) Resign() { e.once.Do(func() { close(e.resign) }) }

// Run competes for the lease and runs the tasks while holding it,
// until ctx ends.
func (e *Elector) Run(ctx context.Context) {
	if e.local {
		// A single server leads until it drains (Resign) or stops.
		tctx, cancel := context.WithCancel(ctx)
		defer cancel()
		go func() {
			select {
			case <-e.resign:
				cancel()
			case <-tctx.Done():
			}
		}()
		e.setLeader(true)
		e.runTasks(tctx)
		e.setLeader(false)
		return
	}
	interval := e.ttl / 3
	for ctx.Err() == nil {
		select {
		case <-e.resign:
			return
		default:
		}
		epoch, ok, err := e.db.Leases().TryAcquire(ctx, e.name, e.holder, e.ttl, time.Now())
		if err != nil && ctx.Err() == nil {
			e.logger.Warn("cluster: lease acquire failed", "lease", e.name, "error", err.Error())
		}
		if ok {
			e.lead(ctx, epoch, interval)
			continue
		}
		select {
		case <-ctx.Done():
		case <-e.resign:
			return
		case <-time.After(interval):
		}
	}
}

// lead runs the tasks while renewing the lease, and returns once the
// tasks stopped after the lease was lost, resigned or ctx ended.
func (e *Elector) lead(ctx context.Context, epoch int64, interval time.Duration) {
	e.epoch.Store(epoch)
	e.setLeader(true)
	e.logger.Info("cluster: became leader", "lease", e.name, "holder", e.holder, "epoch", epoch)
	tctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { e.runTasks(tctx); close(done) }()

	renewedAt := time.Now()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
		case <-e.resign:
		case <-t.C:
			ok, err := e.db.Leases().Renew(ctx, e.name, e.holder, epoch, e.ttl, time.Now())
			if ok {
				renewedAt = time.Now()
				continue
			}
			// A database error is not a loss yet: keep leading until the
			// lease would expire by our own clock, minus a margin.
			if err != nil && time.Since(renewedAt) < e.ttl-interval {
				e.logger.Warn("cluster: lease renew failed", "lease", e.name, "error", err.Error())
				continue
			}
			e.logger.Warn("cluster: lost the lease", "lease", e.name)
		}
		break
	}
	cancel()
	<-done
	e.setLeader(false)
	rctx, rcancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer rcancel()
	_ = e.db.Leases().Release(rctx, e.name, e.holder, epoch, time.Now())
}

func (e *Elector) runTasks(ctx context.Context) {
	e.mu.Lock()
	tasks := append([]Task(nil), e.tasks...)
	e.mu.Unlock()
	var wg sync.WaitGroup
	for _, t := range tasks {
		wg.Add(1)
		go func(t Task) {
			defer wg.Done()
			t.Run(ctx)
		}(t)
	}
	<-ctx.Done()
	wg.Wait()
}

func (e *Elector) setLeader(v bool) {
	if e.leader.Swap(v) != v {
		metrics.ClusterLeader(v)
	}
}
