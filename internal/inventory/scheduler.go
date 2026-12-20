package inventory

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/storage"
)

// ScheduleSettings supplies the collection interval; the settings
// registry implements it. 0 turns scheduled collection off.
type ScheduleSettings interface {
	InventoryScheduleInterval() time.Duration
}

// Scheduler re-collects the inventory of connected hosts on a schedule
// (#461). It runs on the leader replica only. Hosts are taken from the
// live agent links, so offline hosts are never attempted; each
// collection has the usual Timeout and at most Concurrency run at
// once, so a slow host cannot hold up the others.
type Scheduler struct {
	db          *storage.DB
	settings    ScheduleSettings
	logger      *slog.Logger
	tick        time.Duration
	concurrency int
	now         func() time.Time
	// connected lists the agent ids with a live link; collect runs
	// one collection. Both are replaceable in tests.
	connected func() []string
	collect   func(ctx context.Context, host *storage.Host, kind string) error
}

// NewScheduler builds a scheduler checking for due hosts every five
// minutes.
func NewScheduler(db *storage.DB, svc *core.AgentLinkService, settings ScheduleSettings, logger *slog.Logger) *Scheduler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Scheduler{
		db:          db,
		settings:    settings,
		logger:      logger.With(slog.String("component", "inventory.scheduler")),
		tick:        5 * time.Minute,
		concurrency: 4,
		now:         time.Now,
		connected:   svc.IDs,
		collect: func(ctx context.Context, host *storage.Host, kind string) error {
			return Refresh(ctx, svc, db, host, kind, storage.InventoryTriggerSchedule)
		},
	}
}

// Run sweeps every tick until ctx is cancelled. A sweep still running
// when the next tick fires delays it rather than overlapping.
func (s *Scheduler) Run(ctx context.Context) {
	ticker := time.NewTicker(s.tick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.Sweep(ctx)
		}
	}
}

type scheduledJob struct {
	host *storage.Host
	kind string
}

// Sweep collects every due (host, kind) and returns how many it ran.
func (s *Scheduler) Sweep(ctx context.Context) int {
	interval := s.settings.InventoryScheduleInterval()
	if interval <= 0 {
		return 0
	}
	jobs := s.dueJobs(ctx, s.now().UTC().Unix(), interval)
	sem := make(chan struct{}, s.concurrency)
	var wg sync.WaitGroup
	for _, j := range jobs {
		if ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-sem; wg.Done() }()
			s.runJob(ctx, j)
		}()
	}
	wg.Wait()
	return len(jobs)
}

func (s *Scheduler) runJob(ctx context.Context, j scheduledJob) {
	cctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	if err := s.collect(cctx, j.host, j.kind); err != nil && !Offline(err) {
		s.logger.Debug("scheduled collection failed",
			slog.String("host_id", j.host.ID), slog.String("kind", j.kind), slog.String("error", err.Error()))
	}
}

// dueJobs lists the collections due at nowUnix on connected hosts
// whose policy allows automatic collection.
func (s *Scheduler) dueJobs(ctx context.Context, nowUnix int64, interval time.Duration) []scheduledJob {
	var jobs []scheduledJob
	for _, agentID := range s.connected() {
		host, err := s.db.Hosts().GetByAgentID(ctx, agentID)
		if err != nil {
			continue
		}
		for _, kind := range s.dueKinds(ctx, host, nowUnix, interval) {
			jobs = append(jobs, scheduledJob{host: host, kind: kind})
		}
	}
	return jobs
}

func (s *Scheduler) dueKinds(ctx context.Context, host *storage.Host, nowUnix int64, interval time.Duration) []string {
	pol, err := s.db.InventoryPolicies().Effective(ctx, host.ProjectID, host.ID)
	if err != nil {
		return nil
	}
	statuses, err := s.db.InventoryStatuses().ListByHost(ctx, host.ID)
	if err != nil {
		return nil
	}
	// A collector held back from an old agent cannot run until the
	// agent is upgraded; it reconnects then and collects on connect.
	held, err := HeldBack(ctx, s.db, host.AgentID)
	if err != nil {
		return nil
	}
	var due []string
	for _, kind := range Kinds {
		if pol.AutoCollects(kind) && held[PluginFor(kind, host.OS)] == nil &&
			NextRun(statuses[kind], host.ID, kind, interval) <= nowUnix {
			due = append(due, kind)
		}
	}
	return due
}
