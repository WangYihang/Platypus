package direct

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"net/netip"
	"slices"
	"time"
)

// The small packets: kind, side of the sender, MAC. The first two bits are 0,
// so QUIC leaves them alone. All have one size: no answer is larger than its
// question.
const (
	ping  = 1 // are you there?
	pong  = 2 // yes
	use   = 3 // the client: we take this way
	useOK = 4 // the host: I listen here

	macSize    = 16
	packetSize = 2 + macSize
)

func packet(kind byte, side Side, secret []byte) []byte {
	b := []byte{kind, byte(side)}
	h := hmac.New(sha256.New, secret)
	h.Write(b)
	return append(b, h.Sum(nil)[:macSize]...)
}

// opened is the kind of a packet that the other side sent to side, else 0.
func opened(b []byte, side Side, secret []byte) byte {
	if len(b) != packetSize || b[1] == byte(side) || !hmac.Equal(b, packet(b[0], Side(b[1]), secret)) {
		return 0
	}
	return b[0]
}

// way is a socket, and the address of the other side that answers there.
type way struct {
	sock *socket
	to   netip.AddrPort
}

// ErrNoWay is that no packet came through.
var ErrNoWay = errors.New("direct: no way between the two networks")

// maxTargets is where one side sends to at most: what the server named, and as
// many addresses that show only when a packet comes from there.
const maxTargets = 2 * (maxSeen + maxOwn)

// punch sends to all addresses until both sides know one way. The packets of
// one side open its NAT for those of the other.
func (e *End) punch(ctx context.Context, side Side, m Meeting) (*way, error) {
	to := m.Peer.all()
	send := func(kind byte, a netip.AddrPort) { e.send(packet(kind, side, m.Secret), a) }
	all := func() {
		for _, a := range to {
			send(ping, a)
		}
	}
	all()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	var chosen *way // by the client
	for n := 1; ; {
		select {
		case <-ctx.Done():
			return nil, ErrNoWay
		case <-tick.C:
			if chosen != nil {
				send(use, chosen.to)
			} else if n < 20 || n%8 == 0 { // fast for half a second, then five a second
				all()
			}
			n++
		case p := <-e.in:
			if !usable(p.from) { // as for the addresses that the server names
				continue
			}
			switch opened(p.b, side, m.Secret) {
			case ping:
				send(pong, p.from)
				if !slices.Contains(to, p.from) && len(to) < maxTargets {
					to = append(to, p.from)
					send(ping, p.from)
				}
			case pong:
				if side == Client && chosen == nil {
					chosen = &way{p.sock, p.from}
					send(use, p.from)
				}
			case use:
				if side == Host {
					send(useOK, p.from)
					return &way{p.sock, p.from}, nil
				}
			case useOK:
				if side == Client {
					return &way{p.sock, p.from}, nil
				}
			}
		}
	}
}
