// Package hostmetrics is the server side of the usage history of hosts
// (docs/design/host-metrics.md). The Hub takes the samples agents
// push on their links, one per interval, and writes them in batches; the
// Condenser turns minutes into hours and deletes what is too old.
package hostmetrics

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/logfwd"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const (
	flushEvery = 10 * time.Second
	planEvery  = time.Minute
	// maxPending bounds the samples waiting for the database: about ten
	// minutes of 5,000 hosts. The oldest go first.
	maxPending = 50_000
	// maxAge is the age up to which a sample is taken. Agents hold them
	// for 10 minutes while they have no link.
	maxAge = 11 * time.Minute
	// An agent may send a sample every 30 seconds, and what it held. That
	// counts for all its streams together, also one after another.
	sampleRate, sampleBurst = 1.0 / 30, 20
	// budgetKept is when the budget of an agent without a stream is full
	// again, so that it need not be remembered.
	budgetKept = sampleBurst * 30 * time.Second
)

// tellTimeout ends a stream whose agent does not read. Tests shorten it.
var tellTimeout = 30 * time.Second

// Settings supplies the interval; the settings registry implements it.
type Settings interface{ MetricsInterval() time.Duration }

// Hub takes in the samples of the agents linked to this server.
type Hub struct {
	db       *storage.DB
	settings Settings
	logger   *slog.Logger
	now      func() time.Time

	mu      sync.Mutex
	streams map[*stream]struct{}
	budgets map[string]*budget // by agent
	plan    *plan
	pending []agentUsage
	// flushing keeps batches in order.
	flushing sync.Mutex
}

type agentUsage struct {
	agentID string
	usage   storage.HostUsage
	kills   []storage.OomKill
}

// budget is how many samples an agent may send.
type budget struct {
	*logfwd.Bucket
	streams int
	left    time.Time // when the last stream ended
}

// NewHub builds a hub. Run writes what it takes in.
func NewHub(db *storage.DB, settings Settings, logger *slog.Logger) *Hub {
	if logger == nil {
		logger = slog.Default()
	}
	return &Hub{
		db: db, settings: settings, logger: logger.With(slog.String("component", "hostmetrics")),
		now: time.Now, streams: map[*stream]struct{}{}, budgets: map[string]*budget{},
	}
}

// Run writes the samples and tells agents of changed settings until ctx
// is cancelled. Call Flush once the links are closed.
func (h *Hub) Run(ctx context.Context) {
	flush, replan := time.NewTicker(flushEvery), time.NewTicker(planEvery)
	defer flush.Stop()
	defer replan.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-flush.C:
			h.warn(ctx, "samples not written", h.Flush(ctx))
		case <-replan.C:
			h.warn(ctx, "settings not read", h.replan(ctx))
		}
	}
}

func (h *Hub) warn(ctx context.Context, msg string, err error) {
	if err != nil && ctx.Err() == nil && !storage.SaidOnce(err) {
		h.logger.Warn(msg, slog.String("error", err.Error()))
	}
}

// plan is how often each agent measures.
type plan struct {
	interval time.Duration
	policies storage.InventoryPolicies
	// hosts are those with a policy of their own, by agent.
	hosts map[string]string
}

func (p *plan) of(projectID, agentID string) time.Duration {
	return Interval(p.policies.Effective(projectID, p.hosts[agentID]), p.interval)
}

// Interval is how often usage is recorded under policy when the setting
// says every; 0 is never.
func Interval(policy *storage.InventoryPolicy, every time.Duration) time.Duration {
	if !policy.AutoCollects(storage.PolicyKindMetrics) {
		return 0
	}
	return every
}

func (h *Hub) loadPlan(ctx context.Context) (*plan, error) {
	policies, err := h.db.InventoryPolicies().All(ctx)
	if err != nil {
		return nil, err
	}
	agents, err := h.db.Hosts().AgentsByID(ctx, policies.Hosts())
	if err != nil {
		return nil, err
	}
	p := &plan{interval: h.settings.MetricsInterval(), policies: policies, hosts: make(map[string]string, len(agents))}
	for host, agent := range agents {
		p.hosts[agent] = host
	}
	return p, nil
}

// replan reads the settings and policies again and tells the agents they
// changed for.
func (h *Hub) replan(ctx context.Context) error {
	p, err := h.loadPlan(ctx)
	if err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.plan = p
	for agent, b := range h.budgets {
		if b.streams == 0 && h.now().Sub(b.left) > budgetKept {
			delete(h.budgets, agent)
		}
	}
	for st := range h.streams {
		if st.setInterval(p.of(st.projectID, st.agentID)) {
			// One that does not read must not hold up the others.
			go func() { _ = st.tell() }()
		}
	}
	return nil
}

// Serve runs the usage stream of an agent until it ends.
func (h *Hub) Serve(ctx context.Context, rw io.ReadWriter, projectID, agentID string) error {
	st := &stream{w: rw, projectID: projectID, agentID: agentID}
	if err := h.attach(ctx, st); err != nil {
		return err
	}
	defer h.detach(st)
	if err := st.tell(); err != nil {
		return err
	}
	for {
		var s v2pb.HostMetricsSample
		if err := link.ReadFrame(rw, &s); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		h.take(st, &s)
	}
}

func (h *Hub) attach(ctx context.Context, st *stream) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.plan == nil {
		p, err := h.loadPlan(ctx)
		if err != nil {
			return fmt.Errorf("hostmetrics: %w", err)
		}
		h.plan = p
	}
	st.setInterval(h.plan.of(st.projectID, st.agentID))
	h.streams[st] = struct{}{}
	b := h.budgets[st.agentID]
	if b == nil {
		b = &budget{Bucket: logfwd.NewBucket(sampleRate, sampleBurst, h.now)}
		h.budgets[st.agentID] = b
	}
	b.streams++
	st.budget = b
	return nil
}

func (h *Hub) detach(st *stream) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.streams, st)
	st.budget.streams--
	st.budget.left = h.now()
}

// take queues a sample. One too many, too old or with nothing in it is
// dropped, and so is one that was sent before the agent heard to stop.
func (h *Hub) take(st *stream, s *v2pb.HostMetricsSample) {
	age := time.Duration(s.GetAgeMs()) * time.Millisecond
	if !st.budget.Allow(1) || age > maxAge || st.every() == 0 {
		return
	}
	usage, ok := clean(s)
	if !ok {
		return
	}
	now := h.now()
	end := now.Add(-age)
	usage.At = st.minute(end)
	kills := cleanKills(s.GetOomKills(), end, now)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.enqueue(agentUsage{agentID: st.agentID, usage: usage, kills: kills})
}

// enqueue adds rows, dropping the oldest over maxPending. h.mu is held.
func (h *Hub) enqueue(rows ...agentUsage) {
	h.pending = append(h.pending, rows...)
	if over := len(h.pending) - maxPending; over > 0 {
		h.pending = append([]agentUsage(nil), h.pending[over:]...)
	}
}

// Flush writes the queued samples. When that fails they wait for the next
// one.
func (h *Hub) Flush(ctx context.Context) error {
	h.flushing.Lock()
	defer h.flushing.Unlock()
	h.mu.Lock()
	batch := h.pending
	h.pending = nil
	h.mu.Unlock()
	if len(batch) == 0 {
		return nil
	}
	err := h.write(ctx, batch)
	if err != nil {
		h.mu.Lock()
		defer h.mu.Unlock()
		newer := h.pending
		h.pending = nil
		h.enqueue(append(batch, newer...)...)
	}
	return err
}

func (h *Hub) write(ctx context.Context, batch []agentUsage) error {
	agents := make([]string, len(batch))
	for i, u := range batch {
		agents[i] = u.agentID
	}
	// The host is looked up only now: a new agent may have none yet when
	// it connects, and one that was deleted must not fail the batch.
	hosts, err := h.db.Hosts().IDsByAgent(ctx, agents)
	if err != nil {
		return err
	}
	rows := make([]storage.UsageRow, 0, len(batch))
	var kills []storage.OomKill
	for _, u := range batch {
		if id := hosts[u.agentID]; id != "" {
			rows = append(rows, storage.UsageRow{HostID: id, HostUsage: u.usage})
			for _, k := range u.kills {
				k.HostID = id
				kills = append(kills, k)
			}
		}
	}
	if err := h.db.OomKills().Insert(ctx, kills); err != nil {
		return err
	}
	return h.db.HostUsage().Insert(ctx, storage.UsageMinutes, rows)
}
