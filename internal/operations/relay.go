package operations

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	mathrand "math/rand/v2"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/enrollment"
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
	relayEnd    = 15 * time.Second // an agent goes on for 10 s, so that those behind it hear that it is off
	relayTicket = time.Hour        // the owner's rule: no new host later than that
	relayNow    = 5 * time.Minute  // seen since then, a host is there
	relayDoors  = 32               // hosts named for enrolling
)

// relayProjects keeps the last look at each project.
type relayProjects struct {
	mu sync.Mutex
	of map[string]*relayLook
	// every and fresh replace relayEvery and relayFresh, in tests.
	every, fresh time.Duration
	// end replaces relayEnd, in tests.
	end time.Duration
}

type relayLook struct {
	// turn is a lock that does not outlast the context of who waits for it.
	turn chan struct{}
	at   time.Time
	p    *storage.RelayProject // nil: off. Not changed; a new one if it differs.
	// news is of the time before the look: closed by now, the look is old.
	news <-chan struct{}
}

func (p *relayProjects) look(projectID string) *relayLook {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.of == nil {
		p.of = map[string]*relayLook{}
	}
	l := p.of[projectID]
	if l == nil {
		l = &relayLook{turn: make(chan struct{}, 1)}
		p.of[projectID] = l
	}
	return l
}

// relayProject returns what the hosts of a project are to know, nil if they
// carry nobody. An error is not an answer: nothing is to be switched off by it.
func (s *Service) relayProject(ctx context.Context, projectID string) (*storage.RelayProject, error) {
	l := s.relays.look(projectID)
	select {
	case l.turn <- struct{}{}:
		defer func() { <-l.turn }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	news := s.db.Relay().Changed()
	if time.Since(l.at) < cmp.Or(s.relays.fresh, relayFresh) && news == l.news {
		return l.p, nil
	}
	p, err := s.lookAtRelays(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(p, l.p) {
		l.p = p
	}
	l.at, l.news = time.Now(), news
	return l.p, nil
}

func (s *Service) lookAtRelays(ctx context.Context, projectID string) (*storage.RelayProject, error) {
	if s.settings == nil {
		return nil, nil
	}
	if on, err := s.settings.Relay(ctx); err != nil || !on {
		return nil, err
	}
	on, err := s.db.Relay().Enabled(ctx, projectID)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, nil // deleted: that is an answer
	}
	if err != nil || !on {
		return nil, err
	}
	now := time.Now()
	return s.db.Relay().Project(ctx, projectID, now.Add(-relaySeen), now)
}

// tellRelayHosts sends the agent the hosts that carry others until ctx, the
// link's, ends. An agent that does not take them said nothing about itself.
func (l *AgentLink) tellRelayHosts(ctx context.Context, sess *link.Session, seen string) {
	var said storage.RelayReport
	if l.relay != nil {
		said.Addrs, said.Next = l.reported(seen)
		said.Refuses = l.relay.Refuses
	}
	l.s.recording.take(ctx, func() {
		if err := l.s.db.Relay().SetReported(ctx, l.agent.AgentID, said, time.Now()); err != nil && ctx.Err() == nil {
			log.L.Warn("relay: what the agent said is not stored", "agent_id", l.agent.AgentID, "error", err.Error())
		}
	})
	if l.relay == nil {
		return
	}
	every := cmp.Or(l.s.relays.every, relayEvery)
	told := &relayTold{l: l, sess: sess, addrs: said.Addrs}
	if said.Next != "" {
		told.behind = &relayBehind{after: cmp.Or(l.s.relays.end, relayEnd), end: func() {
			log.L.Info("relay: off, so the link through another host ends", "agent_id", l.agent.AgentID, "next", said.Next)
			_ = sess.Close()
		}}
		defer told.behind.told(true)
	}
	for {
		news := l.s.db.Relay().Changed() // before the look, so that no change is missed
		if err := told.tell(ctx); err != nil && ctx.Err() == nil {
			log.L.Warn("relay: agent not told of hosts", "agent_id", l.agent.AgentID, "error", err.Error())
		}
		t := time.NewTimer(every*3/4 + mathrand.N(every/2)) //nolint:gosec // G404: only spreads the reads
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-news:
			t.Stop()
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
	// behind is set for a link that came through another host.
	behind *relayBehind
}

// relayBehind ends a link through another host some time after its agent was
// told that this is off: the host between may not do so by itself. It is a plain
// end, as an agent that is refused stops for good.
type relayBehind struct {
	after time.Duration
	end   func()
	timer *time.Timer
}

// told is called with what the agent was told, by one goroutine.
func (b *relayBehind) told(on bool) {
	switch {
	case !on && b.timer == nil:
		b.timer = time.AfterFunc(b.after, b.end)
	case on && b.timer != nil:
		b.timer.Stop()
		b.timer = nil
	}
}

// tell sends the hosts if they are others than the last ones.
func (r *relayTold) tell(ctx context.Context) error {
	p, err := r.l.s.relayProject(ctx, r.l.agent.ProjectID)
	if err != nil || r.sent != nil && p == r.of {
		return err
	}
	hosts := relayHostsFor(p, r.l.agent.AgentID, r.addrs)
	if r.sent == nil || !proto.Equal(r.sent, hosts) {
		if err := sendFrame(r.sess, v2pb.StreamType_STREAM_TYPE_RELAY_HOSTS, hosts); err != nil {
			return err
		}
	}
	if r.behind != nil {
		r.behind.told(hosts.GetOn())
	}
	r.of, r.sent = p, hosts
	return nil
}

// sendFrame opens a stream of type t, whose content is m.
func sendFrame(sess *link.Session, t v2pb.StreamType, m proto.Message) error {
	st, err := core.Streams(sess, authz.AsAgent()).OpenContext(context.Background(), t, nil, "")
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	defer time.AfterFunc(relaySendIn, func() { _ = st.Close() }).Stop()
	return link.WriteFrame(st, m)
}

// enrollThrough gives an install command a ticket for the hosts that carry
// others, nil if there are none.
func (s *Service) enrollThrough(ctx context.Context, projectID, downloadID string) (*enrollment.InstallThrough, error) {
	if p, err := s.relayProject(ctx, projectID); err != nil || p == nil {
		return nil, err
	}
	now := time.Now()
	gateways, err := s.db.Relay().Gateways(ctx, projectID, now.Add(-relayNow), relayDoors)
	if err != nil || len(gateways) == 0 {
		return nil, err
	}
	t := &enrollment.InstallThrough{Ticket: rand.Text(), ExpiresAt: now.Add(relayTicket), Gateways: gateways}
	if err := s.db.Relay().AddTicket(ctx, downloadID, storage.RelayTicket{Hash: relay.TicketHash(t.Ticket), ExpiresAt: t.ExpiresAt}, now); err != nil {
		return nil, err
	}
	return t, nil
}

// reported is relayReported of what this agent said. That it is behind itself
// counts as not said.
func (l *AgentLink) reported(seen string) (addrs []string, next string) {
	said := *l.relay
	if said.Next == l.agent.AgentID {
		said.Next = ""
	}
	return relayReported(&said, seen)
}

// relayReported returns what is to be believed of an agent's word, as others
// connect there. The address that a direct link came from is the first: only
// that one is more than its word.
func relayReported(h *link.HelloRelay, seen string) (addrs []string, next string) {
	if len(h.Next) <= 128 {
		next = h.Next
	}
	from, _ := netip.ParseAddr(seen)
	from = from.Unmap()
	for _, a := range h.Addrs[:min(len(h.Addrs), 4*relayAddrs)] {
		ap, err := netip.ParseAddrPort(a)
		if err != nil || ap.Port() != relay.Port || !relayAddress(ap.Addr().Unmap()) {
			continue
		}
		s := netip.AddrPortFrom(ap.Addr().Unmap(), relay.Port).String()
		switch {
		case slices.Contains(addrs, s):
		case next == "" && ap.Addr().Unmap() == from:
			addrs = slices.Insert(addrs, 0, s)
		default:
			addrs = append(addrs, s)
		}
	}
	return addrs[:min(len(addrs), relayAddrs)], next
}

// relayNever are addresses that are no host of anybody: "this network",
// reserved ones, and where clouds answer their own machines with secrets, as
// far as those are not link-local.
var relayNever = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("100.100.100.200/32"), // Alibaba
	netip.MustParsePrefix("168.63.129.16/32"),   // Azure
	netip.MustParsePrefix("192.0.0.0/24"),       // Oracle
	netip.MustParsePrefix("fd00:ec2::/32"),      // AWS
	netip.MustParsePrefix("fd20:ce::254/128"),   // Google
}

func relayAddress(a netip.Addr) bool {
	return a.IsGlobalUnicast() && a.Zone() == "" &&
		!slices.ContainsFunc(relayNever, func(p netip.Prefix) bool { return p.Contains(a) })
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
	if out.Carry {
		for _, t := range p.Tickets {
			if left := time.Until(t.ExpiresAt); left > 0 {
				out.Tickets = append(out.Tickets, &v2pb.RelayTicket{Hash: t.Hash, SecondsLeft: uint32(left / time.Second)}) //nolint:gosec // G115: an hour at most
			}
		}
	}
	if out.Carry {
		out.Doors = joinDoorsFor(p)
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
		if h.Next != "" {
			used[h.Next] = true
		}
	}
	var near, inUse []int // indexes, as the hosts themselves are large
	rest := make([]int, 0, len(all))
	for i := range all {
		h := &all[i]
		switch {
		case h.AgentID == agentID || h.Never || len(h.Addrs) == 0:
		case slices.ContainsFunc(h.Addrs, func(a string) bool { n, ok := relayNet(a); return ok && slices.Contains(own, n) }):
			near = append(near, i)
		case used[h.AgentID]:
			inUse = append(inUse, i)
		default:
			rest = append(rest, i)
		}
	}
	picked := first(agentID, all, near, max(relayNear, relayMost-len(inUse)-len(rest)))
	picked = append(picked, first(agentID, all, inUse, relayMost-len(picked))...)
	picked = append(picked, first(agentID, all, rest, relayMost-len(picked))...)
	slices.SortFunc(picked, func(a, b storage.RelayHost) int { return strings.Compare(a.AgentID, b.AgentID) })
	return picked
}

// first returns at most n hosts of all, of those at the indexes in, in an order
// that is always the same for one agent. Each change among N hosts asks this
// for N agents, so it sorts numbers, not hosts.
func first(agentID string, all []storage.RelayHost, in []int, n int) []storage.RelayHost {
	type place struct {
		sum uint64
		at  int
	}
	own := fnvAdd(fnvAdd(fnvStart, agentID), " ")
	places := make([]place, len(in))
	for i, at := range in {
		places[i] = place{fnvAdd(own, all[at].AgentID), at}
	}
	slices.SortFunc(places, func(a, b place) int { return cmp.Compare(a.sum, b.sum) })
	out := make([]storage.RelayHost, min(n, len(in)))
	for i := range out {
		out[i] = all[places[i].at]
	}
	return out
}

// fnvAdd is FNV-1a with 64 bits, as hash/fnv has it, without its allocations.
func fnvAdd(sum uint64, s string) uint64 {
	for i := range len(s) {
		sum = (sum ^ uint64(s[i])) * 1099511628211
	}
	return sum
}

const fnvStart uint64 = 14695981039346656037

// relayNets returns the networks of addresses, as far as one can tell.
func relayNets(addrs []string) []netip.Prefix {
	var out []netip.Prefix
	for _, a := range addrs {
		if n, ok := relayNet(a); ok {
			out = append(out, n)
		}
	}
	return out
}

func relayNet(addr string) (netip.Prefix, bool) {
	ap, err := netip.ParseAddrPort(addr)
	if err != nil {
		return netip.Prefix{}, false
	}
	bits := 64
	if ap.Addr().Is4() {
		bits = 24
	}
	n, err := ap.Addr().Prefix(bits)
	return n, err == nil
}
