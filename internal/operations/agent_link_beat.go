package operations

import (
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// hostHeartbeatInterval is comfortably below HostOnlineWindow, so one
// missed tick does not grey the presence dot.
const hostHeartbeatInterval = 20 * time.Second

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

// recentPings are the last round trips measured on a link, the newest
// last, at most latencyPings of them.
type recentPings []time.Duration

const latencyPings = 3

// add takes in a round trip and returns the host's latency in
// milliseconds: the median of those kept, of two the shorter. So a single slow
// one, as while a plugin is installed, does not show, and a path that got slower
// or faster shows with the second ping, after 20 to 40 s.
func (p *recentPings) add(rtt time.Duration) int64 {
	*p = append(*p, rtt)
	if len(*p) > latencyPings {
		*p = (*p)[1:]
	}
	sorted := slices.Sorted(slices.Values(*p))
	return sorted[(len(sorted)-1)/2].Round(time.Millisecond).Milliseconds()
}

// of asks sess for a round trip and returns the latency. A failed ping says
// nothing, nil: the link's keepalive ends a dead one.
func (p *recentPings) of(sess *link.Session) *int64 {
	rtt, err := sess.Ping()
	if err != nil {
		return nil
	}
	ms := p.add(rtt)
	return &ms
}

// beat stores that the host is there.
func (l *AgentLink) beat(ctx context.Context, beats *storage.Heartbeat, latency *int64) {
	err := beats.Beat(ctx, time.Now(), latency)
	// Not found: the re-check of live links ends this one.
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		log.Debug("agent link: heartbeat last_seen for %s: %v", l.agent.AgentID, err)
	}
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
		latency := pings.of(sess)
		if ctx.Err() != nil {
			return
		}
		beat := func() {
			l.tellAddresses(ctx, sess)
			l.beat(ctx, beats, latency)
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
