package inventory

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/storage"
)

// ScheduleSettings supplies the collection intervals; the settings
// registry implements it. 0 turns scheduled collection off.
type ScheduleSettings interface {
	InventoryScheduleInterval() time.Duration
	// InventoryAccessInterval is that of the kinds with KindSpec.Access.
	InventoryAccessInterval() time.Duration
}

// Interval is how often kind is collected. Turning the schedule off
// turns it off for every kind.
func Interval(s ScheduleSettings, kind string) time.Duration {
	all := s.InventoryScheduleInterval()
	if k := kindSpec(kind); all <= 0 || k == nil || !k.Access {
		return max(all, 0)
	}
	return max(s.InventoryAccessInterval(), 0)
}

// Collections at once. An environment snapshot takes up to 16 MiB while
// it is collected, the access kinds little. They run more often, so
// hosts that do not answer must not use up their turns: 16 leave room
// for 480 collections an hour that wait for the whole Timeout. With
// more, other writes wait longer for SQLite when many are overdue.
const (
	bulkConcurrency   = 4
	accessConcurrency = 16
)

// Scheduler re-collects the inventory of connected hosts on a schedule
// (#461). It runs on the leader replica only. Hosts are taken from the
// live agent links, so offline hosts are never attempted; each
// collection has the usual Timeout. The access kinds and the others
// have a lane each, so neither waits for the other.
type Scheduler struct {
	db       *storage.DB
	settings ScheduleSettings
	logger   *slog.Logger
	tick     time.Duration
	lanes    []lane
	now      func() time.Time
	// connected lists the agent ids with a live link; collect runs
	// one collection. Both are replaceable in tests.
	connected func() []string
	collect   func(ctx context.Context, host *storage.Host, kind string) error
}

// lane is a set of kinds and how many collections of them run at once.
type lane struct {
	kinds       []string
	concurrency int
}

func lanes() []lane {
	bulk, access := lane{concurrency: bulkConcurrency}, lane{concurrency: accessConcurrency}
	for _, k := range registry {
		if k.Access {
			access.kinds = append(access.kinds, k.Kind)
		} else {
			bulk.kinds = append(bulk.kinds, k.Kind)
		}
	}
	return []lane{bulk, access}
}

// NewScheduler builds a scheduler checking for due hosts every minute.
func NewScheduler(db *storage.DB, svc *core.AgentLinkService, settings ScheduleSettings, logger *slog.Logger) *Scheduler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Scheduler{
		db:        db,
		settings:  settings,
		logger:    logger.With(slog.String("component", "inventory.scheduler")),
		tick:      time.Minute,
		lanes:     lanes(),
		now:       time.Now,
		connected: svc.IDs,
		collect: func(ctx context.Context, host *storage.Host, kind string) error {
			return Refresh(ctx, svc, db, host, kind, storage.InventoryTriggerSchedule)
		},
	}
}

// Run sweeps every lane each tick until ctx is cancelled. A sweep still
// running when the next tick fires delays it rather than overlapping.
func (s *Scheduler) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for _, l := range s.lanes {
		wg.Go(func() {
			ticker := time.NewTicker(s.tick)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					s.sweep(ctx, l)
				}
			}
		})
	}
	wg.Wait()
}

type scheduledJob struct {
	agentID, kind string
	due           int64
}

// Sweep collects everything that is due and returns how many
// collections it ran.
func (s *Scheduler) Sweep(ctx context.Context) int {
	n := 0
	for _, l := range s.lanes {
		n += s.sweep(ctx, l)
	}
	return n
}

func (s *Scheduler) sweep(ctx context.Context, l lane) int {
	jobs, err := s.dueJobs(ctx, l.kinds, s.now().UTC().Unix())
	if err != nil {
		if ctx.Err() == nil {
			s.logger.Warn("cannot tell which collections are due", slog.String("error", err.Error()))
		}
		return 0
	}
	sem := make(chan struct{}, l.concurrency)
	var wg sync.WaitGroup
	for _, j := range jobs {
		sem <- struct{}{}
		if ctx.Err() != nil {
			break
		}
		wg.Go(func() {
			defer func() { <-sem }()
			s.runJob(ctx, j)
		})
	}
	wg.Wait()
	return len(jobs)
}

func (s *Scheduler) runJob(ctx context.Context, j scheduledJob) {
	cctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	host, err := s.db.Hosts().GetByAgentID(cctx, j.agentID)
	if err != nil {
		return
	}
	if err := s.collect(cctx, host, j.kind); err != nil && !Offline(err) {
		s.logger.Debug("scheduled collection failed",
			slog.String("host_id", host.ID), slog.String("kind", j.kind), slog.String("error", err.Error()))
	}
}

// dueJobs lists the collections of kinds due at nowUnix on connected
// hosts whose policy allows automatic collection, the longest due first.
func (s *Scheduler) dueJobs(ctx context.Context, kinds []string, nowUnix int64) ([]scheduledJob, error) {
	intervals := s.intervals(kinds)
	if len(intervals) == 0 {
		return nil, nil
	}
	fleet, err := loadFleet(ctx, s.db)
	if err != nil {
		return nil, err
	}
	var jobs []scheduledJob
	for _, agentID := range s.connected() {
		h := fleet.hosts[agentID]
		if h == nil {
			continue
		}
		for kind, every := range intervals {
			if due := NextRun(h.Statuses[kind], h.HostID, kind, every); due <= nowUnix && fleet.collects(agentID, h, kind) {
				jobs = append(jobs, scheduledJob{agentID: agentID, kind: kind, due: due})
			}
		}
	}
	slices.SortFunc(jobs, func(a, b scheduledJob) int {
		return cmp.Or(cmp.Compare(a.due, b.due), cmp.Compare(slices.Index(kinds, a.kind), slices.Index(kinds, b.kind)))
	})
	return jobs, nil
}

// fleet is what decides about the collections of every host, read at once.
type fleet struct {
	hosts    map[string]*storage.AgentInventory
	policies storage.InventoryPolicies
	held     map[string]bool
}

func loadFleet(ctx context.Context, db *storage.DB) (f fleet, err error) {
	if f.hosts, err = db.InventoryStatuses().ByAgent(ctx); err != nil {
		return f, err
	}
	if f.policies, err = db.InventoryPolicies().All(ctx); err != nil {
		return f, err
	}
	f.held, err = heldBackAgents(ctx, db)
	return f, err
}

// collects reports whether kind is collected automatically on a host. A
// collector held back from an old agent cannot run until the agent is
// upgraded; it reconnects then and collects on connect.
func (f *fleet) collects(agentID string, h *storage.AgentInventory, kind string) bool {
	return f.policies.Effective(h.ProjectID, h.HostID).AutoCollects(kind) && !f.held[agentID+"/"+PluginFor(kind, h.OS)]
}

// intervals are those of the kinds that are collected on a schedule.
func (s *Scheduler) intervals(kinds []string) map[string]time.Duration {
	out := map[string]time.Duration{}
	for _, kind := range kinds {
		if every := Interval(s.settings, kind); every > 0 {
			out[kind] = every
		}
	}
	return out
}
