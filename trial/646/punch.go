package main

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"math/big"
	mrand "math/rand/v2"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/quic-go/quic-go"
)

const (
	maxCandidates = 16  // that one side takes from the other
	manySockets   = 256 // with -many, on the side with the hard NAT
	manyEvery     = 2 * time.Millisecond
)

// arrived is a valid small packet.
type arrived struct {
	kind    byte
	sock    *net.UDPConn
	from    netip.AddrPort
	payload []byte
}

// puncher finds a path for one session.
type puncher struct {
	o       options
	side    byte // 'c' or 'h'
	id      []byte
	token   []byte
	socks   []*net.UDPConn
	in      chan arrived
	readers map[*net.UDPConn]chan struct{}
	mu      sync.Mutex
}

func newPuncher(o options, side byte, m message) (*puncher, error) {
	id, err := hex.DecodeString(m.ID)
	if err != nil || len(id) != 8 || len(m.Token) != 32 {
		return nil, errors.New("bad session")
	}
	p := &puncher{o: o, side: side, id: id, token: m.Token, in: make(chan arrived, 256), readers: map[*net.UDPConn]chan struct{}{}}
	for _, network := range []string{"udp4", "udp6"} {
		c, err := net.ListenUDP(network, &net.UDPAddr{Port: o.port})
		if err != nil {
			c, err = net.ListenUDP(network, nil) // the port of the test is taken by the session before
		}
		if err == nil {
			p.add(c)
		}
	}
	return p, nil
}

func (p *puncher) add(c *net.UDPConn) {
	done := make(chan struct{})
	p.mu.Lock()
	p.socks = append(p.socks, c)
	p.readers[c] = done
	p.mu.Unlock()
	go func() {
		defer close(done)
		b := make([]byte, 1500)
		for {
			n, from, err := c.ReadFromUDPAddrPort(b)
			if err != nil {
				if ne := net.Error(nil); errors.As(err, &ne) && ne.Timeout() || errors.Is(err, net.ErrClosed) {
					return
				}
				continue // an ICMP error of one address
			}
			if n == packetSize && valid(b[:n], p.token) && b[1] != p.side && string(b[2:10]) == string(p.id) {
				select {
				case p.in <- arrived{b[0], c, netip.AddrPortFrom(from.Addr().Unmap(), from.Port()), slices.Clone(b[10:28])}:
				default:
				}
			}
		}
	}()
}

func (p *puncher) sendTo(c *net.UDPConn, kind byte, to netip.AddrPort) {
	_, _ = c.WriteToUDPAddrPort(packet(kind, p.side, p.id, p.token, nil), to)
}

func is4(c *net.UDPConn) bool { return c.LocalAddr().(*net.UDPAddr).IP.To4() != nil }

// sendAll sends from every first socket that has the family of the address.
func (p *puncher) sendAll(kind byte, to netip.AddrPort) {
	for _, c := range p.socks[:min(2, len(p.socks))] {
		if is4(c) == to.Addr().Is4() {
			p.sendTo(c, kind, to)
		}
	}
}

// gather finds the addresses of this side: its own, and as the relay sees them.
func (p *puncher) gather() (cands []netip.AddrPort, mapping string) {
	seen := map[netip.AddrPort]netip.AddrPort{} // a port of the relay -> our address
	host, port, _ := net.SplitHostPort(p.o.addr)
	ips, _ := net.DefaultResolver.LookupNetIP(context.Background(), "ip", host)
	base, _ := net.LookupPort("tcp", port)
	var asked []netip.AddrPort
	for _, ip := range ips {
		asked = append(asked, netip.AddrPortFrom(ip.Unmap(), uint16(base)), netip.AddrPortFrom(ip.Unmap(), uint16(base+1)))
	}
	again := time.NewTicker(100 * time.Millisecond)
	defer again.Stop()
	limit := time.After(400 * time.Millisecond)
	ask := func() {
		for _, a := range asked {
			if _, ok := seen[a]; !ok {
				p.sendAll(where, a)
			}
		}
	}
	for ask(); len(seen) < len(asked); {
		select {
		case a := <-p.in:
			if a.kind == here && slices.Contains(asked, a.from) {
				seen[a.from] = addrFrom(a.payload)
			}
			continue
		case <-again.C:
			ask()
			continue
		case <-limit:
		}
		break
	}
	add := func(a netip.AddrPort) {
		if usable(a) && !slices.Contains(cands, a) && len(cands) < maxCandidates {
			cands = append(cands, a)
		}
	}
	mapping = "none"
	for i := 0; i < len(asked); i += 2 {
		a, b := seen[asked[i]], seen[asked[i+1]]
		add(a)
		add(b)
		if !a.Addr().Is4() {
			continue
		}
		mapping = "easy"
		if b.IsValid() && a != b {
			mapping = "hard"
			// Some carriers count up: the next ones are likely.
			if d := int(b.Port()) - int(a.Port()); d > 0 && d <= 4 {
				for k := 1; k <= 6; k++ {
					add(netip.AddrPortFrom(b.Addr(), b.Port()+uint16(k*d)))
				}
			}
		}
	}
	// Only the first two sockets are named: the others have ports of chance.
	addrs, _ := net.InterfaceAddrs()
	for _, c := range p.socks[:min(2, len(p.socks))] {
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok {
				ip, _ := netip.AddrFromSlice(n.IP)
				if ip = ip.Unmap(); ip.Is4() == is4(c) {
					add(netip.AddrPortFrom(ip, uint16(c.LocalAddr().(*net.UDPAddr).Port)))
				}
			}
		}
	}
	return cands, mapping
}

// usable refuses what no other machine can have.
func usable(a netip.AddrPort) bool {
	return a.IsValid() && a.Port() >= 1024 && a.Addr().IsGlobalUnicast()
}

// path is a socket and the address of the other side that answers there.
type path struct {
	sock *net.UDPConn
	to   netip.AddrPort
}

var errNoPath = errors.New("no direct path")

// punch sends to all candidates until both sides know one path.
func (p *puncher) punch(ctx context.Context, peer message, mine string) (*path, error) {
	cands := make([]netip.AddrPort, 0, maxCandidates)
	for _, a := range peer.Cands {
		if usable(a) && len(cands) < maxCandidates {
			cands = append(cands, a)
		}
	}
	var public netip.AddrPort
	for _, a := range cands {
		if a.Addr().Is4() && !a.Addr().IsPrivate() {
			public = a
			break
		}
	}
	var guess <-chan time.Time
	if p.o.many && public.IsValid() {
		switch {
		case mine == "hard" && peer.Mapping != "hard":
			for range manySockets {
				if c, err := net.ListenUDP("udp4", nil); err == nil {
					p.add(c)
					p.sendTo(c, ping, public)
				}
			}
		case peer.Mapping == "hard" && mine != "hard":
			t := time.NewTicker(manyEvery)
			defer t.Stop()
			guess = t.C
		}
	}
	all := func() {
		for _, a := range cands {
			p.sendAll(ping, a)
		}
	}
	all()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	var chosen *path
	for n := 1; ; {
		select {
		case <-ctx.Done():
			return nil, errNoPath
		case <-guess:
			p.sendTo(p.socks[0], ping, netip.AddrPortFrom(public.Addr(), uint16(1024+mrand.IntN(64512))))
		case <-tick.C:
			if chosen != nil {
				p.sendTo(chosen.sock, use, chosen.to)
			} else if n < 20 || n%8 == 0 { // fast for half a second, then five a second
				all()
			}
			n++
		case a := <-p.in:
			switch a.kind {
			case ping:
				p.sendTo(a.sock, pong, a.from)
				if !slices.Contains(cands, a.from) && len(cands) < 2*maxCandidates {
					cands = append(cands, a.from) // an address that only shows here
					p.sendTo(a.sock, ping, a.from)
				} else if p.side == 'c' && chosen == nil {
					p.sendTo(a.sock, ping, a.from) // one of many sockets was hit: it has to ask too
				}
			case pong:
				if p.side == 'c' && chosen == nil {
					chosen = &path{a.sock, a.from}
					p.sendTo(a.sock, use, a.from)
				}
			case use:
				if p.side == 'h' {
					p.sendTo(a.sock, useOK, a.from)
					return &path{a.sock, a.from}, nil
				}
			case useOK:
				if p.side == 'c' {
					return &path{a.sock, a.from}, nil
				}
			}
		}
	}
}

// keep closes all sockets but that of the path, and gives that one to QUIC.
func (p *puncher) keep(at *path) *quic.Transport {
	var t *quic.Transport
	for _, c := range p.socks {
		if at == nil || c != at.sock {
			_ = c.Close()
			continue
		}
		_ = c.SetReadDeadline(time.Now())
		<-p.readers[c]
		_ = c.SetReadDeadline(time.Time{})
		t = &quic.Transport{Conn: c}
	}
	if t == nil {
		return nil
	}
	go func() { // the answer to "use" may have been lost
		b := make([]byte, 1500)
		for {
			n, from, err := t.ReadNonQUICPacket(context.Background(), b)
			if err != nil {
				return
			}
			if p.side == 'h' && valid(b[:n], p.token) && b[0] == use {
				_, _ = t.WriteTo(packet(useOK, p.side, p.id, p.token, nil), from)
			}
		}
	}()
	return t
}

// identity is a key for one session. The private half stays here; the relay
// passes the public one on.
func identity() (ed25519.PublicKey, tls.Certificate) {
	pub, key, _ := ed25519.GenerateKey(nil)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(24 * time.Hour)}
	der, _ := x509.CreateCertificate(nil, tmpl, tmpl, pub, key)
	return pub, tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// pinned accepts one key and nothing else.
func pinned(cert tls.Certificate, peer []byte) *tls.Config {
	return &tls.Config{
		MinVersion:         tls.VersionTLS13,
		Certificates:       []tls.Certificate{cert},
		ClientAuth:         tls.RequireAnyClientCert,
		InsecureSkipVerify: true, // VerifyConnection compares the key
		ServerName:         "trial",
		NextProtos:         []string{"platypus-trial"},
		VerifyConnection: func(s tls.ConnectionState) error {
			if len(s.PeerCertificates) == 1 {
				if k, ok := s.PeerCertificates[0].PublicKey.(ed25519.PublicKey); ok && k.Equal(ed25519.PublicKey(peer)) {
					return nil
				}
			}
			return errors.New("not the key that the relay named")
		},
	}
}

func quicConfig(o options) *quic.Config {
	return &quic.Config{
		HandshakeIdleTimeout:       2 * time.Second,
		InitialPacketSize:          1200, // the least: a VPN may have a small MTU
		MaxIdleTimeout:             60 * time.Second,
		KeepAlivePeriod:            o.keepalive,
		MaxStreamReceiveWindow:     16 << 20,
		MaxConnectionReceiveWindow: 24 << 20,
	}
}
