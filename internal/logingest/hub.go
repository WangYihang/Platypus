// Package logingest takes the log lines that agents forward. The Hub
// limits each agent, writes the lines to the server's own log with bounded
// labels, keeps the last ones of each host for the web UI and tells agents the
// level of their project.
//
// Nothing is stored: that is for whoever collects the server's output.
package logingest

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/logfwd"
	"github.com/WangYihang/Platypus/internal/metrics"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Options bound the hub. Zero fields take the defaults.
type Options struct {
	// WindowLines / WindowBytes bound each host's recent window.
	WindowLines int
	WindowBytes int
	// Rate / Burst (lines per second) and ByteRate / ByteBurst
	// (bytes per second) are each agent's ingest budget.
	Rate      float64
	Burst     float64
	ByteRate  float64
	ByteBurst float64
	// MaxBatchRecords caps the records read from one batch.
	MaxBatchRecords int
	// Now is the clock (tests).
	Now func() time.Time
}

// Defaults.
const (
	DefaultWindowLines     = 1000
	DefaultWindowBytes     = 512 << 10
	DefaultRate            = 100
	DefaultBurst           = 1000
	DefaultByteRate        = 256 << 10
	DefaultByteBurst       = 1 << 20
	DefaultMaxBatchRecords = 1000
)

func (o Options) withDefaults() Options {
	o.WindowLines = orDefault(o.WindowLines, DefaultWindowLines)
	o.WindowBytes = orDefault(o.WindowBytes, DefaultWindowBytes)
	o.Rate = orDefault(o.Rate, DefaultRate)
	o.Burst = orDefault(o.Burst, DefaultBurst)
	o.ByteRate = orDefault(o.ByteRate, DefaultByteRate)
	o.ByteBurst = orDefault(o.ByteBurst, DefaultByteBurst)
	o.MaxBatchRecords = orDefault(o.MaxBatchRecords, DefaultMaxBatchRecords)
	if o.Now == nil {
		o.Now = time.Now
	}
	return o
}

func orDefault[T int | float64](v, def T) T {
	if v <= 0 {
		return def
	}
	return v
}

// Emitter writes one accepted line to the server's log outputs.
type Emitter func(ctx context.Context, l Labels, rec *v2pb.LogRecord)

// Hub is the process-wide log ingest.
type Hub struct {
	opts  Options
	emit  Emitter
	since time.Time

	mu     sync.Mutex
	agents map[string]*agentState
}

// agentState is what the hub keeps per agent across its links.
type agentState struct {
	window *window
	lines  *logfwd.Bucket
	bytes  *logfwd.Bucket
	// labels and conn describe the current stream (conn nil when
	// none is open); guarded by Hub.mu.
	labels Labels
	conn   *conn
	// reported is the agent's last cumulative drop report; only
	// touched by the goroutine serving the agent's stream.
	reported *v2pb.LogDropCounts
}

// New returns a hub writing accepted lines through emit (nil: Emit).
func New(opts Options, emit Emitter) *Hub {
	if emit == nil {
		emit = Emit
	}
	opts = opts.withDefaults()
	return &Hub{opts: opts, emit: emit, since: opts.Now(), agents: map[string]*agentState{}}
}

// Serve runs one agent's log stream: it sends the forwarding level,
// then reads batches until the stream ends. level is the project's
// current level; labels identify the agent's host.
func (h *Hub) Serve(ctx context.Context, rw io.ReadWriter, labels Labels, level logfwd.Level) error {
	labels = labels.Normalized()
	c := newConn(rw, level)
	st := h.attach(labels, c)
	defer h.detach(labels.AgentID, c)
	if err := c.push(level); err != nil {
		return err
	}
	for {
		var b v2pb.LogBatch
		if err := link.ReadFrame(rw, &b); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		h.ingest(ctx, st, c.level(), &b)
	}
}

func (h *Hub) attach(labels Labels, c *conn) *agentState {
	h.mu.Lock()
	defer h.mu.Unlock()
	st, ok := h.agents[labels.AgentID]
	if !ok {
		st = &agentState{
			window: newWindow(h.opts.WindowLines, h.opts.WindowBytes),
			lines:  logfwd.NewBucket(h.opts.Rate, h.opts.Burst, h.opts.Now),
			bytes:  logfwd.NewBucket(h.opts.ByteRate, h.opts.ByteBurst, h.opts.Now),
		}
		h.agents[labels.AgentID] = st
	}
	st.labels, st.conn, st.reported = labels, c, nil
	metrics.LogForwardStream(1)
	return st
}

// Relabel replaces the labels of the agent's open stream, for when
// the server learns fresher host facts (hostname, agent version) after
// the stream opened. No-op without an open stream.
func (h *Hub) Relabel(labels Labels) {
	labels = labels.Normalized()
	h.mu.Lock()
	defer h.mu.Unlock()
	if st := h.agents[labels.AgentID]; st != nil && st.conn != nil {
		st.labels = labels
	}
}

func (h *Hub) detach(agentID string, c *conn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if st := h.agents[agentID]; st != nil && st.conn == c {
		st.conn = nil
	}
	metrics.LogForwardStream(-1)
}

// SetProjectLevel pushes a new forwarding level to every agent of the
// project with an open stream. It does not wait for the agents.
func (h *Hub) SetProjectLevel(projectID string, level logfwd.Level) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, st := range h.agents {
		if st.conn != nil && st.labels.ProjectID == projectID {
			st.conn.lvl.Store(level)
			go func(c *conn) { _ = c.send() }(st.conn)
		}
	}
}

// Status is what the hub knows about an agent's forwarding.
type Status struct {
	// Streaming is true while the agent has a log stream open.
	Streaming bool
	// Level is the level pushed on that stream.
	Level logfwd.Level
}

// Status reports agentID's forwarding state.
func (h *Hub) Status(agentID string) Status {
	h.mu.Lock()
	defer h.mu.Unlock()
	st := h.agents[agentID]
	if st == nil || st.conn == nil {
		return Status{}
	}
	return Status{Streaming: true, Level: st.conn.level()}
}

// MaxQueryLimit caps Query.Limit.
const MaxQueryLimit = DefaultWindowLines

// Recent returns agentID's newest forwarded lines matching q, oldest
// first. An agent that never forwarded returns none.
func (h *Hub) Recent(agentID string, q Query) []Entry {
	if q.Limit <= 0 || q.Limit > MaxQueryLimit {
		q.Limit = MaxQueryLimit
	}
	h.mu.Lock()
	st := h.agents[agentID]
	h.mu.Unlock()
	if st == nil {
		return []Entry{}
	}
	return st.window.tail(q)
}

// Counts returns how many of agentID's lines are kept from each plugin, by its
// ID, and from the agent itself, as "".
func (h *Hub) Counts(agentID string) map[string]int {
	h.mu.Lock()
	st := h.agents[agentID]
	h.mu.Unlock()
	if st == nil {
		return map[string]int{}
	}
	return st.window.counts()
}

// Since is when the hub began: it has no line from before.
func (h *Hub) Since() time.Time { return h.since }
