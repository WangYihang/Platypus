package operations

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/hostfacts/neighbours"
	"github.com/WangYihang/Platypus/internal/hostmetrics"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/logfwd"
	"github.com/WangYihang/Platypus/internal/logingest"
	"github.com/WangYihang/Platypus/internal/metrics"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// AgentLinkDeps are what serving agent links needs besides the DB and
// the link service.
type AgentLinkDeps struct {
	// Approval decides whether enrolled hosts wait for approval. Nil:
	// they do, unless their token auto-approves.
	Approval ApprovalPolicy
	// Logs serves the agents' log forwarding streams. Nil refuses
	// them, and agents stop forwarding on that link.
	Logs *logingest.Hub
	// Metrics takes in the agents' usage samples. Nil refuses
	// them, and agents measure nothing on that link.
	Metrics *hostmetrics.Hub
	// OnConnect runs with the agent id once its link is registered
	// (the resumable runner's wake, #432).
	OnConnect func(agentID string)
	// SystemPlugins, when set, reconciles the agent's system plugins
	// against its host's baseline after each connect; the control
	// proof, the @reboot job and the inventory are refreshed after it.
	// Nil skips all of that.
	SystemPlugins func(ctx context.Context, agent *core.AgentStreams, host *storage.Host)
}

// AgentLink is an accepted agent link: Welcome is the answer the agent
// gets; Serve runs the link when Welcome lets it in.
type AgentLink struct {
	Welcome link.Welcome
	s       *Service
	agent   authz.Agent
	// caller is the agent as accept_agent_link was called, for the
	// operations the link runs on its behalf (renew_agent_cert).
	caller *Caller
	// cert is the DER certificate the link was let in with.
	cert  []byte
	relay *link.HelloRelay
	// seen is AgentLinkPeer.Seen.
	seen string
	// endedBy is who said that the link ended, once it did.
	endedBy string
	// unsure are sessions whose insert was cut off: they may be stored.
	unsure []string
	// addresses: the agent takes the addresses of the server, and has told.
	addresses bool
	told      []string
}

// AgentLinkPeer is the connection an agent link arrived on.
type AgentLinkPeer struct {
	RemoteAddr string
	ClientIP   string
	UserAgent  string
	// Seen is the public address of the host itself, "" if a proxy is between.
	Seen string
	// IngressAddr is the address agents dial, recorded on the session.
	IngressAddr string
	// Start is when the link request arrived.
	Start time.Time
}

// hostHeartbeatInterval is comfortably below HostOnlineWindow, so one
// missed tick does not grey the presence dot.
const hostHeartbeatInterval = 20 * time.Second

// Serve runs the link on conn (the encrypted connection the handshake
// produced) until it ends: the yamux session, its registration in the
// link service (displacing a stale one), the host's bookkeeping and the
// streams the agent opens. ctx ends with the request.
func (l *AgentLink) Serve(ctx context.Context, conn net.Conn, peer AgentLinkPeer) {
	defer drain.FromContext(ctx).TrackLink()()
	l.seen = peer.Seen
	agentID, projectID := l.agent.AgentID, l.agent.ProjectID
	sess, err := link.NewServerSession(conn)
	if err != nil {
		_ = conn.Close()
		log.L.Warn("link.yamux_init_failed", "agent_id", agentID, "project_id", projectID,
			"client_ip", peer.ClientIP, "error", err.Error())
		return
	}
	defer func() { _ = sess.Close() }()

	// Before anybody can use the link: a new agent has no plugins yet.
	sess.SetPreparing(l.s.db != nil && l.s.agentLinks.SystemPlugins != nil)
	linkSessionID, prev := l.s.links.RegisterPeer(agentID, sess, core.LinkPeer{ProjectID: projectID, ClientIP: peer.ClientIP})
	if prev != nil {
		_ = prev.Close()
	}
	defer func() {
		l.s.links.Unregister(agentID, sess)
		log.L.Info("link.unregistered", "agent_id", agentID, "project_id", projectID,
			"link_session_id", linkSessionID, "elapsed_ms", time.Since(peer.Start).Milliseconds())
	}()
	// The handshake began before the drain, and the hand-over may have made its
	// list already: nobody would end this link.
	if drain.FromContext(ctx).Draining() {
		return
	}
	log.L.Info("link.connected", "agent_id", agentID, "project_id", projectID, "link_session_id", linkSessionID,
		"remote_addr", peer.RemoteAddr, "client_ip", peer.ClientIP)

	// The agent reads as online now: wake jobs waiting for it.
	if fn := l.s.agentLinks.OnConnect; fn != nil {
		l.s.recording.take(ctx, func() { fn(agentID) })
	}
	if l.s.db != nil {
		stop := l.startHostBookkeeping(ctx, sess, peer)
		defer stop()
	}
	l.acceptStreams(ctx, sess, linkSessionID, peer.Start)
}

// maxConnectWork is how many connecting agents are checked, how many recorded,
// how many refreshed, and how many collected from, at once. More are not
// faster, as the database has one writer. When all come at once after a
// restart, everybody else would wait behind them for a connection to it.
const maxConnectWork = 8

// maxInstalling is how many hosts get their plugins at once. These are more, as
// the server mostly waits for the host, which checks and stores one after the
// other, and seldom needs the database.
const maxInstalling = 16

// turnMost is how long a turn lasts. A step usually takes well under a
// second. One that takes longer than this mostly waits for a host that
// does not answer, for minutes: it goes on, but no longer holds up others.
// While writers wait for the database, it keeps its turn: then the host is not
// what is slow, and one more would only make their line longer, until what the
// hosts sent is thrown away because it could not be stored in time.
const turnMost = 5 * time.Second

// turns lets a limited number of callers work at once, first come, first
// served.
type turns struct {
	most chan struct{}
	// crowded says that writers wait for the database.
	crowded func() bool
}

func newTurns(most int, crowded func() bool) turns {
	return turns{most: make(chan struct{}, most), crowded: crowded}
}

// take waits for a turn and runs do. It returns false, without running it,
// when ctx ends or the server stops first.
func (t turns) take(ctx context.Context, do func()) bool {
	select {
	case t.most <- struct{}{}:
	case <-ctx.Done():
		return false
	}
	giveBack := sync.OnceFunc(func() { <-t.most })
	defer giveBack()
	// When the server stops, the contexts of the links end one after another:
	// each that ends gives its turn to a link whose own has not ended yet.
	if ctx.Err() != nil || drain.FromContext(ctx).Draining() {
		return false
	}
	stop := t.giveBackAfter(turnMost, giveBack)
	defer stop()
	do()
	return true
}

// giveBackAfter calls giveBack once a turn has lasted most and no writers wait,
// unless stop is called first.
func (t turns) giveBackAfter(most time.Duration, giveBack func()) (stop func()) {
	done := make(chan struct{})
	go func() {
		tick := time.NewTicker(most)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				if !t.crowded() {
					giveBack()
					return
				}
			}
		}
	}()
	return sync.OnceFunc(func() { close(done) })
}

// AcceptTurn runs do, which decides about an agent that connects, at its turn.
// It returns false, without running it, when ctx ends first.
func (s *Service) AcceptTurn(ctx context.Context, do func()) bool { return s.accepting.take(ctx, do) }

// startHostBookkeeping launches the per-link background work and
// returns the function that ends it.
func (l *AgentLink) startHostBookkeeping(ctx context.Context, sess *link.Session, peer AgentLinkPeer) func() {
	dr := drain.FromContext(ctx)
	// A server that stops need not look after its hosts: it would hold up the
	// end of their links, and the database.
	workCtx, endWork := dr.UntilBegin(ctx)
	connected, told := dr.TrackLink(), dr.TrackLink()
	go func() {
		defer connected()
		_ = log.Guard("the work after an agent's connect", func() error {
			l.afterConnect(workCtx, sess)
			return nil
		})
	}()
	go func() {
		defer told()
		_ = log.Guard("the hosts that carry others", func() error {
			l.tellRelayHosts(workCtx, sess, peer.ClientIP)
			return nil
		})
	}()
	// Keep hosts.last_seen_at and the latency fresh for the whole of a
	// quiet link.
	live := &liveSession{} // none after the drain has closed all
	l.s.recording.take(workCtx, func() { live.id = l.startLiveSession(workCtx, peer) })
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		l.heartbeat(workCtx, sess, peer, live)
	}()
	return func() {
		endWork()
		// A ping that waits for its answer ends with the session.
		_ = sess.Close()
		<-stopped
		l.endLiveSession(ctx, live)
	}
}

// liveSession is the row of a link in the sessions.
type liveSession struct {
	id   string // "" until it could be stored
	rtt  *int64 // the last round trip in milliseconds
	told bool   // that there is one
}

// measured notes a round trip. The first is stored at once, the last at the end.
func (l *AgentLink) measured(ctx context.Context, live *liveSession, ms *int64) {
	if ms != nil {
		live.rtt = ms
	}
	if live.told || live.id == "" || live.rtt == nil {
		return
	}
	if err := l.s.db.Sessions().SetRTT(ctx, live.id, *live.rtt); err != nil {
		log.Debug("agent link: round trip of session %s: %v", live.id, err)
		return
	}
	live.told = true
}

// afterConnect refreshes what is known about the host, the host row first: it
// holds what the agent supports, which the plugin reconciler must judge as of
// now.
//
// Every step waits for a turn of its own, as all agents come at once after a
// restart, and slow hosts must not hold up the others. It stops waiting when
// ctx, the link's, ends; the next connect queues again.
func (l *AgentLink) afterConnect(ctx context.Context, sess *link.Session) {
	defer prepared(ctx, sess)
	var host *storage.Host
	if !l.s.refreshing.take(ctx, func() { host = l.refreshHost(ctx) }) || !l.admitted(sess, host) {
		return
	}
	fn := l.s.agentLinks.SystemPlugins
	if fn == nil {
		return
	}
	ctx = storage.InBackground(ctx)
	agentID, projectID := l.agent.AgentID, l.agent.ProjectID
	collect := func(do func()) bool { return l.s.collecting.take(ctx, do) }
	prepare := func(do func()) bool { return l.s.pluginTurns.take(ctx, do) }
	// First, as plugins may be called already, and again after those of the
	// server: a new version starts without settings.
	if !prepare(func() { l.s.giveAgentSettings(ctx, agentID) }) || !prepare(func() { l.reconcile(ctx, sess, host, fn) }) ||
		!prepare(func() { l.s.giveAgentSettings(ctx, agentID) }) {
		return
	}
	if ctx.Err() != nil {
		return
	}
	sess.SetPreparing(false)
	// On Linux only the sys-info plugin knows the machine id, and a new host
	// has the plugin only now.
	if host == nil || host.MachineID == "" {
		if !l.s.refreshing.take(ctx, func() { host = l.refreshHost(ctx) }) || !l.admitted(sess, host) {
			return
		}
	}
	if collect(func() {
		hooks := NewHostHooks(l.s.db, l.s.links)
		hooks.WriteControlProof(ctx, agentID, projectID)
		hooks.InstallCronReboot(ctx, agentID, projectID)
	}) {
		inventory.CollectOnConnect(ctx, l.s.db, l.s.links, settings.New(l.s.db, nil), agentID, projectID, collect)
	}
}

// pluginSyncTimeout bounds one connect's plugin reconcile.
const pluginSyncTimeout = 5 * time.Minute

// prepared notes that sess has its plugins now. When the server stops, those
// that are missing still come, over the next link.
func prepared(ctx context.Context, sess *link.Session) {
	if ctx.Err() == nil {
		sess.SetPreparing(false)
	}
}

// reconcile runs the system plugin reconciler for the agent's host.
func (l *AgentLink) reconcile(ctx context.Context, sess *link.Session, host *storage.Host, fn func(context.Context, *core.AgentStreams, *storage.Host)) {
	busy := l.s.installing(l.agent.AgentID)
	busy.Lock()
	defer busy.Unlock()
	if ctx.Err() != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, pluginSyncTimeout)
	defer cancel()
	if host == nil {
		h, err := l.s.db.Hosts().GetByAgentID(ctx, l.agent.AgentID)
		if err != nil {
			if !errors.Is(err, storage.ErrNotFound) {
				log.L.Warn("plugin sync: lookup host", "agent_id", l.agent.AgentID, "error", err.Error())
			}
			return
		}
		host = h
	}
	fn(ctx, core.Streams(sess, authz.AsAgent()), host)
}

const (
	// maxAgentStreams is how many streams of its own an agent may have
	// open on one link; what is not read of each can be 2 MiB. Agents open
	// one of a kind at a time, of three kinds so far: log forwarding,
	// certificate renewal and the questions about arrivals.
	maxAgentStreams = 8
	// streamPlaceWait is how long one more may wait: the end of a stream
	// that the agent closed is noticed a little later.
	streamPlaceWait = time.Second
	// streamHeaderTimeout is how long the header of such a stream may
	// take to arrive. Agents send it right after opening the stream.
	streamHeaderTimeout = 30 * time.Second
)

// acceptStreams runs the stream accept loop until the link ends. An
// agent that opens more than maxAgentStreams ends it: refusing the
// stream alone would keep it, and what was sent on it, until the agent
// closes it too.
func (l *AgentLink) acceptStreams(ctx context.Context, sess *link.Session, linkSessionID string, start time.Time) {
	open := make(chan struct{}, maxAgentStreams)
	for {
		stream, err := sess.AcceptRaw()
		if err == nil {
			select {
			case open <- struct{}{}:
			case <-time.After(streamPlaceWait):
				err = fmt.Errorf("the agent opened more than %d streams", maxAgentStreams)
			}
		}
		if err != nil {
			l.endedBy = endedBy(ctx, err)
			l.logLinkEnd(ctx, linkSessionID, start, err)
			return
		}
		go func() {
			defer func() { <-open }()
			_ = log.Guard("an agent's stream", func() error {
				l.serveStream(ctx, sess, stream, linkSessionID, streamHeaderTimeout)
				return nil
			})
		}()
	}
}

// serveStream reads the header of a stream the agent opened, within
// headerTimeout, and serves it. It returns once the stream is gone:
// closed by the agent as well, or given up by the multiplexer.
func (l *AgentLink) serveStream(ctx context.Context, sess *link.Session, stream net.Conn, linkSessionID string, headerTimeout time.Duration) {
	defer func() {
		_ = stream.Close()
		_ = stream.SetReadDeadline(time.Time{})
		_, _ = io.Copy(io.Discard, stream)
	}()
	fields := []any{"agent_id", l.agent.AgentID, "project_id", l.agent.ProjectID, "link_session_id", linkSessionID}
	_ = stream.SetReadDeadline(time.Now().Add(headerTimeout))
	hdr, budgeted, err := sess.Begin(stream)
	if err != nil {
		log.L.Debug("link.stream_header_failed", append(fields, "error", err.Error())...)
		return
	}
	_ = stream.SetReadDeadline(time.Time{})
	log.L.Debug("link.stream_accept", append(fields,
		"stream_type", hdr.GetType().String(), "correlation_id", hdr.GetCorrelationId())...)
	if link.IsArrivals(hdr) {
		link.ServeArrivals(stream)
		return
	}
	l.dispatchStream(ctx, hdr, budgeted)
}

func endedBy(ctx context.Context, err error) string {
	switch {
	case ctx.Err() != nil || drain.FromContext(ctx).Draining():
		return storage.EndedByServer
	case errors.Is(err, io.EOF):
		return storage.EndedByPeer
	default:
		return storage.EndedByNotice
	}
}

func (l *AgentLink) logLinkEnd(ctx context.Context, linkSessionID string, start time.Time, err error) {
	fields := []any{
		"agent_id", l.agent.AgentID, "project_id", l.agent.ProjectID,
		"link_session_id", linkSessionID, "elapsed_ms", time.Since(start).Milliseconds(),
	}
	switch {
	case errors.Is(err, io.EOF):
		metrics.AgentDisconnect("peer_closed")
		log.L.Info("link.disconnected", append(fields, "reason", "peer_eof")...)
	case ctx.Err() != nil:
		// Shutdown via our own Close: a clean exit.
		metrics.AgentDisconnect("server_closed")
		log.L.Info("link.disconnected", append(fields, "reason", "ctx_cancelled")...)
	default:
		metrics.AgentDisconnect("error")
		log.L.Warn("link.accept_failed", append(fields, "error", err.Error())...)
	}
}

// recordAgentEvent writes an activity row of the agent's own: the
// session it opened or closed.
func (l *AgentLink) recordAgentEvent(ctx context.Context, in activity.Input) {
	pid := l.agent.ProjectID
	in.ProjectID = &pid
	in.ActorType, in.ActorUser = storage.ActorTypeAgent, l.agent.AgentID
	in.Category = storage.CategorySession
	in.TargetType, in.TargetID = "agent", l.agent.AgentID
	activity.RecordWithContext(ctx, in)
}

// mostQuiet is far more than an agent goes without a link, and no overflow.
const mostQuiet = 365 * 24 * time.Hour

// way is what the agent said about how it got here.
func (l *AgentLink) way() (w storage.SessionWay) {
	if l.relay == nil {
		return w
	}
	_, w.Through = l.reported("")
	if slices.Contains(link.Lefts, l.relay.Why) {
		w.Why = l.relay.Why
	}
	w.Quiet = time.Duration(min(max(l.relay.QuietMS, 0), mostQuiet.Milliseconds())) * time.Millisecond
	return w
}

// recentPings are the last round trips measured on a link, the newest
// last, at most latencyPings of them.
type recentPings []time.Duration

const latencyPings = 5

// add takes in a round trip and returns the host's latency in
// milliseconds: the shortest one kept, which is the path without what
// queued on the link just then (a file transfer, a plugin install).
func (p *recentPings) add(rtt time.Duration) int64 {
	*p = append(*p, rtt)
	if len(*p) > latencyPings {
		*p = (*p)[1:]
	}
	return slices.Min(*p).Round(time.Millisecond).Milliseconds()
}

// heartbeat measures the round trip to the agent and bumps
// hosts.last_seen_at, at once and then every hostHeartbeatInterval until
// ctx ends (the link drops). It also records the link's session where
// that has not worked yet, and returns the session id.
func (l *AgentLink) heartbeat(ctx context.Context, sess *link.Session, peer AgentLinkPeer, live *liveSession) {
	// All agents connect within seconds after a restart of the server; the
	// second beat comes at a random time, or they would write together ever after.
	t := time.NewTimer(rand.N(hostHeartbeatInterval)) //nolint:gosec // G404: only spreads the writes, nothing secret
	defer t.Stop()
	var pings recentPings
	beats := l.s.db.Heartbeat(l.agent.AgentID)
	defer beats.End()
	for first := true; ; first = false {
		var latency *int64
		// A failed ping says nothing: the link's keepalive ends a dead one.
		if rtt, err := sess.Ping(); err == nil {
			ms := pings.add(rtt)
			latency = &ms
		}
		if ctx.Err() != nil {
			return
		}
		beat := func() {
			l.tellAddresses(ctx, sess)
			err := beats.Beat(ctx, time.Now(), latency)
			// Not found: the re-check of live links ends this one.
			if err != nil && !errors.Is(err, storage.ErrNotFound) {
				log.Debug("agent link: heartbeat last_seen for %s: %v", l.agent.AgentID, err)
			}
			// After the heartbeat, which a slow write must not hold up.
			l.measured(ctx, live, latency)
		}
		if first {
			l.s.recording.take(ctx, beat)
		} else {
			beat()
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			t.Reset(hostHeartbeatInterval)
			if live.id == "" {
				live.id = l.startLiveSession(ctx, peer)
			}
		}
	}
}

// tellAddresses sends the agent the addresses of the server if they are others
// than the last ones. Only heartbeat calls it.
func (l *AgentLink) tellAddresses(ctx context.Context, sess *link.Session) {
	if !l.addresses || l.s.settings == nil {
		return
	}
	addrs := l.s.settings.AddressesForAgents(ctx)
	if len(addrs) == 0 || slices.Equal(addrs, l.told) {
		return
	}
	if err := sendFrame(sess, v2pb.StreamType_STREAM_TYPE_SERVER_ADDRESSES, &v2pb.ServerAddresses{Addresses: addrs}); err != nil {
		log.L.Warn("agent not told of the addresses of the server", "agent_id", l.agent.AgentID, "error", err.Error())
		return
	}
	l.told = addrs
}

// dispatchStream serves a stream the agent opened: log forwarding, usage
// samples and certificate renewal. Anything else is rejected so the agent knows
// this build does not understand it.
func (l *AgentLink) dispatchStream(ctx context.Context, hdr *v2pb.StreamHeader, stream io.ReadWriteCloser) {
	defer func() { _ = stream.Close() }()
	switch hdr.GetType() {
	case v2pb.StreamType_STREAM_TYPE_LOG_FORWARD:
		l.serveLogStream(ctx, stream)
		return
	case v2pb.StreamType_STREAM_TYPE_HOST_METRICS:
		l.serveMetricsStream(ctx, stream)
		return
	case v2pb.StreamType_STREAM_TYPE_CERT_RENEW:
		l.serveCertRenew(ctx, stream)
		return
	}
	rej := &v2pb.StreamReject{
		Code:    "unsupported_type",
		Message: fmt.Sprintf("agent link: no handler for %s yet", hdr.Type),
	}
	if err := link.WriteFrame(stream, rej); err != nil {
		log.Warn("agent link: %s reject write for %s: %v", l.agent.AgentID, hdr.Type, err)
	}
}

// serveLogStream runs the agent's log forwarding stream until it or the
// link ends.
func (l *AgentLink) serveLogStream(ctx context.Context, stream io.ReadWriter) {
	hub := l.s.agentLinks.Logs
	if hub == nil {
		_ = logingest.Reject(stream, "unsupported_type", "log forwarding is not enabled on this server")
		return
	}
	var labels logingest.Labels
	var level logfwd.Level
	if !l.s.recording.take(ctx, func() { labels, level = l.logStreamContext(ctx) }) {
		return
	}
	if err := hub.Serve(ctx, stream, labels, level); err != nil && ctx.Err() == nil {
		log.L.Debug("link.log_stream_ended", "agent_id", l.agent.AgentID, "project_id", l.agent.ProjectID, "error", err.Error())
	}
}

// serveMetricsStream takes in the agent's usage samples until the stream
// or the link ends.
func (l *AgentLink) serveMetricsStream(ctx context.Context, stream io.ReadWriter) {
	hub := l.s.agentLinks.Metrics
	if hub == nil {
		_ = hostmetrics.Reject(stream, "unsupported_type", "usage is not recorded on this server")
		return
	}
	if err := hub.Serve(ctx, stream, l.agent.ProjectID, l.agent.AgentID); err != nil && ctx.Err() == nil {
		log.L.Debug("link.metrics_stream_ended", "agent_id", l.agent.AgentID, "project_id", l.agent.ProjectID, "error", err.Error())
	}
}

// logStreamContext resolves the labels of the agent's forwarded lines
// from the server's own records, and its project's forwarding level.
func (l *AgentLink) logStreamContext(ctx context.Context) (logingest.Labels, logfwd.Level) {
	labels := logingest.Labels{ProjectID: l.agent.ProjectID, AgentID: l.agent.AgentID}
	if l.s.db == nil {
		return labels, logfwd.DefaultLevel
	}
	if host, err := l.s.db.Hosts().GetByAgentID(ctx, l.agent.AgentID); err == nil {
		labels.HostID, labels.Hostname, labels.AgentVersion = host.ID, host.Hostname, host.BuildVersion
	}
	return labels, ProjectLogLevel(ctx, l.s.db, l.agent.ProjectID)
}

// refreshHost asks the agent for a sys-info snapshot and merges it into
// its host row, the row's metrics snapshot and its runtime
// advertisement. Bounded, so a wedged agent leaks no goroutine.
// Returns the host row, nil if it could not be written.
func (l *AgentLink) refreshHost(ctx context.Context) *storage.Host {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	agentID, projectID := l.agent.AgentID, l.agent.ProjectID
	resp, err := core.CallAgentRPC(ctx, l.s.links, authz.AsAgent(), agentID, l.s.sysInfoRequest(ctx, &l.seen))
	if err != nil {
		log.Debug("agent link: sys info refresh failed for %s: %v", agentID, err)
		return nil
	}
	s := resp.GetSysInfo()
	if s == nil {
		return nil
	}
	CleanReported(s)
	host, err := l.s.db.Hosts().Upsert(ctx, sysInfoIdentity(agentID, projectID, s))
	if err != nil {
		log.Warn("agent link: host upsert failed: agent=%s err=%v", agentID, err)
		return nil
	}
	logConflict("agent link", projectID, host)
	l.relabelLogs(host)
	l.storeMetrics(ctx, host, s)
	// The agent's own advertisement, sent even when the
	// sys-info plugin failed; absent on older agents (NULL = legacy).
	if err := l.s.db.Hosts().SetAgentSupport(ctx, agentID, AgentSupportFromProto(s.GetAgentSupport())); err != nil {
		log.Warn("agent link: store agent support failed: agent=%s err=%v", agentID, err)
	}
	return host
}

// admitted checks the approval again after the refresh. host is the row that
// the refresh wrote; nil means none, and the stored one counts. Without an
// approved row the link closes: the host can have been removed since
// accept_agent_link, and the refresh recorded it anew.
func (l *AgentLink) admitted(sess *link.Session, host *storage.Host) bool {
	if host == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		h, err := l.s.db.Hosts().GetByAgentID(ctx, l.agent.AgentID)
		switch {
		case errors.Is(err, storage.ErrNotFound):
			log.L.Warn("link.closed_unrecorded", "agent_id", l.agent.AgentID, "project_id", l.agent.ProjectID)
			_ = sess.Close()
			return false
		case err != nil:
			// The re-check of live links looks again.
			log.L.Warn("link.host_lookup_failed", "agent_id", l.agent.AgentID, "error", err.Error())
			return true
		}
		host = h
	}
	if host.ApprovalStatus == storage.HostApprovalApproved {
		return true
	}
	log.L.Warn("link.closed_unapproved", "agent_id", l.agent.AgentID, "project_id", l.agent.ProjectID,
		"host_id", host.ID, "approval", string(host.ApprovalStatus), "conflict_host_id", host.ConflictHostID)
	_ = sess.Close()
	return false
}

// storeMetrics keeps the snapshot's resource usage on the host.
func (l *AgentLink) storeMetrics(ctx context.Context, host *storage.Host, s *v2pb.SysInfoResponse) {
	if s.GetCpuPercent() <= 0 && s.GetMemTotal() == 0 && s.GetDiskTotal() == 0 {
		return
	}
	sampledAt := s.GetSampledAtUnix()
	if sampledAt == 0 {
		sampledAt = time.Now().Unix()
	}
	if err := l.s.db.Hosts().SetMetricsSnapshot(ctx, &storage.HostMetricsSnapshot{
		HostID: host.ID, ProjectID: l.agent.ProjectID, CPUPercent: s.GetCpuPercent(),
		MemUsedBytes: int64(s.GetMemUsed()), MemTotalBytes: int64(s.GetMemTotal()),
		DiskUsedBytes: int64(s.GetDiskUsed()), DiskTotalBytes: int64(s.GetDiskTotal()),
		SampledAtUnix: sampledAt,
	}); err != nil {
		log.Warn("agent link: store metrics snapshot failed: agent=%s err=%v", l.agent.AgentID, err)
	}
}

// sysInfoIdentity is the host identity a sys-info snapshot reports.
// The agent reports it, so it is no proof of anything: Upsert matches
// it against rows of other agents only to mark a conflict, never to
// re-bind one (see storage.HostRepo.Upsert).
func sysInfoIdentity(agentID, projectID string, s *v2pb.SysInfoResponse) *storage.HostIdentity {
	machineID, fingerprint := s.MachineId, s.MachineId
	if fingerprint == "" {
		fingerprint, machineID = "fp-agent-"+agentID, ""
	} else if strings.HasPrefix(fingerprint, "fp-") {
		machineID = ""
	}
	hardware, missing := reportedHardware(s.GetHardware())
	return &storage.HostIdentity{
		ProjectID: projectID, MachineID: machineID, Fingerprint: fingerprint, Hostname: s.Hostname,
		// The runtime OS drives OS-targeted plugin matching; the
		// distribution only stands in when an older plugin omits it.
		OS:     coalesce(s.Os, s.Platform),
		SeenAt: time.Now().UTC(), AgentID: agentID, Arch: s.Arch,
		Platform: s.Platform, PlatformFamily: s.PlatformFamily, PlatformVersion: s.PlatformVersion,
		KernelVersion: s.KernelVersion, CPUModel: s.CpuModel, NumCPU: int(s.NumCpu), MemTotalBytes: int64(s.MemTotal),
		CurrentUser: s.CurrentUser, Timezone: s.Timezone, PrimaryIP: s.PrimaryIp, PrimaryMAC: s.PrimaryMac, Addresses: neighbours.OwnAddresses(s.Interfaces),
		BootTimeUnix: int64(s.BootTimeUnix), PublicIP: s.PublicIp, PublicIPv4: s.PublicIpv4, PublicIPv6: s.PublicIpv6,
		PublicAddresses: reportedAddresses(s.GetPublicAddresses()),
		BuildVersion:    s.BuildVersion, BuildCommit: s.BuildCommit, BuildDate: s.BuildDate,
		ProtocolVersion: s.ProtocolVersion, MachineType: s.MachineType, ChassisType: s.ChassisType,
		ProductVendor: s.ProductVendor, ProductName: s.ProductName, BIOSVendor: s.BiosVendor, BIOSVersion: s.BiosVersion,
		GPUSummary: summarizeGPUs(s.Gpus),
		Hardware:   hardware, HardwareMissing: missing,
	}
}

// relabelLogs refreshes the labels of the agent's open log stream from
// the host row just written: the stream can open before the refresh.
func (l *AgentLink) relabelLogs(host *storage.Host) {
	hub := l.s.agentLinks.Logs
	if hub == nil || host == nil {
		return
	}
	hub.Relabel(logingest.Labels{
		ProjectID: l.agent.ProjectID, AgentID: l.agent.AgentID,
		HostID: host.ID, Hostname: host.Hostname, AgentVersion: host.BuildVersion,
	})
}

// stripRemotePort returns the host of a "host:port" remote address; a
// bare IP stays, anything else is "".
func stripRemotePort(remote string) string {
	remote = strings.TrimSpace(remote)
	if remote == "" {
		return ""
	}
	if h, _, err := net.SplitHostPort(remote); err == nil {
		return h
	}
	if ip := net.ParseIP(remote); ip != nil {
		return remote
	}
	return ""
}

// summarizeGPUs is a short "vendor model; vendor model" blurb of the
// first few GPUs, for the hosts list.
func summarizeGPUs(gpus []*v2pb.GPUInfo) string {
	const maxEntries = 3
	parts := make([]string, 0, maxEntries)
	for _, g := range gpus {
		if g == nil {
			continue
		}
		label := strings.TrimSpace(strings.TrimSpace(g.Vendor) + " " + strings.TrimSpace(g.Model))
		if label == "" {
			continue
		}
		parts = append(parts, label)
		if len(parts) >= maxEntries {
			break
		}
	}
	return strings.Join(parts, "; ")
}
