package operations

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/time/rate"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/forward"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Port forwarding (#491, docs/design/port-forwarding.md). A tunnel is one
// WebSocket of the CLI; each connection in it is a stream here and one to
// the agent.

const (
	// A tunnel is checked more often than a terminal: with no longest life,
	// this is the only sure end of a busy one.
	tunnelCheckInterval = 10 * time.Second
	tunnelCheckTimeout  = 5 * time.Second
	tunnelUnknownFor    = 30 * time.Second

	// Both on this replica. A user's tunnels to one host share the first.
	maxTunnelUserConns = 128 // of one user through one host
	maxTunnelHostConns = 256 // through one host
	maxTunnelHeader    = 4 << 10
	tunnelConnsPerSec  = 50

	// The streams of one tunnel, from when they come until both ends have
	// closed them. yamux keeps up to 256 KiB of each, in a buffer of up to
	// twice that: 96 MiB for all 192. The accepted ones are the connections and some that are refused or
	// end; if the CLI leaves those open, it gets no others.
	maxTunnelStreams = maxTunnelUserConns + 32
	maxTunnelWaiting = 32 // not accepted yet
	// tunnelCloseWait is how long the CLI may take to close a stream that
	// the server has closed. Longer than any queue: yamux gives up a write
	// after 10 s.
	tunnelCloseWait = 30 * time.Second
	// maxTunnelLeftOpen is how many streams it may leave open, and
	// tunnelLeftOpenEvery how often one more.
	maxTunnelLeftOpen   = 64
	tunnelLeftOpenEvery = time.Minute

	// tunnelConnectWait is longer than an agent takes to give up, so that
	// its answer arrives.
	tunnelConnectWait = 15 * time.Second
	// tunnelHeaderWait is how long a new stream may take to name its target.
	tunnelHeaderWait = 10 * time.Second
)

// Reasons why a tunnel ended, for its user and the activity log.
const (
	TunnelClosed           = "closed" // by the CLI, or its connection broke
	TunnelAccessEnded      = "access_ended"
	TunnelEndedByUser      = "ended"
	TunnelTurnedOff        = "turned_off"
	TunnelOverLimit        = "too_many_tunnels"
	TunnelIdle             = "idle"
	TunnelTimeLimit        = "time_limit"
	TunnelLeftOpen         = "streams_left_open" // by the CLI, again and again
	TunnelLinkLost         = "link_lost"
	TunnelAgentReconnected = "agent_reconnected"
)

// tunnelEnd ends a tunnel for a reason that a check found.
type tunnelEnd struct{ reason string }

func (e *tunnelEnd) Error() string { return "the tunnel ended: " + e.reason }
func (e *tunnelEnd) Unwrap() error { return ErrAccessEnded }

// Tunnels are the open tunnels of this replica. Every Service of a server
// shares one.
type Tunnels struct {
	db       *storage.DB
	links    *core.AgentLinkService
	settings *settings.Registry
	relay    func()

	mu    sync.Mutex
	open  map[*Tunnel]struct{}
	conns map[connsOf]int
}

// connsOf names what connections are counted for: a host, or one user of
// it.
type connsOf struct{ host, user string }

// NewTunnels returns the tunnels of a server.
func NewTunnels(db *storage.DB, links *core.AgentLinkService, reg *settings.Registry) *Tunnels {
	return &Tunnels{db: db, links: links, settings: reg, open: map[*Tunnel]struct{}{}, conns: map[connsOf]int{}}
}

// OnRecheck has fn tell the other replicas of a Recheck. Call at startup.
func (ts *Tunnels) OnRecheck(fn func()) { ts.relay = fn }

// Recheck has every tunnel, on every replica, check at once whether it may
// stay open. Call it after whatever may end one: the periodic check finds
// that too, but later.
func (ts *Tunnels) Recheck() {
	if ts == nil {
		return
	}
	ts.RecheckLocal()
	if ts.relay != nil {
		ts.relay()
	}
}

// RecheckLocal is Recheck for this replica.
func (ts *Tunnels) RecheckLocal() {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	for t := range ts.open {
		t.recheck()
	}
}

func (ts *Tunnels) add(t *Tunnel) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.open[t] = struct{}{}
}

func (ts *Tunnels) remove(t *Tunnel) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	delete(ts.open, t)
}

// connect counts one more connection of a user through a host, unless there
// are too many; release takes it back.
func (ts *Tunnels) connect(hostID, userID string) error {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	all, user := connsOf{host: hostID}, connsOf{hostID, userID}
	switch {
	case ts.conns[user] >= maxTunnelUserConns:
		return &forward.Refusal{Code: forward.CodeBusy, Message: "you have 128 connections through this host, as many as a user may have"}
	case ts.conns[all] >= maxTunnelHostConns:
		return &forward.Refusal{Code: forward.CodeBusy, Message: "256 connections are forwarded through this host, as many as there may be"}
	}
	ts.conns[all]++
	ts.conns[user]++
	return nil
}

func (ts *Tunnels) release(hostID, userID string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	for _, k := range []connsOf{{host: hostID}, {hostID, userID}} {
		if ts.conns[k]--; ts.conns[k] <= 0 {
			delete(ts.conns, k)
		}
	}
}

// tunnelRules are what the server and a project say, as they are now.
type tunnelRules struct {
	settings.Tunnels
	project *storage.TunnelPolicy
}

func (ts *Tunnels) rules(ctx context.Context, projectID string) (r tunnelRules, err error) {
	if r.Tunnels, err = ts.settings.Tunnels(ctx); err != nil {
		return r, err
	}
	r.project, err = ts.db.Tunnels().Policy(ctx, projectID)
	return r, err
}

// off says who turned port forwarding off, or "".
func (r tunnelRules) off() string {
	switch {
	case !r.Enabled:
		return "port forwarding is turned off on this server: a server admin can turn it on in Settings"
	case !r.project.Enabled:
		return "port forwarding is turned off in this project: a project admin can turn it on in its settings"
	}
	return ""
}

// full names the limit that n other tunnels have reached, or is "".
func (r tunnelRules) full(n storage.TunnelCounts) string {
	reached := func(n, limit int) bool { return limit > 0 && n >= limit }
	switch {
	case reached(n.User, r.MaxPerUser):
		return "you have " + strconv.Itoa(n.User) + " open tunnels, as many as a user may have"
	case reached(n.Host, r.MaxPerHost):
		return "this host has " + strconv.Itoa(n.Host) + " open tunnels, as many as a host may have"
	case reached(n.Server, r.MaxPerServer):
		return "this server has " + strconv.Itoa(n.Server) + " open tunnels, as many as it may have"
	}
	return ""
}

// Tunnel is one open tunnel.
type Tunnel struct {
	*hostAccess
	ts     *Tunnels
	row    *storage.Tunnel
	host   *storage.Host
	caller Caller
	sess   *link.Session
	// allowed is nil while its user, as they are now, may have a tunnel
	// through its host.
	allowed   func(context.Context) error
	log       *tunnelLog
	connected time.Time
	poke      chan struct{}
	poking    atomic.Bool
	targets   atomic.Pointer[[]forward.Target]

	mu     sync.Mutex
	conns  map[*tunnelConn]struct{}
	unused time.Time // since when there is no connection
}

// newTunnel is the tunnel of row for its user, not served yet.
func (s *Service) newTunnel(row *storage.Tunnel, host *storage.Host, caller *Caller, sess *link.Session) *Tunnel {
	now := time.Now()
	t := &Tunnel{
		ts: s.tunnels, row: row, host: host, caller: *caller, sess: sess,
		connected: now, unused: now, conns: map[*tunnelConn]struct{}{}, poke: make(chan struct{}, 1),
	}
	t.allowed = func(ctx context.Context) error { return s.mayStillUse(ctx, &t.caller, authz.TunnelsOpen, host) }
	every := s.accessRecheck
	if every <= 0 {
		every = tunnelCheckInterval
	}
	t.hostAccess = &hostAccess{check: t.check, every: every, timeout: tunnelCheckTimeout, unknownFor: tunnelUnknownFor, now: t.poke}
	t.log = newTunnelLog(s.db, func() activity.Input {
		in := activity.Input{
			ProjectID: &row.ProjectID, Category: storage.CategoryTunnel, Outcome: storage.OutcomeSuccess,
			TargetType: "agent", TargetID: host.AgentID, TargetLabel: host.Hostname, SessionID: row.ID, At: time.Now().UTC(),
		}
		setActor(&in, &t.caller)
		return in
	})
	return t
}

// recheck asks for a check now; one that waits already is enough.
func (t *Tunnel) recheck() {
	select {
	case t.poke <- struct{}{}:
	default:
	}
}

// recheckSoon checks after a connection failed: if the agent's link is
// gone, that shows in a moment, and 2 s later if another replica had it.
func (t *Tunnel) recheckSoon() {
	if t.poking.CompareAndSwap(false, true) {
		time.AfterFunc(time.Second, t.recheck)
		time.AfterFunc(3*time.Second, func() {
			t.poking.Store(false)
			t.recheck()
		})
	}
}

// check asks everything again that was asked when the tunnel was opened.
func (t *Tunnel) check(ctx context.Context) error {
	_, err := t.ts.db.Tunnels().Get(ctx, t.row.ID)
	if errors.Is(err, storage.ErrNotFound) {
		return &tunnelEnd{TunnelEndedByUser}
	}
	if err != nil {
		return err
	}
	if err := t.allowed(ctx); err != nil {
		return err
	}
	rules, err := t.ts.rules(ctx, t.row.ProjectID)
	if err != nil {
		return err
	}
	before, err := t.ts.db.Tunnels().Before(ctx, t.row, time.Now())
	if err != nil {
		return err
	}
	if reason := t.over(rules, before); reason != "" {
		return &tunnelEnd{reason}
	}
	if reason := t.linkEnd(); reason != "" {
		return &tunnelEnd{reason}
	}
	t.apply(rules)
	return t.log.renew(ctx)
}

// over is why rules end the tunnel, or "".
func (t *Tunnel) over(rules tunnelRules, before storage.TunnelCounts) string {
	t.mu.Lock()
	idle := len(t.conns) == 0 && rules.Idle > 0 && time.Since(t.unused) >= rules.Idle
	t.mu.Unlock()
	switch {
	case rules.off() != "":
		return TunnelTurnedOff
	case rules.full(before) != "":
		return TunnelOverLimit
	case rules.MaxLife > 0 && time.Since(t.connected) >= rules.MaxLife:
		return TunnelTimeLimit
	case idle:
		return TunnelIdle
	}
	return ""
}

// linkEnd is why the agent's link does not serve the tunnel any more, or
// "".
func (t *Tunnel) linkEnd() string {
	_, id, ok := t.ts.links.GetWithSessionID(t.host.AgentID)
	switch {
	case !ok:
		return TunnelLinkLost
	case id != t.sess.LinkSessionID():
		return TunnelAgentReconnected
	}
	return ""
}

// apply takes over the targets and ends the connections that rules do not
// allow any more.
func (t *Tunnel) apply(rules tunnelRules) {
	targets := parseTargets(rules.project.Targets)
	t.targets.Store(&targets)
	t.mu.Lock()
	defer t.mu.Unlock()
	for c := range t.conns {
		if !c.allowedBy(targets) {
			c.cancel(errors.New("the project does not allow the target any more"))
		} else if rules.ConnectionIdle > 0 && c.idle() >= rules.ConnectionIdle {
			c.cancel(errors.New("no byte for too long"))
		}
	}
}

// parseTargets reads stored targets. One that this version cannot read
// allows nothing.
func parseTargets(list []string) []forward.Target {
	out := make([]forward.Target, 0, len(list))
	for _, s := range list {
		t, err := forward.ParseTarget(s)
		if err != nil {
			log.L.Warn("tunnel.target_not_read", "target", s, "error", err.Error())
			continue
		}
		out = append(out, t)
	}
	return out
}

// Serve runs the tunnel on conn until either ends, and returns why. If it
// was not the CLI that ended it, onEnd is called once, before that is
// known to the CLI otherwise: it closes conn with the reason.
func (t *Tunnel) Serve(ctx context.Context, conn net.Conn, onEnd func(reason string)) string {
	ctx, moved := context.WithCancelCause(ctx)
	defer moved(nil)
	go func(ctx context.Context) {
		select {
		case <-drain.FromContext(ctx).Expired():
			moved(&tunnelEnd{drain.CloseReason})
		case <-ctx.Done():
		}
	}(ctx)
	ctx, stop := t.WatchAccess(ctx)
	defer stop()
	end := sync.OnceFunc(func() { onEnd(tunnelReason(ctx)) })
	defer context.AfterFunc(ctx, func() {
		if AccessEnded(ctx) {
			end()
		}
	})()
	t.ts.add(t)
	defer t.ts.remove(t)
	t.recheck() // what changed since it was opened had nobody to tell

	t.accept(ctx, conn, moved, func() {
		if AccessEnded(ctx) {
			end()
		}
	})
	reason := TunnelClosed
	if AccessEnded(ctx) {
		reason = tunnelReason(ctx)
	}
	t.finish(ctx, reason)
	return reason
}

// accept serves the streams of conn until it ends. It calls fail to end the
// tunnel, and closing before it closes conn, which then waits for the
// streams.
func (t *Tunnel) accept(ctx context.Context, conn net.Conn, fail context.CancelCauseFunc, closing func()) {
	sess, err := link.NewLimitedServerSession(conn, maxTunnelWaiting, tunnelCloseWait)
	if err != nil {
		_ = conn.Close()
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	var streams sync.WaitGroup
	defer func() {
		closing()
		cancel()
		_ = sess.Close()
		streams.Wait()
	}()
	pace := rate.NewLimiter(tunnelConnsPerSec, tunnelConnsPerSec)
	leftOpen := rate.NewLimiter(rate.Every(tunnelLeftOpenEvery), maxTunnelLeftOpen)
	room := make(chan struct{}, maxTunnelStreams)
	for {
		select {
		case room <- struct{}{}:
		case <-ctx.Done():
			return
		}
		raw, err := sess.AcceptRaw()
		if err != nil {
			return
		}
		streams.Go(func() {
			defer func() { <-room }()
			if pace.Wait(ctx) == nil {
				t.serveStream(ctx, sess, raw)
			}
			if !closeTunnelStream(raw) && !leftOpen.Allow() {
				fail(&tunnelEnd{TunnelLeftOpen})
			}
		})
	}
}

// closeTunnelStream closes stream and waits until it is gone, with what the
// CLI still sends. It reports whether the CLI closed it too, and in time.
func closeTunnelStream(stream net.Conn) bool {
	_ = stream.Close()
	_ = stream.SetReadDeadline(time.Time{})
	start := time.Now()
	_, _ = io.Copy(io.Discard, stream)
	return time.Since(start) < tunnelCloseWait/2 // serveStream may have closed it before
}

// finish records the end of a tunnel whose streams have all ended.
func (t *Tunnel) finish(ctx context.Context, reason string) {
	ctx = context.WithoutCancel(ctx)
	func() {
		ctx, cancel := context.WithTimeout(ctx, tunnelUnknownFor) // for up to 1000 rows
		defer cancel()
		t.log.close(ctx, t.connected, reason)
	}()
	t.forget(ctx)
}

// Abandon ends a tunnel that is not served.
func (t *Tunnel) Abandon(ctx context.Context) { t.finish(ctx, TunnelClosed) }

func (t *Tunnel) forget(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, tunnelLogTimeout)
	defer cancel()
	if err := t.ts.db.Tunnels().Delete(ctx, t.row.ID); err != nil && !errors.Is(err, storage.ErrNotFound) {
		log.L.WarnContext(ctx, "tunnel.not_deleted", "error", err.Error())
	}
}

// tunnelReason is why the context of WatchAccess ended.
func tunnelReason(ctx context.Context) string {
	var end *tunnelEnd
	if errors.As(context.Cause(ctx), &end) {
		return end.reason
	}
	return TunnelAccessEnded
}

// tunnelConn is one connection in a tunnel.
type tunnelConn struct {
	host    string
	port    uint16     // 0 until the client has named the target
	literal netip.Addr // host, if it is an address and no name
	grant   forward.Grant
	to      netip.Addr // what the agent dialed; not valid while it does
	cancel  context.CancelCauseFunc
	row     atomic.Pointer[loggedTarget]
	started time.Time
	last    atomic.Int64 // the last byte, as time since started
}

func (c *tunnelConn) target() string { return net.JoinHostPort(c.host, strconv.Itoa(int(c.port))) }

// allowedBy reports whether targets allow the connection where it leads. Until
// that is known, the target counts.
func (c *tunnelConn) allowedBy(targets []forward.Target) bool {
	if c.port == 0 {
		return true
	}
	g, ok := forward.GrantFor(targets, c.host, c.port)
	return ok && (!c.to.IsValid() || g.Keeps(c.grant, c.to))
}

func (c *tunnelConn) idle() time.Duration {
	return time.Since(c.started) - time.Duration(c.last.Load())
}

// serveStream carries one connection.
func (t *Tunnel) serveStream(ctx context.Context, sess *link.Session, raw net.Conn) {
	defer func() { _ = raw.Close() }()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	c := &tunnelConn{cancel: cancel, started: time.Now()}
	if err := t.add(c); err != nil {
		_ = forward.Reject(raw, err)
		return
	}
	defer t.remove(c)
	_ = raw.SetReadDeadline(time.Now().Add(tunnelHeaderWait))
	hdr, stream, err := sess.BeginMax(raw, maxTunnelHeader)
	if err != nil {
		return
	}
	_ = raw.SetReadDeadline(time.Time{})
	if hdr.Type != v2pb.StreamType_STREAM_TYPE_TCP_CONNECT {
		_ = forward.Reject(stream, &forward.Refusal{Code: forward.CodeUnsupported, Message: "a tunnel only carries TCP connections"})
		return
	}
	host, port, err := forward.ReadTarget(hdr.Metadata)
	if err != nil {
		_ = forward.Reject(stream, err)
		return
	}
	t.mu.Lock()
	c.host, c.port = host, port
	c.literal, _ = netip.ParseAddr(host)
	t.mu.Unlock()
	if err := t.carry(ctx, c, stream); err != nil {
		_ = forward.Reject(stream, err)
	}
}

// carry connects c and copies until one side ends. An error means that
// there was no connection.
func (t *Tunnel) carry(ctx context.Context, c *tunnelConn, stream io.ReadWriteCloser) error {
	defer t.log.unuse(c)
	agent, address, err := t.connect(ctx, c)
	if err != nil {
		t.log.failed(ctx, c, err)
		return err
	}
	client, err := forward.Accept(stream, address)
	if err != nil {
		agent.Abort()
		return nil
	}
	moved := func(row func(*loggedTarget) *atomic.Int64, all *atomic.Int64) func(int) {
		return func(n int) {
			c.last.Store(int64(time.Since(c.started)))
			row(c.row.Load()).Add(int64(n))
			all.Add(int64(n))
		}
	}
	_, _, err = forward.Relay(ctx,
		forward.Metered{Conn: client, Moved: moved(func(r *loggedTarget) *atomic.Int64 { return &r.sent }, &t.log.sent)},
		forward.Metered{Conn: agent, Moved: moved(func(r *loggedTarget) *atomic.Int64 { return &r.received }, &t.log.received)})
	if err != nil {
		t.recheckSoon()
	}
	return nil
}

func (t *Tunnel) add(c *tunnelConn) error {
	if err := t.ts.connect(t.host.ID, t.row.UserID); err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.conns[c] = struct{}{}
	return nil
}

func (t *Tunnel) remove(c *tunnelConn) {
	t.ts.release(t.host.ID, t.row.UserID)
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.conns, c)
	t.unused = time.Now()
}

// connect has the agent connect to c's target if the project allows it. c
// was added before, so that a change of the targets finds it.
func (t *Tunnel) connect(ctx context.Context, c *tunnelConn) (*forward.Conn, string, error) {
	grant, ok := t.grant(c)
	if !ok {
		why := "the project does not allow " + c.target()
		t.log.refused(ctx, c.target(), why)
		return nil, "", &forward.Refusal{Code: forward.CodeNotAllowed, Message: why}
	}
	if err := t.log.use(ctx, c); errors.Is(err, errTunnelTargets) {
		return nil, "", &forward.Refusal{Code: forward.CodeBusy, Message: err.Error()}
	} else if err != nil {
		log.L.WarnContext(ctx, "tunnel.target_not_recorded", "error", err.Error())
		return nil, "", &forward.Refusal{Code: forward.CodeBusy, Message: "the connection cannot be recorded, so it is refused"}
	}
	late := time.AfterFunc(tunnelConnectWait, func() { c.cancel(context.DeadlineExceeded) })
	conn, address, err := forward.Open(ctx, t.sess, c.host, c.port, grant, "tunnel-"+t.row.ID)
	late.Stop()
	var refusal *forward.Refusal
	switch {
	case errors.As(err, &refusal):
		if refusal.Code == forward.CodeNotAllowed {
			t.log.refused(ctx, c.target(), refusal.Message)
		}
		return nil, "", err
	case errors.Is(context.Cause(ctx), context.DeadlineExceeded):
		t.recheckSoon()
		return nil, "", &forward.Refusal{Code: forward.CodeTimeout, Message: "the host did not answer in time"}
	case err != nil:
		t.recheckSoon()
		return nil, "", &forward.Refusal{Code: forward.CodeUnreachable, Message: "the host does not answer"}
	}
	to, err := t.arrived(ctx, c, address)
	if err != nil {
		conn.Abort()
		return nil, "", err
	}
	return conn, to.String(), nil
}

// grant is what the project allows for c now.
func (t *Tunnel) grant(c *tunnelConn) (g forward.Grant, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	c.grant, ok = forward.GrantFor(*t.targets.Load(), c.host, c.port)
	return c.grant, ok
}

// arrived notes where c leads. An error is a *forward.Refusal.
func (t *Tunnel) arrived(ctx context.Context, c *tunnelConn, address string) (to netip.AddrPort, err error) {
	if to, err = netip.ParseAddrPort(address); err != nil {
		return to, &forward.Refusal{Code: forward.CodeUnreachable, Message: "the agent does not say where it connected to"}
	}
	to = netip.AddrPortFrom(to.Addr().WithZone(""), to.Port())
	t.mu.Lock()
	c.to = to.Addr()
	ok := c.allowedBy(*t.targets.Load()) // they may have changed meanwhile
	t.mu.Unlock()
	if !ok {
		return to, &forward.Refusal{Code: forward.CodeNotAllowed, Message: "the project does not allow where " + c.target() + " leads"}
	}
	if t.log.connected(ctx, c, to.Addr()) != nil {
		return to, &forward.Refusal{Code: forward.CodeBusy, Message: "the connection cannot be recorded, so it is refused"}
	}
	return to, nil
}
