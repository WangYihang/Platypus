package direct

import (
	"cmp"
	"fmt"
	"net"
	"net/netip"
	"slices"
)

// Addresses are where a side may be reached.
type Addresses struct {
	// Seen by STUN servers, Own of the machine itself.
	Seen, Own []netip.AddrPort
}

// ParseAddresses reads what a side said about itself. It refuses what no
// honest one says.
func ParseAddresses(seen, own []string) (a Addresses, err error) {
	if len(seen) > maxSeen || len(own) > maxOwn {
		return a, fmt.Errorf("too many addresses")
	}
	read := func(l []string) (out []netip.AddrPort) {
		for _, s := range l {
			at, perr := netip.ParseAddrPort(s)
			if perr != nil || !usable(at) {
				err = fmt.Errorf("no address to use: %.60q", s)
				return nil
			}
			out = append(out, at)
		}
		return out
	}
	a.Seen, a.Own = read(seen), read(own)
	return a, err
}

// Strings is the opposite of ParseAddresses.
func (a Addresses) Strings() (seen, own []string) {
	write := func(l []netip.AddrPort) []string {
		out := make([]string, len(l))
		for i, at := range l {
			out[i] = at.String()
		}
		return out
	}
	return write(a.Seen), write(a.Own)
}

func (a Addresses) all() []netip.AddrPort { return slices.Concat(a.Seen, a.Own) }

// usable: another machine may have it, and no service of the system is there.
func usable(a netip.AddrPort) bool {
	return a.IsValid() && !a.Addr().Is4In6() && a.Addr().Zone() == "" && a.Port() >= 1024 && a.Addr().IsGlobalUnicast()
}

var carrier = netip.MustParsePrefix("100.64.0.0/10")

// inside: an address that only means something in one network.
func inside(ip netip.Addr) bool { return ip.IsPrivate() || carrier.Contains(ip) }

// For is what the server says about a to the side b. Addresses inside a network
// stay there: b gets them only if both name one address that they are seen as.
// That spares useless tries and protects nothing, as b can name any. from is where
// the server sees a itself come from; it may be inside, as that of a server in
// the same network.
func (a Addresses) For(b Addresses, from netip.Addr) Addresses {
	together := slices.ContainsFunc(a.Seen, func(x netip.AddrPort) bool {
		return slices.ContainsFunc(b.Seen, func(y netip.AddrPort) bool { return x.Addr() == y.Addr() })
	})
	var out Addresses
	for _, x := range a.Seen {
		if !inside(x.Addr()) || x.Addr() == from.Unmap() {
			out.Seen = append(out.Seen, x)
		}
	}
	for _, x := range a.Own {
		if !inside(x.Addr()) || together {
			out.Own = append(out.Own, x)
		}
	}
	return out
}

// Servers are the STUN servers that the server names. One without a host is
// the server itself, which is dialed at server (host:port).
func Servers(named []string, server string) []string {
	host, port, err := net.SplitHostPort(server)
	var out []string
	for _, s := range named {
		h, p, serr := net.SplitHostPort(s)
		switch {
		case serr != nil:
			continue
		case h == "" && err == nil:
			s = net.JoinHostPort(host, cmp.Or(p, port))
		case h == "":
			continue
		}
		out = append(out, s)
	}
	return out
}
