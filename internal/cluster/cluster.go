// Package cluster runs the server as one of several replicas: heartbeats, the
// shared table of connected agents, the channel to the replica that holds an
// agent's link, the event bus and the election of a leader. It needs
// PostgreSQL and S3; a single server runs none of it. See
// docs/design/multi-replica.md.
package cluster

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"sync"
	"sync/atomic"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/metrics"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Config is one replica's multi-replica configuration.
type Config struct {
	// ReplicaID names this replica; stable across restarts of the same
	// replica (a StatefulSet pod name) so its previous instance's rows
	// are reclaimed at once.
	ReplicaID string
	// Listen is the replica channel's listen address (host:port).
	Listen string
	// Advertise is the address other replicas dial (host:port).
	Advertise string
	// Secret is the deployment's shared replica secret.
	Secret []byte
	// Version is this build's version, published in the heartbeat.
	Version string
	// Formats are the on-disk formats this replica reads, published in
	// the heartbeat; nil means storage.ReadableFormats(). Tests
	// set an empty list to play an older version.
	Formats []string
	// Heartbeat is how often the heartbeat row is refreshed.
	Heartbeat time.Duration
	// Liveness is how old a heartbeat may be before its replica counts
	// as dead.
	Liveness time.Duration
	// LeaseTTL is the leader lease's time to live.
	LeaseTTL time.Duration
	// BootID tells this process apart from earlier runs of the same
	// replica; random when empty. NewBootID makes one, so the bus can
	// be built with the holder id before the node.
	BootID string
	// Logger receives the cluster's log lines.
	Logger *slog.Logger
}

// NewBootID returns a random boot id.
func NewBootID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (c Config) withDefaults() Config {
	if c.Heartbeat <= 0 {
		c.Heartbeat = 2 * time.Second
	}
	if c.Liveness <= 0 {
		c.Liveness = 5 * c.Heartbeat
	}
	if c.LeaseTTL <= 0 {
		c.LeaseTTL = 10 * time.Second
	}
	if c.Logger == nil {
		c.Logger = slog.Default()
	}
	if c.Formats == nil {
		c.Formats = storage.ReadableFormats()
	}
	return c
}

// MinSecret is the shortest replica secret New accepts. The secret
// authenticates and encrypts the replica channel, which listens on
// every interface by default, so it must not be guessable.
const MinSecret = 32

// Node is this process as a replica.
type Node struct {
	cfg     Config
	db      *storage.DB
	links   *core.AgentLinkService
	bus     Bus
	logger  *slog.Logger
	psk     []byte
	bootID  string
	started time.Time

	pool     *pool
	ln       net.Listener
	httpLn   *chanListener
	httpSrv  *http.Server
	draining atomic.Bool
	elector  *Elector

	connMu sync.Mutex
	conns  map[*link.Mux]struct{}

	// remote is a short-lived snapshot of the other replicas' presence
	// rows, so per-host "is it online" checks do not query each.
	remoteMu sync.Mutex
	remote   map[string]storage.AgentPresence
	remoteAt time.Time

	// moving lists agents whose link a draining replica is handing
	// over, until they register again.
	moveMu sync.Mutex
	moving map[string]moveEntry

	transport *http.Transport

	// formats caches the live replicas' rows for FormatReady.
	formatsMu   sync.Mutex
	formatsLive []storage.Replica
	formatsAt   time.Time
}

// remoteTTL bounds how stale the presence snapshot may be; a bus
// event from a replica that took an agent clears it at once.
const remoteTTL = 2 * time.Second

// New prepares a replica. Nothing runs until Start.
func New(db *storage.DB, links *core.AgentLinkService, bus Bus, cfg Config) (*Node, error) {
	cfg = cfg.withDefaults()
	if cfg.ReplicaID == "" {
		return nil, errors.New("cluster: replica id is empty")
	}
	if len(cfg.Secret) < MinSecret {
		return nil, fmt.Errorf("cluster: replica secret must be at least %d bytes", MinSecret)
	}
	if cfg.Advertise == "" {
		return nil, errors.New("cluster: advertise address is empty")
	}
	if bus == nil {
		bus = LocalBus{}
	}
	if cfg.BootID == "" {
		cfg.BootID = NewBootID()
	}
	n := &Node{
		cfg: cfg, db: db, links: links, bus: bus, logger: cfg.Logger,
		psk: link.ReplicaPSK(cfg.Secret), bootID: cfg.BootID,
		started: time.Now().UTC(), conns: map[*link.Mux]struct{}{},
		moving: map[string]moveEntry{},
	}
	n.pool = newPool(n)
	n.elector = NewElector(db, LeaderLease, n.Holder(), cfg.LeaseTTL, cfg.Logger)
	db.SetFormatGate(n.FormatReady)
	return n, nil
}

// ReplicaID is this replica's id.
func (n *Node) ReplicaID() string { return n.cfg.ReplicaID }

// Holder identifies this process (replica id and boot id): the lease
// holder and bus origin, so a restarted replica is a new holder.
func (n *Node) Holder() string { return n.cfg.ReplicaID + "/" + n.bootID }

// Elector is this replica's leader election.
func (n *Node) Elector() *Elector { return n.elector }

// Bus is the cross-replica event bus.
func (n *Node) Bus() Bus { return n.bus }

// LiveSince is the oldest heartbeat that still counts as live.
func (n *Node) LiveSince() time.Time { return time.Now().UTC().Add(-n.cfg.Liveness) }

// SetHTTPHandler sets the handler serving HTTP requests forwarded by
// other replicas (the same engine as the public listener). Call before
// Start.
func (n *Node) SetHTTPHandler(h http.Handler) {
	n.httpLn = newChanListener()
	n.httpSrv = &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ConnContext: func(ctx context.Context, _ net.Conn) context.Context {
			return context.WithValue(ctx, forwardedKey{}, true)
		},
	}
}

type forwardedKey struct{}

// IsForwarded reports whether ctx belongs to a request another replica
// forwarded here. Such a request is served locally, never forwarded
// again.
func IsForwarded(ctx context.Context) bool {
	v, _ := ctx.Value(forwardedKey{}).(bool)
	return v
}

// Start writes the first heartbeat, drops the presence rows a previous
// instance of this replica left, opens the replica channel and starts
// the heartbeat. It also attaches the node to the link registry.
func (n *Node) Start(ctx context.Context) error {
	if err := n.heartbeat(ctx); err != nil {
		return fmt.Errorf("cluster: first heartbeat: %w", err)
	}
	if k, err := n.db.AgentPresence().DeleteByReplica(ctx, n.cfg.ReplicaID); err != nil {
		return fmt.Errorf("cluster: reset presence: %w", err)
	} else if k > 0 {
		n.logger.Info("cluster: dropped presence rows of this replica's previous instance", "rows", k)
	}
	ln, err := net.Listen("tcp", n.cfg.Listen)
	if err != nil {
		return fmt.Errorf("cluster: listen %s: %w", n.cfg.Listen, err)
	}
	n.ln = ln
	go n.serve(ln)
	if n.httpSrv != nil {
		go func() { _ = n.httpSrv.Serve(n.httpLn) }()
	}
	n.bus.Subscribe(TopicAgentRegistered, n.onAgentRegistered)
	n.bus.Subscribe(TopicAgentRevoked, n.onAgentRevoked)
	n.bus.Subscribe(TopicAgentDisplaced, n.onAgentDisplaced)
	n.bus.Subscribe(TopicAgentsMoving, n.onAgentsMoving)
	n.bus.Subscribe(TopicAgentsMovingQuery, n.onMovingQuery)
	n.bus.OnResync(n.invalidateRemote)
	n.links.SetCluster(n, n)
	metrics.ClusterReplica(n.cfg.ReplicaID)
	go n.heartbeatLoop(ctx)
	// Agents a draining replica handed over may still be in transit:
	// ask the others what they know, so this replica waits for them too.
	n.bus.Publish(TopicAgentsMovingQuery, struct{}{})
	n.logger.Info("cluster: replica started", "replica_id", n.cfg.ReplicaID,
		"listen", ln.Addr().String(), "advertise", n.cfg.Advertise, "proto", ProtoVersion)
	return nil
}

// ListenAddr is the replica channel's bound address (tests listen on
// port 0).
func (n *Node) ListenAddr() string {
	if n.ln == nil {
		return ""
	}
	return n.ln.Addr().String()
}

func (n *Node) heartbeat(ctx context.Context) error {
	now := time.Now().UTC()
	return n.db.Replicas().Heartbeat(ctx, storage.Replica{
		ID: n.cfg.ReplicaID, BootID: n.bootID, Addr: n.cfg.Advertise, Version: n.cfg.Version,
		ProtoVersion: ProtoVersion, Draining: n.draining.Load(), StartedAt: n.started, HeartbeatAt: now,
		Formats: n.cfg.Formats,
	})
}

func (n *Node) heartbeatLoop(ctx context.Context) {
	t := time.NewTicker(n.cfg.Heartbeat)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		hctx, cancel := context.WithTimeout(ctx, n.cfg.Heartbeat)
		if err := n.heartbeat(hctx); err != nil && ctx.Err() == nil {
			n.logger.Warn("cluster: heartbeat failed", "error", err.Error())
		}
		cancel()
		if live, err := n.db.Replicas().Live(ctx, n.LiveSince()); err == nil {
			metrics.ClusterReplicasLive(len(live))
		}
	}
}

// ---- presence (core.LinkPresence) ----------------------------------

type agentRegistered struct {
	AgentID       string    `json:"agent_id"`
	ReplicaID     string    `json:"replica_id"`
	LinkSessionID string    `json:"link_session_id"`
	ConnectedAt   time.Time `json:"connected_at"`
	ClientIP      string    `json:"client_ip,omitempty"`
}

// Registered implements core.LinkPresence: this replica now holds the
// agent's link.
func (n *Node) Registered(agentID, sessionID string, peer core.LinkPeer) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	now := time.Now().UTC()
	n.landed(agentID)
	if err := n.db.AgentPresence().Upsert(ctx, storage.AgentPresence{
		AgentID: agentID, ReplicaID: n.cfg.ReplicaID, LinkSessionID: sessionID, ConnectedAt: now,
	}); err != nil {
		n.logger.Warn("cluster: presence upsert failed", "agent_id", agentID, "error", err.Error())
	}
	n.bus.Publish(TopicAgentRegistered, agentRegistered{
		AgentID: agentID, ReplicaID: n.cfg.ReplicaID, LinkSessionID: sessionID, ConnectedAt: now, ClientIP: peer.ClientIP,
	})
}

// Unregistered implements core.LinkPresence.
func (n *Node) Unregistered(agentID, sessionID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := n.db.AgentPresence().Delete(ctx, agentID, n.cfg.ReplicaID, sessionID); err != nil {
		n.logger.Warn("cluster: presence delete failed", "agent_id", agentID, "error", err.Error())
	}
}

// onAgentRegistered: another replica took an agent. Close this
// replica's leftover link to it, if it is older, and refresh the
// snapshot.
func (n *Node) onAgentRegistered(raw json.RawMessage) {
	var ev agentRegistered
	if json.Unmarshal(raw, &ev) != nil || ev.AgentID == "" {
		return
	}
	n.invalidateRemote()
	n.landed(ev.AgentID)
	if ev.ReplicaID != n.cfg.ReplicaID && !ev.ConnectedAt.IsZero() {
		n.links.CloseIfConnectedBefore(ev.AgentID, ev.ConnectedAt, core.LinkPeer{ClientIP: ev.ClientIP})
	}
}

// LinkDisplaced tells the other replicas that a newer link of an agent
// displaced one held here (core.AgentLinkService calls it).
func (n *Node) LinkDisplaced(d core.LinkDisplaced) { n.bus.Publish(TopicAgentDisplaced, d) }

func (n *Node) onAgentDisplaced(raw json.RawMessage) {
	var d core.LinkDisplaced
	if json.Unmarshal(raw, &d) == nil && d.AgentID != "" {
		n.links.NoteDisplaced(d)
	}
}

// agentRevoked is a revocation another replica relays: an agent whose
// links must end (Serial 0), or one certificate.
type agentRevoked struct {
	AgentID   string `json:"agent_id,omitempty"`
	ProjectID string `json:"project_id,omitempty"`
	Serial    int64  `json:"serial,omitempty"`
}

// AgentRevoked implements core.RevocationRelay.
func (n *Node) AgentRevoked(agentID string) {
	n.bus.Publish(TopicAgentRevoked, agentRevoked{AgentID: agentID})
}

// CertRevoked implements core.RevocationRelay.
func (n *Node) CertRevoked(projectID string, serial int64, agentID string) {
	n.bus.Publish(TopicAgentRevoked, agentRevoked{AgentID: agentID, ProjectID: projectID, Serial: serial})
}

// onAgentRevoked closes this replica's links a revocation on another
// replica ended.
func (n *Node) onAgentRevoked(raw json.RawMessage) {
	var ev agentRevoked
	if json.Unmarshal(raw, &ev) != nil {
		return
	}
	var closed int
	switch {
	case ev.Serial != 0 && ev.ProjectID != "":
		closed = n.links.CloseCertLocal(ev.ProjectID, ev.Serial, ev.AgentID)
	case ev.AgentID != "":
		closed = n.links.CloseAgentLocal(ev.AgentID)
	}
	if closed > 0 {
		n.logger.Info("cluster: closed revoked agent links", "agent_id", ev.AgentID,
			"project_id", ev.ProjectID, "serial", ev.Serial, "links", closed)
	}
}

func (n *Node) invalidateRemote() {
	n.remoteMu.Lock()
	n.remoteAt = time.Time{}
	n.remoteMu.Unlock()
}

// snapshot returns the other live replicas' presence rows, refreshed
// when older than remoteTTL (or invalidated).
func (n *Node) snapshot() map[string]storage.AgentPresence {
	n.remoteMu.Lock()
	defer n.remoteMu.Unlock()
	if n.remote != nil && time.Since(n.remoteAt) < remoteTTL {
		return n.remote
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	rows, err := n.db.AgentPresence().LiveRemote(ctx, n.LiveSince(), n.cfg.ReplicaID)
	if err != nil {
		n.logger.Warn("cluster: presence lookup failed", "error", err.Error())
		if n.remote == nil {
			return map[string]storage.AgentPresence{}
		}
		return n.remote
	}
	m := make(map[string]storage.AgentPresence, len(rows))
	for _, r := range rows {
		m[r.AgentID] = r
	}
	n.remote, n.remoteAt = m, time.Now()
	return m
}

// ---- remote links (core.RemoteLinks) --------------------------------

// Lookup implements core.RemoteLinks.
func (n *Node) Lookup(agentID string) (*link.Session, string, bool) {
	// Before the snapshot: an agent that lands in between is in neither.
	e, moving := n.movingFrom(agentID)
	p, ok := n.snapshot()[agentID]
	if !ok {
		if moving {
			return n.movingSession(agentID, e), "", true
		}
		return nil, "", false
	}
	return link.NewRemoteSession(n.agentOpener(agentID, p), p.LinkSessionID), p.LinkSessionID, true
}

// RemoteIDs implements core.RemoteLinks.
func (n *Node) RemoteIDs() []string {
	snap := n.snapshot()
	out := make([]string, 0, len(snap))
	for id := range snap {
		out = append(out, id)
	}
	return out
}

// agentOpener opens a forwarded stream to agentID on the replica p
// names. If that replica no longer holds the agent (it moved, or is
// handing it over while draining), the stream opens wherever the agent
// lands: at once when the presence already shows it elsewhere, after
// waiting for it when it is announced as moving.
func (n *Node) agentOpener(agentID string, p storage.AgentPresence) link.StreamOpener {
	return func(ctx context.Context) (io.ReadWriteCloser, error) {
		start := time.Now()
		st, err := n.openAgentStream(ctx, p.ReplicaAddr, agentID)
		if err != nil {
			// Not there (any more), or its replica already left: wait for
			// the agent to land. It may just have, so look in any case.
			metrics.ClusterForward("out", "agent_stream", codeNotHere)
			until := time.Now().Add(movePoll) // one more look, as before
			if e, moving := n.movingFrom(agentID); moving {
				until = e.until
			}
			st, err = n.awaitAgent(ctx, agentID, p.ReplicaID, until)
		}
		if err != nil {
			metrics.ClusterForward("out", "agent_stream", "error")
			return nil, err
		}
		metrics.ClusterForward("out", "agent_stream", "ok")
		metrics.ClusterForwardOpen("agent_stream", time.Since(start).Seconds())
		return st, nil
	}
}

func (n *Node) openAgentStream(ctx context.Context, addr, agentID string) (io.ReadWriteCloser, error) {
	st, resp, err := n.pool.open(ctx, addr, request{
		Op: opAgentStream, AgentID: agentID, Endless: link.IsEndless(ctx), Continuing: link.IsContinuing(ctx),
	})
	if err != nil {
		return nil, err
	}
	return agentStream{st, resp.Preparing}, nil
}

// agentStream also tells the session about the agent, as its replica said.
type agentStream struct {
	net.Conn
	preparing bool
}

// Preparing is link.Session.Preparing.
func (s agentStream) Preparing() bool { return s.preparing }

// ---- HTTP forwarding ------------------------------------------------

// OwnerOf returns the channel address of the replica holding agentID's
// link, when that is another live replica.
func (n *Node) OwnerOf(agentID string) (addr string, ok bool) {
	if _, _, local := n.links.GetLocal(agentID); local {
		return "", false
	}
	p, ok := n.snapshot()[agentID]
	if !ok {
		return "", false
	}
	return p.ReplicaAddr, true
}

// AddrOf returns the channel address of another live replica.
func (n *Node) AddrOf(ctx context.Context, replicaID string) (addr string, ok bool) {
	if replicaID == n.cfg.ReplicaID {
		return "", false
	}
	live, err := n.liveReplicas(ctx)
	if err != nil {
		n.logger.Warn("cluster: replica lookup failed", "error", err.Error())
	}
	for _, r := range live {
		if r.ID == replicaID {
			return r.Addr, true
		}
	}
	return "", false
}

// ForwardHTTP proxies r to the replica at addr, which serves it with
// its own handler (re-authenticating the caller) and never forwards it
// again. WebSocket upgrades pass through.
func (n *Node) ForwardHTTP(w http.ResponseWriter, r *http.Request, addr string) {
	start := time.Now()
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme = "http"
			pr.Out.URL.Host = addr
			pr.Out.Host = r.Host
			pr.SetXForwarded()
		},
		Transport: n.httpTransport(),
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			metrics.ClusterForward("out", "http", "error")
			n.logger.Warn("cluster: forward http failed", "replica", addr, "error", err.Error())
			http.Error(w, `{"error":"agent's replica unreachable"}`, http.StatusBadGateway)
		},
		ModifyResponse: func(*http.Response) error {
			metrics.ClusterForward("out", "http", "ok")
			metrics.ClusterForwardOpen("http", time.Since(start).Seconds())
			return nil
		},
	}
	proxy.ServeHTTP(w, r)
}

func (n *Node) httpTransport() http.RoundTripper {
	n.connMu.Lock()
	defer n.connMu.Unlock()
	if n.transport == nil {
		n.transport = &http.Transport{
			DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
				st, _, err := n.pool.open(ctx, addr, request{Op: opHTTP})
				return st, err
			},
			MaxIdleConnsPerHost: 8,
			IdleConnTimeout:     60 * time.Second,
		}
	}
	return n.transport
}

// ---- lifecycle ------------------------------------------------------

func (n *Node) trackConn(s *link.Mux) {
	n.connMu.Lock()
	n.conns[s] = struct{}{}
	n.connMu.Unlock()
}

func (n *Node) untrackConn(s *link.Mux) {
	n.connMu.Lock()
	delete(n.conns, s)
	n.connMu.Unlock()
}

// Draining reports whether BeginDrain was called.
func (n *Node) Draining() bool { return n.draining.Load() }

// BeginDrain starts this replica's drain: it publishes the
// draining flag in its heartbeat and gives up the leader lease, so the
// singleton work moves to another replica at once. The server's drain
// (internal/drain) then hands the agent links over with
// core.AgentLinkService.Handover, announcing them with AnnounceMoving.
func (n *Node) BeginDrain(ctx context.Context) {
	n.draining.Store(true)
	_ = n.heartbeat(ctx)
	n.elector.Resign()
}

// Close leaves the cluster: the presence rows and the heartbeat row of
// this replica are removed so others stop routing here, and the
// channel closes. Call after the HTTP server stopped.
func (n *Node) Close(ctx context.Context) {
	n.draining.Store(true)
	if _, err := n.db.AgentPresence().DeleteByReplica(ctx, n.cfg.ReplicaID); err != nil {
		n.logger.Warn("cluster: drop presence on exit", "error", err.Error())
	}
	if err := n.db.Replicas().Delete(ctx, n.cfg.ReplicaID); err != nil {
		n.logger.Warn("cluster: drop heartbeat on exit", "error", err.Error())
	}
	if n.ln != nil {
		_ = n.ln.Close()
	}
	if n.httpLn != nil {
		_ = n.httpLn.Close()
	}
	n.pool.closeAll()
	n.connMu.Lock()
	conns := n.conns
	n.conns = map[*link.Mux]struct{}{}
	n.connMu.Unlock()
	for s := range conns {
		_ = s.Close()
	}
}
