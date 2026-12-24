package vpn

import (
	"context"
	"errors"
	"io"
	"net/netip"
	"os"
	"testing"
	"time"

	"golang.zx2c4.com/wireguard/tun"
	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv6"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

// computer is the system's side of a card: a stack whose programs connect
// from one address.
type computer struct {
	link  *channel.Endpoint
	stack *stack.Stack
	ctx   context.Context
	close context.CancelFunc
}

func (c *computer) Read(bufs [][]byte, sizes []int, offset int) (int, error) {
	pkt := c.link.ReadContext(c.ctx)
	if pkt == nil {
		return 0, os.ErrClosed
	}
	defer pkt.DecRef()
	v := pkt.ToView()
	defer v.Release()
	sizes[0] = copy(bufs[0][offset:], v.AsSlice())
	return 1, nil
}

func (c *computer) Write(bufs [][]byte, offset int) (int, error) {
	for _, b := range bufs {
		pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(b[offset:])})
		c.link.InjectInbound(protocol(b[offset:]), pkt)
		pkt.DecRef()
	}
	return len(bufs), nil
}

func (c *computer) Close() error             { c.close(); return nil }
func (c *computer) File() *os.File           { return nil }
func (c *computer) MTU() (int, error)        { return mtu, nil }
func (c *computer) Name() (string, error)    { return "test", nil }
func (c *computer) Events() <-chan tun.Event { return nil }
func (c *computer) BatchSize() int           { return 1 }

func (c *computer) dial(to netip.AddrPort) (*gonet.TCPConn, error) {
	proto := ipv4.ProtocolNumber
	if to.Addr().Is6() {
		proto = ipv6.ProtocolNumber
	}
	ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	defer cancel()
	return gonet.DialContextTCP(ctx, c.stack, tcpip.FullAddress{NIC: nic, Addr: to.Addr(), Port: to.Port()}, proto)
}

func newComputer(t *testing.T, from string) (*Card, *computer) {
	c := &computer{link: channel.New(1024, mtu, "")}
	c.ctx, c.close = context.WithCancel(context.Background())
	card, err := newCard(c, prefixes("10.0.5.0/24", "fd00:5::/64"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(card.Close)
	if c.stack, err = newStack(c.link); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.stack.Destroy)
	proto, address := ipv4.ProtocolNumber, netip.MustParseAddr(from)
	if address.Is6() {
		proto = ipv6.ProtocolNumber
	}
	if err := c.stack.AddProtocolAddress(nic, tcpip.ProtocolAddress{Protocol: proto, AddressWithPrefix: netip.PrefixFrom(address, address.BitLen())}, stack.AddressProperties{}); err != nil {
		t.Fatal(err)
	}
	return card, c
}

func TestCard(t *testing.T) {
	for from, to := range map[string]string{"192.0.2.1": "10.0.5.20:80", "2001:db8::1": "[fd00:5::20]:80"} {
		c, programs := newComputer(t, from)
		target := netip.MustParseAddrPort(to)
		served := make(chan error, 1)
		go func() {
			r, err := c.Accept(t.Context())
			if err != nil || r.Target() != target {
				served <- errors.Join(err, errors.New("the wrong target"))
				return
			}
			conn, err := r.Accept()
			if err == nil {
				if _, err = io.Copy(conn, conn); err == nil {
					err = conn.CloseWrite()
				}
			}
			served <- err
			r, _ = c.Accept(t.Context())
			r.Refuse()
			if r, err = c.Accept(t.Context()); err == nil {
				conn, err = r.Accept()
			}
			if err == nil {
				_, _ = conn.Read(make([]byte, 1)) // else dial may already fail
				conn.Abort()
			}
		}()

		// The end of one direction leaves the other open.
		conn, err := programs.dial(target)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = conn.Write([]byte("hello"))
		_ = conn.CloseWrite()
		if got, err := io.ReadAll(conn); string(got) != "hello" || err != nil {
			t.Errorf("%s: read %q, %v", to, got, err)
		}
		if err := <-served; err != nil {
			t.Fatal(err)
		}
		if _, err := programs.dial(target); err == nil {
			t.Errorf("%s: connected although it was refused", to)
		}
		if conn, err = programs.dial(target); err != nil {
			t.Fatal(err)
		}
		_, _ = conn.Write([]byte{1})
		if _, err := conn.Read(make([]byte, 1)); err == nil || errors.Is(err, io.EOF) {
			t.Errorf("%s: a cut connection ended with %v", to, err)
		}
	}
}

func TestCard_Takes(t *testing.T) {
	c := &Card{own: prefixes("192.0.2.1/32", "2001:db8::1/128"), networks: prefixes("10.0.5.0/24", "fd00:5::/64")}
	packet := func(from, to string, proto byte) []byte {
		src, dst := netip.MustParseAddr(from).AsSlice(), netip.MustParseAddr(to).AsSlice()
		if len(src) == 4 {
			return append(append([]byte{9: proto, 0: 4 << 4, 11: 0}, src...), dst...)
		}
		return append(append([]byte{6: proto, 0: 6 << 4, 7: 0}, src...), dst...)
	}
	for name, test := range map[string]struct {
		packet []byte
		want   bool
	}{
		"TCP":              {packet("192.0.2.1", "10.0.5.7", 6), true},
		"TCP, IPv6":        {packet("2001:db8::1", "fd00:5::7", 6), true},
		"UDP":              {packet("192.0.2.1", "10.0.5.7", 17), true},
		"ping":             {packet("192.0.2.1", "10.0.5.7", 1), false},
		"ping, IPv6":       {packet("2001:db8::1", "fd00:5::7", 58), false},
		"another computer": {packet("192.168.1.9", "10.0.5.7", 6), false},
		"another network":  {packet("192.0.2.1", "224.0.0.251", 17), false},
		"cut short":        {packet("192.0.2.1", "10.0.5.7", 6)[:19], false},
		"empty":            {nil, false},
	} {
		if got := c.takes(test.packet); got != test.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// Whoever removes the card ends the command, which would wait for ever.
func TestCard_Gone(t *testing.T) {
	c, _ := newComputer(t, "192.0.2.1")
	_ = c.dev.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if _, err := c.Accept(ctx); err == nil || ctx.Err() != nil {
		t.Errorf("it said %v", err)
	}
}
