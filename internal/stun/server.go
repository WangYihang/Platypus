package stun

import (
	"context"
	"net"
	"net/netip"
	"time"

	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

// Server answers what comes to its socket.
type Server struct {
	conn  *net.UDPConn
	pc4   *ipv4.PacketConn // one of the two, by the socket
	pc6   *ipv6.PacketConn
	limit limit
}

// Listen opens the socket on addr, host:port.
func Listen(ctx context.Context, addr string) (*Server, error) {
	pc, err := (&net.ListenConfig{}).ListenPacket(ctx, "udp", addr)
	if err != nil {
		return nil, err
	}
	s := &Server{conn: pc.(*net.UDPConn)}
	// The answer must leave from the address that was asked, which matters
	// where the host has several. Windows cannot tell it.
	if s.conn.LocalAddr().(*net.UDPAddr).IP.To4() != nil {
		s.pc4 = ipv4.NewPacketConn(pc)
		_ = s.pc4.SetControlMessage(ipv4.FlagDst, true)
	} else {
		s.pc6 = ipv6.NewPacketConn(pc)
		_ = s.pc6.SetControlMessage(ipv6.FlagDst, true)
	}
	return s, nil
}

// Addr is where it listens.
func (s *Server) Addr() net.Addr { return s.conn.LocalAddr() }

// Serve answers until ctx ends, and closes the socket.
func (s *Server) Serve(ctx context.Context) {
	defer context.AfterFunc(ctx, func() { _ = s.conn.Close() })()
	b := make([]byte, maxPacket)
	for ctx.Err() == nil {
		n, to, from, err := s.read(b)
		if err != nil {
			// Such as "port unreachable" for an answer: it goes on.
			select {
			case <-ctx.Done():
			case <-time.After(10 * time.Millisecond):
			}
			continue
		}
		if from.Port() == 0 {
			continue
		}
		if out := answer(b[:n], from); out != nil && s.limit.ok(from.Addr(), time.Now()) {
			s.write(out, to, from)
		}
	}
}

func (s *Server) read(b []byte) (n int, to net.IP, from netip.AddrPort, err error) {
	var src net.Addr
	if s.pc4 != nil {
		var cm *ipv4.ControlMessage
		if n, cm, src, err = s.pc4.ReadFrom(b); cm != nil {
			to = cm.Dst
		}
	} else {
		var cm *ipv6.ControlMessage
		if n, cm, src, err = s.pc6.ReadFrom(b); cm != nil {
			to = cm.Dst
		}
	}
	if a, ok := src.(*net.UDPAddr); ok {
		from = a.AddrPort()
	}
	return n, to, from, err
}

func (s *Server) write(b []byte, asked net.IP, to netip.AddrPort) {
	if s.pc4 != nil {
		_, _ = s.pc4.WriteTo(b, &ipv4.ControlMessage{Src: asked}, net.UDPAddrFromAddrPort(to))
		return
	}
	_, _ = s.pc6.WriteTo(b, &ipv6.ControlMessage{Src: asked}, net.UDPAddrFromAddrPort(to))
}
