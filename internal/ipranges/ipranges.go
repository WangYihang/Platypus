// Package ipranges holds what the checks of outgoing addresses share.
package ipranges

import "net/netip"

// Parse returns the prefixes of a fixed list. It panics on a wrong one.
func Parse(list ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(list))
	for i, s := range list {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}

// Contain reports whether ip is in one of the ranges.
func Contain(ranges []netip.Prefix, ip netip.Addr) bool {
	for _, p := range ranges {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// NAT64 is the well-known prefix whose addresses stand for the IPv4
// address in their last 4 bytes.
var NAT64 = netip.MustParsePrefix("64:ff9b::/96")

// Plain removes the zone and returns the IPv4 address that ip is a
// spelling of (IPv4-mapped, NAT64), or else ip.
func Plain(ip netip.Addr) netip.Addr {
	ip = ip.WithZone("").Unmap()
	if NAT64.Contains(ip) {
		b := ip.As16()
		return netip.AddrFrom4([4]byte(b[12:]))
	}
	return ip
}
