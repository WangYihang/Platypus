package vpn

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"runtime"
	"slices"
	"sync"
	"syscall"
	"time"

	"golang.zx2c4.com/wireguard/tun"
	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv6"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
	"gvisor.dev/gvisor/pkg/waiter"
)

const (
	mtu = 1500
	nic = 1
	// headroom is what the cards of all systems need before a packet.
	headroom = 16
	// maxPending is how many connections wait for an answer of the host;
	// the system asks again for the others. As many as a user may have.
	maxPending = 128
)

// ownV4 and ownV6 are networks for documentation, which nobody uses. A card
// has an address of them.
var (
	ownV4 = netip.MustParseAddr("192.0.2.0")
	ownV6 = netip.MustParseAddr("2001:db8::")
)

// Card is a virtual network card and the stack that answers at it.
type Card struct {
	name     string
	networks []netip.Prefix
	own      []netip.Prefix
	dev      tun.Device
	stack    *stack.Stack
	requests chan *Request
	done     chan struct{} // closed when nothing more is read
	err      error         // why, set before
}

// Open makes a card that takes the networks. It needs root, or administrator
// rights.
func Open(networks []netip.Prefix) (*Card, error) {
	if err := checkRights(); err != nil {
		return nil, err
	}
	cards, err := netCards()
	if err != nil {
		return nil, err
	}
	if err := overlap(networks, cards, ""); err != nil {
		return nil, err
	}
	if err := otherRoute(networks, cards, systemSource); err != nil {
		return nil, err
	}
	dev, err := tun.CreateTUN(cardName(runtime.GOOS), mtu)
	if err != nil {
		return nil, fmt.Errorf("the network card cannot be made: %w", err)
	}
	c, err := newCard(dev, networks, cards)
	if err != nil {
		_ = dev.Close()
		return nil, err
	}
	commands, err := setup(runtime.GOOS, c.name, c.own, networks)
	if err == nil {
		err = run(commands)
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// newCard starts the stack behind dev. cards are the others of the computer.
func newCard(dev tun.Device, networks []netip.Prefix, cards []netCard) (*Card, error) {
	name, err := dev.Name()
	if err != nil {
		return nil, err
	}
	c := &Card{
		name: name, networks: networks, dev: dev,
		requests: make(chan *Request), done: make(chan struct{}),
	}
	for _, base := range []netip.Addr{ownV4, ownV6} {
		if slices.ContainsFunc(networks, func(n netip.Prefix) bool { return n.Addr().Is4() == base.Is4() }) {
			c.own = append(c.own, netip.PrefixFrom(freeAddress(base, cards), base.BitLen()))
		}
	}
	l := &link{Endpoint: channel.New(0, mtu, ""), dev: dev}
	if c.stack, err = newStack(l); err != nil {
		return nil, err
	}
	f := tcp.NewForwarder(c.stack, 0, maxPending, func(r *tcp.ForwarderRequest) {
		select {
		case c.requests <- &Request{r}:
		case <-c.done:
			r.Complete(true)
		}
	})
	c.stack.SetTransportProtocolHandler(tcp.ProtocolNumber, f.HandlePacket)
	go func() {
		for range dev.Events() { // nobody else reads them, and dev would wait
		}
	}()
	go c.read(l)
	return c, nil
}

// newStack returns a stack that answers behind l for every address: the
// routes say which ones come there.
func newStack(l stack.LinkEndpoint) (*stack.Stack, error) {
	s := stack.New(stack.Options{
		NetworkProtocols: []stack.NetworkProtocolFactory{ipv4.NewProtocol, ipv6.NewProtocol},
		// UDP only so that it is refused at once.
		TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol},
	})
	sack := tcpip.TCPSACKEnabled(true)
	for _, err := range []tcpip.Error{
		s.CreateNIC(nic, l),
		s.SetPromiscuousMode(nic, true),
		s.SetSpoofing(nic, true),
		s.SetTransportProtocolOption(tcp.ProtocolNumber, &sack),
	} {
		if err != nil {
			s.Close()
			return nil, errors.New(err.String())
		}
	}
	s.SetRouteTable([]tcpip.Route{{Destination: header.IPv4EmptySubnet, NIC: nic}, {Destination: header.IPv6EmptySubnet, NIC: nic}})
	return s, nil
}

// Name is what the system calls the card.
func (c *Card) Name() string { return c.name }

// Networks are those that the card takes.
func (c *Card) Networks() []netip.Prefix { return c.networks }

// read gives the packets of the computer to the stack.
func (c *Card) read(l *link) {
	bufs, sizes := make([][]byte, c.dev.BatchSize()), make([]int, c.dev.BatchSize())
	for i := range bufs {
		bufs[i] = make([]byte, 1<<16)
	}
	for {
		n, err := c.dev.Read(bufs, sizes, headroom)
		for i := range n {
			if p := bufs[i][headroom : headroom+sizes[i]]; c.takes(p) {
				pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(p)})
				l.InjectInbound(protocol(p), pkt)
				pkt.DecRef()
			}
		}
		if err != nil && !errors.Is(err, tun.ErrTooManySegments) {
			c.err = fmt.Errorf("the network card %s is gone: %w", c.name, err)
			close(c.done)
			return
		}
	}
}

// protocol is the version of IP of a packet that is not empty.
func protocol(p []byte) tcpip.NetworkProtocolNumber {
	if p[0]>>4 == 6 {
		return header.IPv6ProtocolNumber
	}
	return header.IPv4ProtocolNumber
}

// takes reports whether the stack gets the packet: only from this computer
// itself, not from others it passes packets on for, and no ping, which the
// stack would answer for everyone.
func (c *Card) takes(p []byte) bool {
	var from, to netip.Addr
	var proto byte
	switch {
	case len(p) >= header.IPv4MinimumSize && p[0]>>4 == 4:
		from, to, proto = netip.AddrFrom4([4]byte(p[12:])), netip.AddrFrom4([4]byte(p[16:])), p[9]
	case len(p) >= header.IPv6MinimumSize && p[0]>>4 == 6:
		from, to, proto = netip.AddrFrom16([16]byte(p[8:])), netip.AddrFrom16([16]byte(p[24:])), p[6]
	default:
		return false
	}
	return proto != byte(header.ICMPv4ProtocolNumber) && proto != byte(header.ICMPv6ProtocolNumber) &&
		slices.ContainsFunc(c.own, func(o netip.Prefix) bool { return o.Addr() == from }) &&
		slices.ContainsFunc(c.networks, func(n netip.Prefix) bool { return n.Contains(to) })
}

// link gives the packets of the stack to the computer at once, not to the
// queue of the Endpoint, whose end would lose the last resets.
type link struct {
	*channel.Endpoint
	dev tun.Device

	mu  sync.Mutex
	buf []byte
}

// WritePackets implements stack.LinkEndpoint.
func (l *link) WritePackets(pkts stack.PacketBufferList) (int, tcpip.Error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, pkt := range pkts.AsSlice() {
		l.buf = append(l.buf[:0], make([]byte, headroom)...)
		for _, s := range pkt.AsSlices() {
			l.buf = append(l.buf, s...)
		}
		_, _ = l.dev.Write([][]byte{l.buf}, headroom) // TCP sends again what is lost
	}
	return pkts.Len(), nil
}

// Close resets what is still connected and removes the card.
func (c *Card) Close() {
	c.stack.Destroy()
	_ = c.dev.Close()
	<-c.done
}

// Request is a program of this computer that wants to connect. It waits until
// Accept or Refuse.
type Request struct{ r *tcp.ForwarderRequest }

// Accept waits for the next request until ctx ends or the card is gone.
func (c *Card) Accept(ctx context.Context) (*Request, error) {
	select {
	case r := <-c.requests:
		return r, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.done:
		return nil, c.err
	}
}

// Target is where the program connects to.
func (r *Request) Target() netip.AddrPort {
	to := r.r.ID().Local
	return netip.AddrPortFrom(to.Addr().Unmap(), to.Port())
}

// Refuse answers as if nobody listened there.
func (r *Request) Refuse() { r.r.Complete(true) }

// Accept connects the program.
func (r *Request) Accept() (*Conn, error) {
	var wq waiter.Queue
	ep, err := r.r.CreateEndpoint(&wq)
	r.r.Complete(err != nil)
	if err != nil {
		return nil, errors.New(err.String())
	}
	return &Conn{gonet.NewTCPConn(&wq, ep), ep}, nil
}

// Conn is a connection of a program, a forward.End.
type Conn struct {
	*gonet.TCPConn
	ep tcpip.Endpoint
}

// Abort resets the connection.
func (c *Conn) Abort() { c.ep.Abort() }

// DialContext connects to the server, never through the card: an address in
// its networks is a *Conflict. So is a network that this computer has joined
// since Open.
func (c *Card) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	cards, err := netCards()
	if err != nil {
		return nil, err
	}
	if err := overlap(c.networks, cards, c.name); err != nil {
		return nil, err
	}
	d := net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		return outside(c.networks, address)
	}}
	return d.DialContext(ctx, network, address)
}

// outside returns a *Conflict if address, an IP address with a port, is in
// one of the networks.
func outside(networks []netip.Prefix, address string) error {
	to, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	for _, n := range networks {
		if n.Contains(to.Addr().Unmap().WithZone("")) {
			return &Conflict{fmt.Sprintf("the server's address %s is in %s, so that network cannot go through it", to.Addr(), n)}
		}
	}
	return nil
}
