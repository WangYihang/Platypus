package forward

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// newLink connects a server session to an agent that serves c over a real
// TCP connection.
func newLink(t *testing.T, c *Connector) (server *link.Session, wait func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	a, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	b, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	agent, err := link.NewClientSession(a)
	if err != nil {
		t.Fatal(err)
	}
	server, err = link.NewServerSession(b)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	open := make(chan struct{}, 100)
	served := make(chan struct{}, 100)
	go func() {
		defer close(done)
		for {
			hdr, stream, err := agent.Accept()
			if err != nil {
				return
			}
			open <- struct{}{}
			go func() {
				_ = c.Serve(t.Context(), stream, hdr.GetMetadata())
				served <- struct{}{}
			}()
		}
	}()
	wait = func() {
		t.Helper()
		for len(open) > 0 {
			<-open
			select {
			case <-served:
			case <-time.After(5 * time.Second):
				t.Fatal("the agent still holds a connection")
			}
		}
	}
	t.Cleanup(func() {
		_ = agent.Close()
		_ = server.Close()
		<-done
		wait()
	})
	return server, wait
}

// target listens on loopback and gives each connection to serve.
func target(t *testing.T, serve func(*net.TCPConn)) uint16 {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go serve(c.(*net.TCPConn))
		}
	}()
	return uint16(ln.Addr().(*net.TCPAddr).Port)
}

var hostGrant = Grant{ThisHost: true}

func refusalCode(err error) string {
	if r, ok := errors.AsType[*Refusal](err); ok {
		return r.Code
	}
	return ""
}

// The target answers only after it has read everything: the end of one
// direction must arrive while the other goes on.
func TestForward_HalfClose(t *testing.T) {
	port := target(t, func(c *net.TCPConn) {
		all, _ := io.ReadAll(c)
		_, _ = c.Write(all)
		_ = c.Close()
	})
	server, wait := newLink(t, NewConnector())
	conn, addr, err := Open(t.Context(), server, "127.0.0.1", port, hostGrant, "")
	if err != nil {
		t.Fatal(err)
	}
	if want := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), port).String(); addr != want {
		t.Errorf("address %s, want %s", addr, want)
	}
	data := make([]byte, 3<<20)
	_, _ = rand.Read(data)
	if _, err := conn.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := conn.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(conn)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("%d bytes back, %v", len(got), err)
	}
	wait()
	_ = conn.Close()
}

// The end of the context is how access is taken away: both sides end at
// once and the target sees a reset, not the end of the data.
func TestForward_ContextEnds(t *testing.T) {
	seen := make(chan error, 1)
	port := target(t, func(c *net.TCPConn) {
		_, _ = c.Write([]byte("hi"))
		_, err := io.Copy(io.Discard, c)
		seen <- err
	})
	server, wait := newLink(t, NewConnector())
	ctx, cancel := context.WithCancel(t.Context())
	conn, _, err := Open(ctx, server, "127.0.0.1", port, hostGrant, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(conn, make([]byte, 2)); err != nil {
		t.Fatal(err)
	}
	cancel()
	if _, err := conn.Read(make([]byte, 1)); err == nil || errors.Is(err, io.EOF) {
		t.Errorf("read after the end: %v", err)
	}
	select {
	case err := <-seen:
		if err == nil {
			t.Error("the target saw a normal end")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the target is still connected")
	}
	wait()
}

// A target that resets is not the end of a file for the reader.
func TestForward_TargetResets(t *testing.T) {
	port := target(t, func(c *net.TCPConn) {
		_, _ = c.Read(make([]byte, 1)) // a reset during the connect is a refusal
		TCP{c}.Abort()
	})
	server, wait := newLink(t, NewConnector())
	conn, _, err := Open(t.Context(), server, "127.0.0.1", port, hostGrant, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadAll(conn); !errors.Is(err, errCut) {
		t.Errorf("got %v, want a cut", err)
	}
	wait()
	_ = conn.Close()
}

// A user who leaves after sending everything must not leave the
// connection to a silent target open.
func TestForward_PeerLeavesAfterItsEnd(t *testing.T) {
	gone := make(chan struct{})
	port := target(t, func(c *net.TCPConn) {
		_, _ = io.Copy(io.Discard, c)
		for {
			if _, err := c.Write([]byte("x")); err != nil {
				close(gone)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	})
	server, wait := newLink(t, NewConnector())
	conn, _, err := Open(t.Context(), server, "127.0.0.1", port, hostGrant, "")
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.CloseWrite()
	_ = conn.Close()
	select {
	case <-gone:
	case <-time.After(5 * time.Second):
		t.Fatal("the target is still connected")
	}
	wait()
}

func TestForward_Refusals(t *testing.T) {
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := uint16(closed.Addr().(*net.TCPAddr).Port)
	_ = closed.Close()
	server, _ := newLink(t, &Connector{lookup: func(ctx context.Context, host string) ([]netip.Addr, error) {
		switch host {
		case "metadata.example":
			return []netip.Addr{netip.MustParseAddr("169.254.169.254")}, nil
		case "loop.example":
			return []netip.Addr{netip.MustParseAddr("::ffff:127.0.0.1")}, nil
		}
		return nil, errors.New("no such host")
	}})
	for _, c := range []struct {
		host string
		g    Grant
		code string
	}{
		{"127.0.0.1", hostGrant, CodeConnectionRefused},
		{"127.0.0.1", Grant{Networks: everything}, CodeNotAllowed},
		{"0.0.0.0", Grant{Networks: everything}, CodeNotAllowed},
		{"metadata.example", Grant{Named: true, ThisHost: true}, CodeNotAllowed}, // a listed name does not open it
		{"loop.example", Grant{Named: true}, CodeNotAllowed},
		{"none.example", Grant{Named: true}, CodeUnresolved},
		{"127.1", hostGrant, CodeMalformed},
	} {
		if _, _, err := Open(t.Context(), server, c.host, port, c.g, ""); refusalCode(err) != c.code {
			t.Errorf("%s: %v, want %s", c.host, err, c.code)
		}
	}
	if _, _, err := Open(t.Context(), server, "127.0.0.1", 0, hostGrant, ""); refusalCode(err) != CodeMalformed {
		t.Errorf("port 0: %v", err)
	}
}

// An agent without the handler answers with StreamReject.
func TestOpen_OldAgent(t *testing.T) {
	a, b := net.Pipe()
	go func() {
		_ = link.WriteFrame(b, &v2pb.StreamReject{Code: "unsupported_type", Message: "no handler"})
		_ = b.Close()
	}()
	if _, _, err := Open(t.Context(), openerFunc(func() io.ReadWriteCloser { return a }), "a", 1, hostGrant, ""); refusalCode(err) != CodeUnsupported {
		t.Fatal(err)
	}
}

type openerFunc func() io.ReadWriteCloser

func (f openerFunc) OpenContext(context.Context, v2pb.StreamType, []byte, string) (io.ReadWriteCloser, error) {
	return f(), nil
}

// The name is asked for once and the address that was judged is dialed:
// a name server that changes its answer gains nothing.
func TestConnect_DialsWhatItJudged(t *testing.T) {
	port := target(t, func(c *net.TCPConn) { _ = c.Close() })
	lookups := 0
	c := &Connector{
		own: func() ([]netip.Addr, error) { return nil, nil },
		lookup: func(context.Context, string) ([]netip.Addr, error) {
			lookups++
			if lookups > 1 {
				return []netip.Addr{netip.MustParseAddr("169.254.169.254")}, nil
			}
			// The first two are not allowed and must not be dialed.
			return []netip.Addr{netip.MustParseAddr("169.254.169.254"), netip.MustParseAddr("10.9.9.9"), netip.MustParseAddr("127.0.0.1")}, nil
		},
	}
	meta, _ := proto.Marshal(&v2pb.TcpConnectRequest{Host: "db.internal", Port: uint32(port), ThisHost: true, TimeoutMs: 3000})
	conn, err := c.connect(t.Context(), meta)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if got := conn.RemoteAddr().(*net.TCPAddr).IP.String(); got != "127.0.0.1" || lookups != 1 {
		t.Errorf("dialed %s after %d lookups", got, lookups)
	}
}

// Without the list of its own addresses the agent must refuse, not guess.
func TestConnect_OwnAddressesUnknown(t *testing.T) {
	c := &Connector{own: func() ([]netip.Addr, error) { return nil, errors.New("denied") }}
	if _, err := c.dial(t.Context(), "10.0.0.1", 80, Grant{Networks: everything}); err == nil {
		t.Fatal("connected")
	}
}

// A connection from an address to itself never left the machine, whatever
// the interfaces say.
func TestReachedItself(t *testing.T) {
	port := target(t, func(c *net.TCPConn) { _ = c.Close() })
	conn, err := dialAddr(t.Context(), netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), port), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if !reachedItself(conn) {
		t.Error("not noticed")
	}
}

// So such a connection is refused even if the address was not known as the
// host's own.
func TestConnect_RefusesWhatReachedItself(t *testing.T) {
	addrs, err := new(Connector).ownAddrs()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(addrs, func(ip netip.Addr) bool { return ip.Is4() && ip.IsGlobalUnicast() })
	if i < 0 {
		t.Skip("this machine has only loopback")
	}
	ln, err := net.Listen("tcp", netip.AddrPortFrom(addrs[i], 0).String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	c := &Connector{own: func() ([]netip.Addr, error) { return nil, nil }}
	port := uint16(ln.Addr().(*net.TCPAddr).Port)
	if _, err := c.dial(t.Context(), addrs[i].String(), port, Grant{Networks: everything}); refusalCode(err) != CodeNotAllowed {
		t.Errorf("got %v", err)
	}
}

func TestConnect_Timeout(t *testing.T) {
	c := &Connector{lookup: func(ctx context.Context, _ string) ([]netip.Addr, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	meta, _ := proto.Marshal(&v2pb.TcpConnectRequest{Host: "slow.internal", Port: 80, Named: true, TimeoutMs: 20})
	if _, err := c.connect(t.Context(), meta); refusalCode(err) != CodeTimeout {
		t.Fatal(err)
	}
}

func TestConnect_TooMany(t *testing.T) {
	c := &Connector{}
	c.open.Store(maxOpen)
	if _, err := c.connect(t.Context(), nil); refusalCode(err) != CodeBusy {
		t.Fatal(err)
	}
}

func TestConnect_Malformed(t *testing.T) {
	bad, _ := proto.Marshal(&v2pb.TcpConnectRequest{Host: "a", Port: 80, Networks: []string{"10.0.0.0"}})
	for _, meta := range [][]byte{{0xff}, nil, bad} {
		if _, err := new(Connector).connect(t.Context(), meta); refusalCode(err) != CodeMalformed {
			t.Errorf("%x: %v", meta, err)
		}
	}
}
