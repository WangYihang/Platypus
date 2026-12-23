package cluster

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/WangYihang/Platypus/internal/metrics"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Bus carries small events between replicas: token, user and role
// revocations, /notify events, cache invalidations. Delivery is best
// effort and at most once; a subscriber that may have missed events
// (the listener reconnected) is told through OnResync and must drop
// whatever it caches.
//
// An event published on a replica is not delivered back to it: the
// publisher has already applied it locally.
type Bus interface {
	Publish(topic string, data any)
	Subscribe(topic string, fn func(data json.RawMessage))
	OnResync(fn func())
}

// Bus topics.
const (
	TopicTokenInvalidate    = "token.invalidate"
	TopicUserInvalidate     = "user.invalidate"
	TopicRoleInvalidate     = "role.invalidate"
	TopicNotify             = "notify.publish"
	TopicSettingInvalidate  = "setting.invalidate"
	TopicTransferCancel     = "transfer.cancel"
	TopicResumableWake      = "resumable.wake"
	TopicResumableCancel    = "resumable.cancel"
	TopicAgentRegistered    = "agent.registered"
	TopicAgentRevoked       = "agent.revoked"
	TopicAgentDisplaced     = "agent.displaced"
	TopicAgentsMoving       = "agents.moving"
	TopicAgentsMovingQuery  = "agents.moving.query"
	TopicLogForwardLevel    = "logfwd.level"
	TopicWSTicketInvalidate = "wsticket.invalidate"
	TopicTunnelRecheck      = "tunnel.recheck"
	TopicRelayHosts         = "relay.hosts"
)

// busVersion is the envelope version. Receivers drop envelopes of a
// newer major version they cannot read; fields are only ever added.
const busVersion = 1

// busChannel is the PostgreSQL NOTIFY channel.
const busChannel = "platypus_cluster"

// maxBusPayload stays under PostgreSQL's 8000-byte NOTIFY limit.
const maxBusPayload = 7900

type envelope struct {
	V      int             `json:"v"`
	Origin string          `json:"o"`
	Topic  string          `json:"t"`
	Data   json.RawMessage `json:"d"`
}

// LocalBus is the single-replica bus: publishing does nothing.
type LocalBus struct{}

// Publish implements Bus.
func (LocalBus) Publish(string, any) {}

// Subscribe implements Bus.
func (LocalBus) Subscribe(string, func(json.RawMessage)) {}

// OnResync implements Bus.
func (LocalBus) OnResync(func()) {}

// PGBus is the Bus over PostgreSQL LISTEN/NOTIFY. Publishing is one
// autocommit pg_notify on the shared pool; receiving holds one
// dedicated connection.
type PGBus struct {
	db     *storage.DB
	url    string
	origin string
	logger *slog.Logger

	mu     sync.RWMutex
	subs   map[string][]func(json.RawMessage)
	resync []func()
}

// NewPGBus builds the bus. origin identifies this process (replica id
// and boot id) so its own events are skipped.
func NewPGBus(db *storage.DB, url, origin string, logger *slog.Logger) *PGBus {
	if logger == nil {
		logger = slog.Default()
	}
	return &PGBus{db: db, url: url, origin: origin, logger: logger,
		subs: map[string][]func(json.RawMessage){}}
}

// Subscribe implements Bus. Register at startup.
func (b *PGBus) Subscribe(topic string, fn func(json.RawMessage)) {
	b.mu.Lock()
	b.subs[topic] = append(b.subs[topic], fn)
	b.mu.Unlock()
}

// OnResync implements Bus.
func (b *PGBus) OnResync(fn func()) {
	b.mu.Lock()
	b.resync = append(b.resync, fn)
	b.mu.Unlock()
}

// Publish implements Bus. It blocks for one round trip at most a few
// seconds; a failure is logged (receivers fall back on their cache
// TTLs).
func (b *PGBus) Publish(topic string, data any) {
	raw, err := json.Marshal(data)
	if err != nil {
		b.logger.Error("cluster bus: marshal", "topic", topic, "error", err.Error())
		return
	}
	msg, _ := json.Marshal(envelope{V: busVersion, Origin: b.origin, Topic: topic, Data: raw})
	if len(msg) > maxBusPayload {
		b.logger.Error("cluster bus: event too large, dropped", "topic", topic, "bytes", len(msg))
		metrics.ClusterBusEvent("out", "dropped")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := b.db.ExecContext(ctx, `SELECT pg_notify(?, ?)`, busChannel, string(msg)); err != nil {
		b.logger.Warn("cluster bus: publish failed", "topic", topic, "error", err.Error())
		metrics.ClusterBusEvent("out", "error")
		return
	}
	metrics.ClusterBusEvent("out", "ok")
}

// Run listens until ctx is done, reconnecting with backoff. After
// every (re)connect the resync hooks run, since events may have been
// missed while the listener was down. ready, if not nil, is closed once
// the first LISTEN is in place.
func (b *PGBus) Run(ctx context.Context, ready chan<- struct{}) {
	backoff := 250 * time.Millisecond
	first := true
	for ctx.Err() == nil {
		conn, err := pgx.Connect(ctx, b.url)
		if err == nil {
			_, err = conn.Exec(ctx, "LISTEN "+busChannel)
		}
		if err != nil {
			if conn != nil {
				_ = conn.Close(context.Background())
			}
			b.logger.Warn("cluster bus: listen failed", "error", err.Error())
			sleep(ctx, backoff)
			backoff = min(backoff*2, 5*time.Second)
			continue
		}
		backoff = 250 * time.Millisecond
		if first {
			first = false
			if ready != nil {
				close(ready)
			}
		} else {
			b.runResync()
		}
		b.listen(ctx, conn)
		_ = conn.Close(context.Background())
	}
}

func (b *PGBus) listen(ctx context.Context, conn *pgx.Conn) {
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			if ctx.Err() == nil {
				b.logger.Warn("cluster bus: connection lost", "error", err.Error())
			}
			return
		}
		b.deliver([]byte(n.Payload))
	}
}

func (b *PGBus) deliver(payload []byte) {
	var env envelope
	if err := json.Unmarshal(payload, &env); err != nil || env.V > busVersion {
		metrics.ClusterBusEvent("in", "dropped")
		return
	}
	if env.Origin == b.origin {
		return
	}
	b.mu.RLock()
	subs := append([]func(json.RawMessage){}, b.subs[env.Topic]...)
	b.mu.RUnlock()
	metrics.ClusterBusEvent("in", "ok")
	for _, fn := range subs {
		fn(env.Data)
	}
}

func (b *PGBus) runResync() {
	b.mu.RLock()
	fns := append([]func(){}, b.resync...)
	b.mu.RUnlock()
	for _, fn := range fns {
		fn()
	}
}

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
