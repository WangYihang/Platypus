// Package forward is port forwarding through an agent (#491): which
// targets a project allows, the agent's connection to one, and the
// stream that carries it over the link. docs/design/port-forwarding.md.
package forward

import (
	"net/netip"

	"github.com/WangYihang/Platypus/internal/ipranges"
)

// never are addresses no list can allow: link-local with the cloud
// metadata services in it, the metadata services elsewhere (Alibaba,
// Azure, Oracle, AWS, Google), what is no single host, and spellings of
// IPv4 addresses that a check of IPv4 rules would miss (NAT64 for local
// use, Teredo, 6to4, SIIT, IPv4-compatible).
var never = ipranges.Parse(
	"0.0.0.0/8", "169.254.0.0/16", "224.0.0.0/4", "240.0.0.0/4",
	"100.100.100.200/32", "168.63.129.16/32", "192.0.0.192/32",
	"::/96", "::ffff:0:0:0/96", "64:ff9b:1::/48", "2001::/32", "2002::/16",
	"fe80::/10", "fec0::/10", "ff00::/8", "fd00:ec2::/32", "fd20:ce::254/128",
)

// isOwn reports whether ip is one of own, the addresses of the machine's
// interfaces.
func isOwn(ip netip.Addr, own []netip.Addr) bool {
	for _, o := range own {
		if ipranges.Plain(o) == ip {
			return true
		}
	}
	return false
}

// Grant is what a project allows for one target.
type Grant struct {
	// Networks are the allowed networks.
	Networks []netip.Prefix
	// Named: the name is allowed, whatever network it leads to.
	Named bool
	// ThisHost: the host itself is allowed.
	ThisHost bool
}

// allows judges an address that is about to be dialed. Spellings of an
// IPv4 address are judged as that address.
func (g Grant) allows(ip netip.Addr, own []netip.Addr) bool {
	ip = ipranges.Plain(ip)
	switch {
	case !ip.IsValid():
		return false
	case ip.IsLoopback() || ip.IsUnspecified(): // some are in never
		return g.ThisHost
	case ipranges.Contain(never, ip):
		return false
	case isOwn(ip, own):
		return g.ThisHost
	}
	return g.Named || ipranges.Contain(g.Networks, ip)
}
