package stun

import (
	"net/netip"
	"time"
)

const (
	perSecond    = 50
	maxAddresses = 4096
)

// limit counts the answers of a second by address. An address that nobody owns
// can be written on a packet, so it also limits what we send to a victim.
type limit struct {
	second int64
	sent   map[netip.Prefix]int
}

func (l *limit) ok(a netip.Addr, now time.Time) bool {
	if s := now.Unix(); s != l.second || l.sent == nil {
		l.second, l.sent = s, map[netip.Prefix]int{}
	}
	bits := 64 // what one customer has
	if a = a.Unmap(); a.Is4() {
		bits = 32
	}
	p, err := a.WithZone("").Prefix(bits)
	n, known := l.sent[p]
	if err != nil || n >= perSecond || !known && len(l.sent) >= maxAddresses {
		return false
	}
	l.sent[p] = n + 1
	return true
}
