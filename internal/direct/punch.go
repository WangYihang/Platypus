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

// search is the state of one side while it looks for a way.
type search struct {
	*End
	side   Side
	secret []byte
	to     []netip.AddrPort
	chosen *way // by the client
}

// punch sends to all addresses until both sides know one way. The packets of
// one side open its NAT for those of the other.
func (e *End) punch(ctx context.Context, side Side, m Meeting) (*way, error) {
	s := &search{End: e, side: side, secret: m.Secret, to: m.Peer.all()}
	s.pingAll()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for n := 1; ; {
		select {
		case <-ctx.Done():
			return nil, ErrNoWay
		case <-tick.C:
			if s.chosen != nil {
				s.say(use, s.chosen.to)
			} else if n < 20 || n%8 == 0 { // fast for half a second, then five a second
				s.pingAll()
			}
			n++
		case p := <-e.in:
			if !usable(p.from) { // as for the addresses that the server names
				continue
			}
			if s.hear(opened(p.b, side, m.Secret), p.from, p.sock) {
				return &way{p.sock, p.from}, nil
			}
		}
	}
}

func (s *search) say(kind byte, to netip.AddrPort) { s.send(packet(kind, s.side, s.secret), to) }

func (s *search) pingAll() {
	for _, a := range s.to {
		s.say(ping, a)
	}
}

// hear answers a packet, and reports whether both sides know the way it came.
func (s *search) hear(kind byte, from netip.AddrPort, sock *socket) bool {
	switch {
	case kind == ping:
		s.say(pong, from)
		if !slices.Contains(s.to, from) && len(s.to) < maxTargets {
			s.to = append(s.to, from)
			s.say(ping, from)
		}
	case kind == pong && s.side == Client && s.chosen == nil:
		s.chosen = &way{sock, from}
		s.say(use, from)
	case kind == use && s.side == Host:
		s.say(useOK, from)
		return true
	case kind == useOK && s.side == Client:
		return true
	}
	return false
}
