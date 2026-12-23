// Package vpn takes the connections of this computer to some networks: a
// virtual network card and a TCP/IP stack behind it (#596). Only the CLI
// uses it. docs/design/vpn-mode.md.
package vpn

import (
	"fmt"
	"net"
	"net/netip"
	"slices"
)

// widest is the largest network that a card takes, in bits: anything larger
// is close to a default route.
const widest = 8

// ParseNetwork reads a network such as 10.0.5.0/24, or one address.
func ParseNetwork(s string) (netip.Prefix, error) {
	n, err := netip.ParsePrefix(s)
	if ip, ipErr := netip.ParseAddr(s); ipErr == nil && ip.Zone() == "" {
		n, err = netip.PrefixFrom(ip, ip.BitLen()), nil
	}
	n = n.Masked()
	switch ip := n.Addr(); {
	case err != nil:
		return n, fmt.Errorf("%q is no network; example: 10.0.5.0/24", s)
	case ip.Is4In6():
		return n, fmt.Errorf("%s: write it as an IPv4 network", s)
	case n.Bits() < widest:
		return n, fmt.Errorf("%s is too large: it would take most of this computer's connections; the largest is a /%d", s, widest)
	case !ip.IsGlobalUnicast() && !ip.IsLinkLocalUnicast():
		return n, fmt.Errorf("%s is no network of other computers", s)
	}
	return n, nil
}

// Conflict is why a network cannot be taken, now or any more.
type Conflict struct{ message string }

func (e *Conflict) Error() string { return e.message }

// netCard is a network card of this computer.
type netCard struct {
	name  string
	addrs []netip.Prefix
}

func netCards() ([]netCard, error) {
	list, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	out := make([]netCard, 0, len(list))
	for _, i := range list {
		addrs, err := i.Addrs()
		if err != nil {
			continue // it is gone
		}
		c := netCard{name: i.Name}
		for _, a := range addrs {
			if p, err := netip.ParsePrefix(a.String()); err == nil {
				c.addrs = append(c.addrs, p)
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// overlap returns a *Conflict if a card other than own is in one of the networks.
func overlap(networks []netip.Prefix, cards []netCard, own string) error {
	for _, n := range networks {
		for _, c := range cards {
			for _, a := range c.addrs {
				if c.name != own && n.Overlaps(a) {
					return &Conflict{fmt.Sprintf("%s overlaps %s, the network of this computer at %s; use -L or -D instead", n, a.Masked(), c.name)}
				}
			}
		}
	}
	return nil
}

// otherRoute returns a *Conflict if this computer reaches one of the
// networks through another card than the rest of the internet. source is
// systemSource.
func otherRoute(networks []netip.Prefix, cards []netCard, source func(netip.Addr) netip.Addr) error {
	through := func(to netip.Addr) string {
		from := source(to)
		for _, c := range cards {
			if slices.ContainsFunc(c.addrs, func(a netip.Prefix) bool { return a.Addr() == from }) {
				return c.name
			}
		}
		return ""
	}
	for _, n := range networks {
		first, internet := n.Addr(), netip.MustParseAddr("198.51.100.1")
		if !n.IsSingleIP() {
			first = first.Next()
		}
		if first.Is6() {
			internet = netip.MustParseAddr("2001:db8:ffff::1")
		}
		if c := through(first); c != "" && c != through(internet) {
			return &Conflict{fmt.Sprintf("this computer already reaches %s through %s, such as another VPN; use -L or -D instead", n, c)}
		}
	}
	return nil
}

// systemSource is the address from which this computer would connect to to,
// or none. Connecting UDP sends nothing.
func systemSource(to netip.Addr) netip.Addr {
	c, err := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(netip.AddrPortFrom(to, 9)))
	if err != nil {
		return netip.Addr{}
	}
	defer func() { _ = c.Close() }()
	return c.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap()
}

// freeAddress returns the first address after base that no card has.
func freeAddress(base netip.Addr, cards []netCard) netip.Addr {
	for {
		base = base.Next()
		if !slices.ContainsFunc(cards, func(c netCard) bool {
			return slices.ContainsFunc(c.addrs, func(a netip.Prefix) bool { return a.Addr() == base })
		}) {
			return base
		}
	}
}
