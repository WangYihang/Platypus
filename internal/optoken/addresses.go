package optoken

import (
	"net/netip"
	"strings"
)

// ParseAddress reads where a token may be used from: an address or a range,
// such as 203.0.113.0/24. An address with a zone or an IPv4 address written
// as IPv6 is none, as no client is seen with one.
func ParseAddress(s string) (netip.Prefix, bool) {
	var p netip.Prefix
	var err error
	if strings.Contains(s, "/") {
		p, err = netip.ParsePrefix(s)
	} else {
		var a netip.Addr
		if a, err = netip.ParseAddr(s); err == nil && a.Zone() == "" {
			p = netip.PrefixFrom(a, a.BitLen())
		}
	}
	if err != nil || !p.IsValid() || p.Addr().Is4In6() {
		return netip.Prefix{}, false
	}
	return p, true
}

// AllowsFrom says whether a token with these addresses may be used from
// client: without any from anywhere, otherwise only from one of them, so not
// from a client whose address is not known.
func AllowsFrom(addresses []string, client string) bool {
	if len(addresses) == 0 {
		return true
	}
	from, err := netip.ParseAddr(client)
	if err != nil {
		return false
	}
	from = from.Unmap().WithZone("")
	for _, a := range addresses {
		if p, ok := ParseAddress(a); ok && p.Contains(from) {
			return true
		}
	}
	return false
}
