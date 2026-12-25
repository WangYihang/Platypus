// Package direct connects two machines behind NATs with each other, without a
// server between them (#646, docs/design/direct-connection.md). The server
// introduces them: it tells each side the addresses and the key of the other,
// and a secret. Both send small signed packets to all addresses until one way
// works, and speak QUIC there.
package direct

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/quic-go/quic-go"

	"github.com/WangYihang/Platypus/internal/stun"
)

const (
	// Patience is how long both sides try.
	Patience = 5 * time.Second

	stunWait  = 500 * time.Millisecond
	stunAgain = 150 * time.Millisecond

	maxSeen, maxOwn = 4, 12
)

// Side is who somebody is in a meeting: the client dials, the host listens.
type Side byte

// The two sides.
const (
	Client Side = 'c'
	Host   Side = 'h'
)

// Meeting is what the server tells one side about the other.
type Meeting struct {
	Secret []byte // of SecretSize, for this meeting only
	Key    []byte // of the other side
	Peer   Addresses
}

// SecretSize is the length of Meeting.Secret.
const SecretSize = 32

// End is one side: its sockets, and a key for one connection.
type End struct {
	key  ed25519.PublicKey
	cert tls.Certificate
	in   chan arrived

	mu    sync.Mutex
	socks []*socket
}

type socket struct {
	*net.UDPConn
	v4   bool
	done chan struct{} // its reader has ended
}

// arrived is a packet that is not of QUIC.
type arrived struct {
	b    []byte
	sock *socket
	from netip.AddrPort
}

// New opens the sockets.
func New() (*End, error) {
	// It would write to the terminal of whoever copies a file.
	_ = os.Setenv("QUIC_GO_DISABLE_RECEIVE_BUFFER_WARNING", "true")
	pub, cert, err := identity()
	if err != nil {
		return nil, err
	}
	e := &End{key: pub, cert: cert, in: make(chan arrived, 256)}
	var errs error
	for _, network := range []string{"udp4", "udp6"} {
		c, err := net.ListenUDP(network, nil)
		if err != nil {
			errs = errors.Join(errs, err) // a machine may have only one of them
			continue
		}
		s := &socket{UDPConn: c, v4: network == "udp4", done: make(chan struct{})}
		e.socks = append(e.socks, s)
		go e.read(s)
	}
	if len(e.socks) == 0 {
		return nil, errs
	}
	return e, nil
}

// Key is what the other side knows this one by.
func (e *End) Key() []byte { return e.key }

func (e *End) read(s *socket) {
	defer close(s.done)
	b := make([]byte, 1500)
	for {
		n, from, err := s.ReadFromUDPAddrPort(b)
		if err != nil {
			if errors.Is(err, os.ErrDeadlineExceeded) || errors.Is(err, net.ErrClosed) {
				return
			}
			continue // an ICMP error of one address
		}
		select {
		case e.in <- arrived{slices.Clone(b[:n]), s, netip.AddrPortFrom(from.Addr().Unmap(), from.Port())}:
		default:
		}
	}
}

// send sends b to an address over the socket of its family.
func (e *End) send(b []byte, to netip.AddrPort) (sent bool) {
	for _, s := range e.socks {
		if s.v4 == to.Addr().Is4() {
			_, err := s.WriteToUDPAddrPort(b, to)
			sent = sent || err == nil
		}
	}
	return sent
}

// Close ends what Dial and Accept did not take over.
func (e *End) Close() { e.leave(nil) }

// leave closes all sockets but one, whose reader ends.
func (e *End) leave(keep *socket) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, s := range e.socks {
		if s != keep {
			_ = s.Close()
			continue
		}
		_ = s.SetReadDeadline(time.Now())
		<-s.done
		_ = s.SetReadDeadline(time.Time{})
	}
	e.socks = nil
}

// Addresses asks the STUN servers (host:port) how they see this side, for half
// a second at most, and adds the addresses of the machine itself.
func (e *End) Addresses(ctx context.Context, servers []string) Addresses {
	var a Addresses
	for _, at := range e.askSTUN(ctx, servers) {
		if usable(at) && !slices.Contains(a.Seen, at) && len(a.Seen) < maxSeen {
			a.Seen = append(a.Seen, at)
		}
	}
	addrs, _ := net.InterfaceAddrs()
	for _, s := range e.socks {
		port := uint16(s.LocalAddr().(*net.UDPAddr).Port)
		for _, i := range addrs {
			n, ok := i.(*net.IPNet)
			if !ok {
				continue
			}
			ip, _ := netip.AddrFromSlice(n.IP)
			at := netip.AddrPortFrom(ip.Unmap(), port)
			if at.Addr().Is4() == s.v4 && usable(at) && !slices.Contains(a.Seen, at) && len(a.Own) < maxOwn {
				a.Own = append(a.Own, at)
			}
		}
	}
	return a
}

// askSTUN returns once each family that it can ask in has an answer.
func (e *End) askSTUN(ctx context.Context, servers []string) (seen []netip.AddrPort) {
	ctx, cancel := context.WithTimeout(ctx, stunWait)
	defer cancel()
	to := lookUp(ctx, servers)
	id, question := stun.Question()
	open := map[bool]bool{} // by family: asked, and no answer yet
	for _, a := range to {
		open[a.Addr().Is4()] = e.send(question, a) || open[a.Addr().Is4()]
	}
	again := time.NewTicker(stunAgain)
	defer again.Stop()
	for open[true] || open[false] {
		select {
		case p := <-e.in:
			if a, err := stun.Answer(p.b, id); err == nil {
				seen = append(seen, a)
				open[a.Addr().Is4()] = false
			}
		case <-again.C:
			for _, a := range slices.DeleteFunc(slices.Clone(to), func(a netip.AddrPort) bool { return !open[a.Addr().Is4()] }) {
				e.send(question, a)
			}
		case <-ctx.Done():
			return seen
		}
	}
	return seen
}

// lookUp are the addresses of servers, as far as they are known.
func lookUp(ctx context.Context, servers []string) (to []netip.AddrPort) {
	for _, s := range servers {
		host, port, err := net.SplitHostPort(s)
		if err != nil {
			continue
		}
		p, _ := net.DefaultResolver.LookupPort(ctx, "udp", port)
		ips, _ := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		for _, ip := range ips {
			to = append(to, netip.AddrPortFrom(ip.Unmap(), uint16(p)))
		}
	}
	return to
}

// Conn is a connection between the two sides.
type Conn struct {
	*quic.Conn
	transport *quic.Transport
	socket    *socket
	// To is the address of the other side.
	To netip.AddrPort
}

// Close ends the connection. done tells the other side that all went well.
func (c *Conn) Close(done bool) {
	code := codeLeft
	if done {
		code = codeDone
	}
	_ = c.CloseWithError(code, "")
	_ = c.transport.Close()
	_ = c.socket.Close()
}

const (
	codeDone quic.ApplicationErrorCode = 0
	codeLeft quic.ApplicationErrorCode = 1
)

// Done reports whether err, of a connection that has ended, is the Close(true)
// of the other side.
func Done(err error) bool {
	e, ok := errors.AsType[*quic.ApplicationError](err)
	return ok && e.Remote && e.ErrorCode == codeDone
}

// Connect finds a way to the other side and connects. ctx limits it. e is used
// up.
func (e *End) Connect(ctx context.Context, side Side, m Meeting) (*Conn, error) {
	if len(m.Secret) != SecretSize || len(m.Key) != ed25519.PublicKeySize {
		e.Close()
		return nil, errors.New("direct: an incomplete introduction")
	}
	w, err := e.punch(ctx, side, m)
	if err != nil {
		e.Close()
		return nil, err
	}
	e.leave(w.sock)
	c := &Conn{transport: &quic.Transport{Conn: w.sock.UDPConn}, socket: w.sock, To: w.to}
	go c.answerLate(side, m.Secret) //nolint:gosec // G118: for as long as the connection
	conf := pinned(e.cert, m.Key)
	if side == Client {
		c.Conn, err = c.transport.Dial(ctx, net.UDPAddrFromAddrPort(w.to), conf, quicConfig)
	} else {
		var l *quic.Listener
		if l, err = c.transport.Listen(conf, quicConfig); err == nil {
			c.Conn, err = l.Accept(ctx)
		}
	}
	if err != nil {
		_ = c.transport.Close()
		_ = w.sock.Close()
		return nil, fmt.Errorf("direct: %w", err)
	}
	return c, nil
}

// answerLate answers a client that did not get the last answer.
func (c *Conn) answerLate(side Side, secret []byte) {
	b := make([]byte, 1500)
	for {
		n, from, err := c.transport.ReadNonQUICPacket(context.Background(), b)
		if err != nil {
			return
		}
		if side == Host && opened(b[:n], side, secret) == use {
			_, _ = c.transport.WriteTo(packet(useOK, side, secret), from)
		}
	}
}
