// Package publicip finds the addresses of the host on the internet (#679):
// first the one its link comes from, as the server says, then by STUN, and
// from websites only if both told nothing. See docs/design/public-address.md.
package publicip

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/stun"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The sources of an address.
const (
	SourceLink    = "link"
	SourceSTUN    = "stun"
	SourceWebsite = "website"
)

const (
	fresh       = 5 * time.Minute
	freshNone   = 30 * time.Second // nothing was found
	silentFor   = time.Hour        // a STUN server without an answer is left alone
	stunWait    = 700 * time.Millisecond
	websiteWait = 1500 * time.Millisecond
)

// Finder finds the addresses and remembers them for a while.
type Finder struct {
	server func() string // host:port that the agent dials, which can change
	// direct: the link is neither through another host nor an HTTP proxy.
	direct func() bool

	// Replaced by tests.
	stun    func(ctx context.Context, network, server string) (netip.AddrPort, error)
	website func(ctx context.Context, url, network string) netip.Addr
	local   func(v6 bool) string
	now     func() time.Time

	mu    sync.Mutex
	seen  string // of this link
	key   string // what found depends on
	found []*v2pb.PublicAddress
	until time.Time
	// The two families write to silent at the same time.
	silentMu sync.Mutex
	silent   map[string]time.Time // by network and server
}

// New returns the finder of an agent that dials what server returns, host:port.
func New(server func() string, direct func() bool) *Finder {
	return &Finder{
		server: server, direct: direct, stun: stun.Ask, website: askWebsite, local: outgoing, now: time.Now,
		silent: map[string]time.Time{},
	}
}

// Find returns the addresses, the one to go by first in each family. from is
// what the server said, nil if it is an old one. It takes 2.2 s at most.
func (f *Finder) Find(ctx context.Context, from *v2pb.PublicAddressSources) []*v2pb.PublicAddress {
	f.mu.Lock()
	defer f.mu.Unlock()
	if from == nil {
		from = &v2pb.PublicAddressSources{Seen: new("")}
	}
	if from.Seen != nil {
		f.seen = ""
		if f.direct() {
			f.seen = from.GetSeen()
		}
		clear(f.silent) // a new link: perhaps the port is open now
	}
	locals := [2]string{f.local(false), f.local(true)}
	own := f.server()
	key := fmt.Sprint(own, f.seen, locals, from.Stun, from.StunPort, from.StunServers, from.NoWebsites)
	old := f.found
	if key != f.key {
		old = nil
		clear(f.silent)
	} else if f.now().Before(f.until) {
		return clone(old)
	}

	var families [2][]*v2pb.PublicAddress
	var wg sync.WaitGroup
	servers := serversToAsk(own, from)
	for i, network := range [2]string{"udp4", "udp6"} {
		if locals[i] == "" {
			continue // no way out
		}
		ask := slices.DeleteFunc(slices.Clone(servers), func(s server) bool { return f.now().Before(f.silent[network+s.addr]) })
		wg.Go(func() { families[i] = f.family(ctx, i == 1, ask, !from.NoWebsites) })
	}
	wg.Wait()
	return clone(f.remember(ctx, key, old, families))
}

// remember stores what was found, with the old address of a family that has
// none now. The caller holds the lock.
func (f *Finder) remember(ctx context.Context, key string, old []*v2pb.PublicAddress, families [2][]*v2pb.PublicAddress) []*v2pb.PublicAddress {
	none := len(families[0])+len(families[1]) == 0
	f.found = nil
	for i, found := range families {
		if len(found) == 0 {
			found = slices.DeleteFunc(slices.Clone(old), func(a *v2pb.PublicAddress) bool { return isV6(a.GetIp()) != (i == 1) })
		}
		f.found = append(f.found, found...)
	}
	f.key, f.until = key, f.now().Add(fresh)
	if none {
		f.until = f.now().Add(freshNone)
	}
	if ctx.Err() != nil {
		f.until = time.Time{} // it was cut short
	}
	return f.found
}

type server struct{ addr, by string }

// serversToAsk are that of the link, at own, and those of the settings.
func serversToAsk(own string, from *v2pb.PublicAddressSources) []server {
	var out []server
	if host, port, err := net.SplitHostPort(own); err == nil && from.GetStun() {
		if p := from.GetStunPort(); p != 0 {
			port = fmt.Sprint(p)
		}
		out = append(out, server{addr: net.JoinHostPort(host, port)})
	}
	for _, s := range from.GetStunServers() {
		out = append(out, server{addr: s, by: s})
	}
	return out
}

// family finds the addresses of one family.
func (f *Finder) family(ctx context.Context, v6 bool, servers []server, websites bool) []*v2pb.PublicAddress {
	var out []*v2pb.PublicAddress
	add := func(a netip.Addr, source, by string) {
		a = a.Unmap().WithZone("")
		known := slices.ContainsFunc(out, func(o *v2pb.PublicAddress) bool { return o.GetIp() == a.String() })
		if public(a) && a.Is6() == v6 && !known {
			out = append(out, &v2pb.PublicAddress{Ip: a.String(), Source: source, By: by})
		}
	}
	if seen, err := netip.ParseAddr(f.seen); err == nil {
		add(seen, SourceLink, "")
	}
	for i, a := range f.askSTUN(ctx, v6, servers) {
		add(a, SourceSTUN, servers[i].by)
	}
	if len(out) == 0 && websites {
		a, by := f.askWebsites(ctx, v6)
		add(a, SourceWebsite, by)
	}
	return out
}

// askSTUN asks all servers at once; the answers are in their order.
func (f *Finder) askSTUN(ctx context.Context, v6 bool, servers []server) []netip.Addr {
	short, cancel := context.WithTimeout(ctx, stunWait)
	defer cancel()
	network := "udp4"
	if v6 {
		network = "udp6"
	}
	out := make([]netip.Addr, len(servers))
	var wg sync.WaitGroup
	for i, s := range servers {
		wg.Go(func() {
			a, err := f.stun(short, network, s.addr)
			if err == nil {
				out[i] = a.Addr()
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return out // silence says nothing then
	}
	f.silentMu.Lock()
	defer f.silentMu.Unlock()
	for i, s := range servers {
		if !out[i].IsValid() {
			f.silent[network+s.addr] = f.now().Add(silentFor)
		}
	}
	return out
}

// outgoing is the address that the host uses towards the internet, "" if it
// has no way there. Nothing is sent.
func outgoing(v6 bool) string {
	network, to := "udp4", "192.0.2.1:9"
	if v6 {
		network, to = "udp6", "[2001:db8::1]:9"
	}
	conn, err := net.Dial(network, to)
	if err != nil {
		return ""
	}
	defer func() { _ = conn.Close() }()
	return conn.LocalAddr().(*net.UDPAddr).IP.String()
}

// reserved are ranges that nobody has on the internet, beside the private
// ones: this network, carrier NAT, protocols, benchmarks and the future.
var reserved = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("240.0.0.0/4"),
}

// internetV6 is all of IPv6 that is given out.
var internetV6 = netip.MustParsePrefix("2000::/3")

func public(a netip.Addr) bool {
	return a.IsGlobalUnicast() && !a.IsPrivate() && (a.Is4() || internetV6.Contains(a)) &&
		!slices.ContainsFunc(reserved, func(p netip.Prefix) bool { return p.Contains(a) })
}

func isV6(ip string) bool {
	a, err := netip.ParseAddr(ip)
	return err == nil && a.Is6()
}

func clone(l []*v2pb.PublicAddress) []*v2pb.PublicAddress {
	out := make([]*v2pb.PublicAddress, len(l))
	for i, a := range l {
		out[i] = proto.CloneOf(a)
	}
	return out
}
