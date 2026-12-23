package operations

import (
	"cmp"
	"context"
	"hash/fnv"
	"math/rand/v2"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/relay"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Hosts carry the connections of others to the server (docs/design/mesh.md).
// Each link sends its agent the hosts that do, and again when they change.
const (
	relayEvery  = 10 * time.Second // looks for changes
	relayFresh  = 5 * time.Second  // all links of a project share a look
	relaySeen   = 7 * 24 * time.Hour
	relayMost   = 256 // hosts an agent is told of
	relayNear   = relayMost * 3 / 4
	relayAddrs  = 8 // of one host
	relaySendIn = 10 * time.Second
)

// relayProjects keeps the last look at each project.
type relayProjects struct {
	mu sync.Mutex
	of map[string]*relayLook
	// every and fresh replace relayEvery and relayFresh, in tests.
	every, fresh time.Duration
}

type relayLook struct {
	mu sync.Mutex
	at time.Time
	p  *storage.RelayProject // nil: off. Not changed; a new one if it differs.
}

// relayProject returns what the hosts of a project are to know, nil if they
// carry nobody. An error is not an answer: nothing is to be switched off by it.
func (s *Service) relayProject(ctx context.Context, projectID string) (*storage.RelayProject, error) {
	s.relays.mu.Lock()
	if s.relays.of == nil {
		s.relays.of = map[string]*relayLook{}
	}
	l := s.relays.of[projectID]
	if l == nil {
		l = &relayLook{}
		s.relays.of[projectID] = l
	}
	s.relays.mu.Unlock()

	l.mu.Lock()
	defer l.mu.Unlock()
	if time.Since(l.at) < cmp.Or(s.relays.fresh, relayFresh) {
		return l.p, nil
	}
	p, err := s.lookAtRelays(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(p, l.p) {
		l.p = p
	}
	l.at = time.Now()
	return l.p, nil
}

func (s *Service) lookAtRelays(ctx context.Context, projectID string) (*storage.RelayProject, error) {
	if s.settings == nil {
		return nil, nil
	}
	if on, err := s.settings.Relay(ctx); err != nil || !on {
		return nil, err
	}
	if on, err := s.db.Relay().Enabled(ctx, projectID); err != nil || !on {
		return nil, err
	}
	now := time.Now()
	return s.db.Relay().Project(ctx, projectID, now.Add(-relaySeen), now)
}

// tellRelayHosts sends the agent the hosts that carry others until ctx, the
// link's, ends. An agent that does not take them said nothing about itself.
func (l *AgentLink) tellRelayHosts(ctx context.Context, sess *link.Session) {
	var addrs []string
	var next string
	if l.relay != nil {
		addrs, next = relayReported(l.relay)
	}
	if err := l.s.db.Relay().SetReported(ctx, l.agent.AgentID, addrs, next); err != nil && ctx.Err() == nil {
		log.L.Warn("relay: what the agent said is not stored", "agent_id", l.agent.AgentID, "error", err.Error())
	}
	if l.relay == nil {
		return
	}
	every := cmp.Or(l.s.relays.every, relayEvery)
	told := &relayTold{l: l, sess: sess, addrs: addrs}
	for {
		if err := told.tell(ctx); err != nil && ctx.Err() == nil {
			log.L.Warn("relay: agent not told of hosts", "agent_id", l.agent.AgentID, "error", err.Error())
		}
		t := time.NewTimer(every*3/4 + rand.N(every/2)) //nolint:gosec // G404: only spreads the reads
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// relayTold is what an agent was told on its link.
type relayTold struct {
	l     *AgentLink
	sess  *link.Session
	addrs []string // its own
	of    *storage.RelayProject
	sent  *v2pb.RelayHosts // nil: nothing yet
}

// tell sends the hosts if they are others than the last ones.
func (r *relayTold) tell(ctx context.Context) error {
	p, err := r.l.s.relayProject(ctx, r.l.agent.ProjectID)
	if err != nil || r.sent != nil && p == r.of {
		return err
	}
	hosts := relayHostsFor(p, r.l.agent.AgentID, r.addrs)
	if r.sent == nil || !proto.Equal(r.sent, hosts) {
		if err := sendRelayHosts(r.sess, hosts); err != nil {
			return err
		}
	}
	r.of, r.sent = p, hosts
	return nil
}

func sendRelayHosts(sess *link.Session, hosts *v2pb.RelayHosts) error {
	st, err := sess.Open(v2pb.StreamType_STREAM_TYPE_RELAY_HOSTS, nil, "")
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	defer time.AfterFunc(relaySendIn, func() { _ = st.Close() }).Stop()
	return link.WriteFrame(st, hosts)
}

// relayReported returns what is to be believed of an agent's word. Others
// connect to the addresses, so that only the relay's own port is taken.
func relayReported(h *link.HelloRelay) (addrs []string, next string) {
	for _, a := range h.Addrs {
		ap, err := netip.ParseAddrPort(a)
		if err != nil || ap.Port() != relay.Port || !ap.Addr().IsGlobalUnicast() || ap.Addr().Zone() != "" {
			continue
		}
		if s := netip.AddrPortFrom(ap.Addr().Unmap(), relay.Port).String(); !slices.Contains(addrs, s) && len(addrs) < relayAddrs {
			addrs = append(addrs, s)
		}
	}
	if len(h.Next) <= 128 {
		next = h.Next
	}
	return addrs, next
}

// relayHostsFor returns what one agent is told.
func relayHostsFor(p *storage.RelayProject, agentID string, addrs []string) *v2pb.RelayHosts {
	if p == nil {
		return &v2pb.RelayHosts{}
	}
	out := &v2pb.RelayHosts{On: true, Carry: true, Revoked: p.Barred, RevokedCerts: p.RevokedCerts}
	if i := slices.IndexFunc(p.Hosts, func(h storage.RelayHost) bool { return h.AgentID == agentID }); i >= 0 {
		out.Carry = !p.Hosts[i].Never
	}
	for _, h := range pickRelayHosts(p.Hosts, agentID, relayNets(addrs)) {
		out.Hosts = append(out.Hosts, &v2pb.RelayHost{AgentId: h.AgentID, Addrs: h.Addrs})
	}
	return out
}

// pickRelayHosts picks the hosts one agent is told of. In a large project
// these are hosts of its own networks, then those that others go through,
// then any, which are others for each agent but do not change by themselves.
func pickRelayHosts(all []storage.RelayHost, agentID string, own []netip.Prefix) []storage.RelayHost {
	used := map[string]bool{}
	for _, h := range all {
		used[h.Next] = true
	}
	var near, inUse, rest []storage.RelayHost
	for _, h := range all {
		switch {
		case h.AgentID == agentID || h.Never || len(h.Addrs) == 0:
		case slices.ContainsFunc(relayNets(h.Addrs), func(n netip.Prefix) bool { return slices.Contains(own, n) }):
			near = append(near, h)
		case used[h.AgentID]:
			inUse = append(inUse, h)
		default:
			rest = append(rest, h)
		}
	}
	for _, l := range [][]storage.RelayHost{near, inUse, rest} {
		shuffleFor(agentID, l)
	}
	rest = append(inUse, rest...)
	picked := slices.Clone(near[:min(len(near), max(relayNear, relayMost-len(rest)))])
	picked = append(picked, rest[:min(len(rest), relayMost-len(picked))]...)
	slices.SortFunc(picked, func(a, b storage.RelayHost) int { return strings.Compare(a.AgentID, b.AgentID) })
	return picked
}

// shuffleFor puts l in an order that is always the same for one agent.
func shuffleFor(agentID string, l []storage.RelayHost) {
	sums := make(map[string]uint64, len(l))
	for _, h := range l {
		f := fnv.New64a()
		_, _ = f.Write([]byte(agentID + " " + h.AgentID))
		sums[h.AgentID] = f.Sum64()
	}
	slices.SortFunc(l, func(a, b storage.RelayHost) int { return cmp.Compare(sums[a.AgentID], sums[b.AgentID]) })
}

// relayNets returns the networks of addresses, as far as one can tell.
func relayNets(addrs []string) []netip.Prefix {
	var out []netip.Prefix
	for _, a := range addrs {
		ap, err := netip.ParseAddrPort(a)
		if err != nil {
			continue
		}
		bits := 64
		if ap.Addr().Is4() {
			bits = 24
		}
		if n, err := ap.Addr().Prefix(bits); err == nil {
			out = append(out, n)
		}
	}
	return out
}
