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
	// InventoryServicesInterval is that of the kinds with KindSpec.Frequent.
	InventoryServicesInterval() time.Duration
}

// Interval is how often kind is collected. Turning the schedule off
// turns it off for every kind.
func Interval(s ScheduleSettings, kind string) time.Duration {
	all := s.InventoryScheduleInterval()
	switch k := kindSpec(kind); {
	case all <= 0 || k == nil:
		return max(all, 0)
	case k.Frequent:
		return max(s.InventoryServicesInterval(), 0)
	case k.Access:
		return max(s.InventoryAccessInterval(), 0)
	}
	return all
}

// Collections at once. An environment snapshot takes up to 16 MiB while
// it is collected, the access kinds little. They run more often, so
// hosts that do not answer must not use up their turns: 16 leave room
// for 480 collections an hour that wait for the whole Timeout. With
// more, other writes wait longer for SQLite when many are overdue.
const (
	bulkConcurrency   = 4
	accessConcurrency = 16
	// frequentConcurrency is enough for 5,000 hosts every 5 minutes if each takes
	// 2 seconds, most of which is waiting for systemctl.
	frequentConcurrency = 40
	// soonerConcurrency is for the hosts of Sooner. They have turns of
	// their own, so that the others do not wait for them.
	soonerConcurrency = 2
	// mostPause is between two starts when few collections are due.
	mostPause = time.Second
)

// Scheduler re-collects the inventory of connected hosts on a schedule.
// It runs on the leader replica only. Hosts are taken from the
// live agent links, so offline hosts are never attempted; each
// collection has the usual Timeout. The kinds of each interval
// and what is collected sooner have a lane each, so none waits for another.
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
	collect   func(ctx context.Context, host *storage.Host, kind, trigger string) error
}

// lane is a set of kinds and how many collections of them run at once.
type lane struct {
	kinds       []string
	concurrency int
	// sooner: only what is collected sooner. The other lanes leave it out.
	sooner bool
}

func lanes() []lane {
	bulk, access, frequent := lane{concurrency: bulkConcurrency}, lane{concurrency: accessConcurrency}, lane{concurrency: frequentConcurrency}
	for _, k := range registry {
		switch {
		case k.Frequent:
			frequent.kinds = append(frequent.kinds, k.Kind)
		case k.Access:
			access.kinds = append(access.kinds, k.Kind)
		default:
			bulk.kinds = append(bulk.kinds, k.Kind)
		}
	}
	return []lane{bulk, access, frequent, {kinds: SoonerKinds, concurrency: soonerConcurrency, sooner: true}}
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
		collect: func(ctx context.Context, host *storage.Host, kind, trigger string) error {
			return Refresh(storage.InBackground(ctx), svc, db, host, kind, trigger)
		},
	}
}

// Run sweeps every lane each tick until ctx is cancelled. A sweep still
// running when the next tick fires delays it rather than overlapping. The
// lanes tick one after another and spread their starts over half a tick:
// agents that share a machine would else all work in the same second.
func (s *Scheduler) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for i, l := range s.lanes {
		offset, over := s.tick*time.Duration(i)/time.Duration(len(s.lanes)), s.tick/2
		if l.sooner { // somebody waits for it
			offset, over = 0, 0
		}
		wg.Go(func() {
			sleepUntil(ctx, time.Now().Add(offset))
			ticker := time.NewTicker(s.tick)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					s.sweep(ctx, l, over)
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

// sleepUntil returns at t, or when ctx ends.
func sleepUntil(ctx context.Context, t time.Time) {
	d := time.Until(t)
	if d <= 0 {
		return
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

// Sweep collects everything that is due, without pauses, and returns how
// many collections it ran.
func (s *Scheduler) Sweep(ctx context.Context) int {
	n := 0
	for _, l := range s.lanes {
		n += s.sweep(ctx, l, 0)
	}
	return n
}

// sweep collects what is due in l, and spreads the starts over that time.
func (s *Scheduler) sweep(ctx context.Context, l lane, over time.Duration) int {
	jobs, err := s.dueJobs(ctx, l, s.now())
	if err != nil {
		if ctx.Err() == nil {
			s.logger.Warn("cannot tell which collections are due", slog.String("error", err.Error()))
		}
		return 0
	}
	sem := make(chan struct{}, l.concurrency)
	var wg sync.WaitGroup
	pause := min(over/time.Duration(max(len(jobs), 1)), mostPause)
	begin := time.Now()
	for i, j := range jobs {
		// By the clock: starts that are late, as with thousands of jobs, do not wait.
		sleepUntil(ctx, begin.Add(time.Duration(i)*pause))
		sem <- struct{}{}
		if ctx.Err() != nil {
			break
		}
		wg.Go(func() {
			defer func() { <-sem }()
			s.runJob(ctx, j, l.trigger())
		})
	}
	wg.Wait()
	return len(jobs)
}

func (l lane) trigger() string {
	if l.sooner {
		return storage.InventoryTriggerAlert
	}
	return storage.InventoryTriggerSchedule
}

func (s *Scheduler) runJob(ctx context.Context, j scheduledJob, trigger string) {
	cctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	host, err := s.db.Hosts().GetByAgentID(cctx, j.agentID)
	if err != nil {
		return
	}
	if err := s.collect(cctx, host, j.kind, trigger); err != nil && !Offline(err) {
		s.logger.Debug("scheduled collection failed",
			slog.String("host_id", host.ID), slog.String("kind", j.kind), slog.String("error", err.Error()))
	}
}

// dueJobs lists the collections of l due at now on connected hosts whose
// policy allows automatic collection, the longest due first.
func (s *Scheduler) dueJobs(ctx context.Context, l lane, now time.Time) ([]scheduledJob, error) {
	intervals := s.intervals(l.kinds)
	if len(intervals) == 0 {
		return nil, nil
	}
	sooner, err := LoadSooner(ctx, s.db, now)
	if err != nil || l.sooner && len(sooner) == 0 {
		return nil, err
	}
	fleet, err := loadFleet(ctx, s.db)
	if err != nil {
		return nil, err
	}
	var jobs []scheduledJob
	for _, agentID := range s.connected() {
		h := fleet.hosts[agentID]
		if h == nil || onConnect.running(agentID) {
			continue
		}
		for kind, every := range intervals {
			due, _ := sooner.Next(h.Statuses[kind], h.HostID, kind, every)
			due = fleet.dueSooner(h, kind, due)
			if due <= now.Unix() && sooner.Collects(h.HostID, kind) == l.sooner && fleet.collects(agentID, h, kind) {
				jobs = append(jobs, scheduledJob{agentID: agentID, kind: kind, due: due})
			}
		}
	}
	slices.SortFunc(jobs, func(a, b scheduledJob) int {
		return cmp.Or(cmp.Compare(a.due, b.due), cmp.Compare(slices.Index(l.kinds, a.kind), slices.Index(l.kinds, b.kind)))
	})
	return jobs, nil
}

// fleet is what decides about the collections of every host, read at once.
type fleet struct {
	hosts    map[string]*storage.AgentInventory
	policies storage.InventoryPolicies
	held     map[string]bool
	// backups is when the checks of each host that has some were changed.
	backups map[string]int64
	// vulnerabilities: the packages are compared with them.
	vulnerabilities bool
}

func loadFleet(ctx context.Context, db *storage.DB) (f fleet, err error) {
	if f.hosts, err = db.InventoryStatuses().ByAgent(ctx); err != nil {
		return f, err
	}
	if f.policies, err = db.InventoryPolicies().All(ctx); err != nil {
		return f, err
	}
	if f.backups, err = db.Backups().Hosts(ctx, ""); err != nil {
		return f, err
	}
	f.vulnerabilities = Wanted(ctx, db, "", storage.InventoryKindVulnerabilities)
	f.held, err = heldBackAgents(ctx, db)
	return f, err
}

// dueSooner is due, or 0 when somebody changed a backup check of the host after the
// last look and waits for its result.
func (f *fleet) dueSooner(h *storage.AgentInventory, kind string, due int64) int64 {
	st := h.Statuses[kind]
	if kind == storage.InventoryKindBackups && st != nil && f.backups[h.HostID] >= st.LastAttemptUnix {
		return 0
	}
	return due
}

// collects reports whether kind is collected automatically on a host. A
// collector held back from an old agent cannot run until the agent is
// upgraded; it reconnects then and collects on connect.
func (f *fleet) collects(agentID string, h *storage.AgentInventory, kind string) bool {
	if _, checks := f.backups[h.HostID]; kind == storage.InventoryKindBackups && !checks {
		return false
	}
	if kind == storage.InventoryKindVulnerabilities && !f.vulnerabilities || h.LookOnly && refusedByLookOnly(kind, h.OS) {
		return false
	}
	return f.policies.Effective(h.ProjectID, h.HostID).AutoCollects(kind) && canAsk(kind, h.OS) && !f.held[agentID+"/"+PluginFor(kind, h.OS)]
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
