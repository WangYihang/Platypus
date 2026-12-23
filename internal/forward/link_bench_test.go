//go:build unix

package forward

import (
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// line copies src to dst like a line of rate bytes a second and a one-way
// delay. A full line holds the sender back; nothing is lost.
func line(dst, src net.Conn, rate int, delay time.Duration) {
	type piece struct {
		at   time.Time
		data []byte
	}
	const size = 1400
	const late = 5 * time.Millisecond // of time.Sleep; made up for below
	queue := make(chan piece, int(float64(rate)*delay.Seconds())/size+32)
	go func() {
		defer close(queue)
		free := time.Now()
		for {
			b := make([]byte, size)
			n, err := src.Read(b)
			if err != nil {
				return
			}
			if due := time.Now().Add(-late); free.Before(due) {
				free = due
			}
			free = free.Add(time.Duration(n) * time.Second / time.Duration(rate))
			time.Sleep(time.Until(free))
			queue <- piece{free.Add(late + delay), b[:n]}
		}
	}()
	for p := range queue {
		time.Sleep(time.Until(p.at))
		_, _ = dst.Write(p.data)
	}
	_ = dst.Close()
}

// slowLine listens in front of addr.
func slowLine(b *testing.B, addr string, rate int, delay time.Duration) string {
	// Loopback's segments of 64 KiB would not fit into the buffers below.
	small := func(_, _ string, c syscall.RawConn) error {
		return c.Control(func(fd uintptr) {
			_ = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_TCP, syscall.TCP_MAXSEG, 1400)
		})
	}
	listen, dial := net.ListenConfig{Control: small}, net.Dialer{Control: small}
	ln, err := listen.Listen(b.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			in, err := ln.Accept()
			if err != nil {
				return
			}
			out, err := dial.Dial("tcp", addr)
			if err != nil {
				return
			}
			for _, c := range []net.Conn{in, out} {
				_ = c.(*net.TCPConn).SetReadBuffer(64 << 10)
			}
			go line(out, in, rate, delay)
			go line(in, out, rate, delay)
		}
	}()
	return ln.Addr().String()
}

// realLink is a link as in production, Noise in WebSocket in TCP, over a
// slow line. The agent echoes RPC streams, which stand for a terminal.
func realLink(b *testing.B, rate int, delay time.Duration) *link.Session {
	keys, err := link.GenerateStaticKey()
	if err != nil {
		b.Fatal(err)
	}
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	agentKey, err := link.StaticKeyFromEd25519(priv)
	if err != nil {
		b.Fatal(err)
	}
	sessions := make(chan *link.Session, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer, err := link.Accept(w, r, link.ServerConfig{Keys: link.StaticKeys(keys)})
		if err != nil {
			return
		}
		conn, err := peer.Respond(link.Welcome{Status: link.WelcomeOK})
		if err != nil {
			return
		}
		sess, err := link.NewServerSession(conn)
		if err != nil {
			return
		}
		sessions <- sess
		<-r.Context().Done()
	}))
	b.Cleanup(srv.Close)
	agent, err := link.Dial(b.Context(), link.DialOptions{
		URL:       "ws://" + slowLine(b, strings.TrimPrefix(srv.URL, "http://"), rate, delay),
		ServerKey: keys.Public, Static: agentKey, Cert: []byte("cert"),
	})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = agent.Close() })
	c := NewConnector()
	go func() {
		for {
			hdr, stream, err := agent.Accept()
			if err != nil {
				return
			}
			if hdr.GetType() == v2pb.StreamType_STREAM_TYPE_TCP_CONNECT {
				go func() { _ = c.Serve(b.Context(), stream, hdr.GetMetadata()) }()
				continue
			}
			if hdr.GetType() == v2pb.StreamType_STREAM_TYPE_FILE_READ {
				go busy(stream, true, nil)
				continue
			}
			go func() { _, _ = io.Copy(stream, stream) }()
		}
	}()
	server := <-sessions
	go func() { _, _, _ = server.Accept() }() // answers the agent about arrivals
	b.Cleanup(func() { _ = server.Close() })
	return server
}

// BenchmarkLine shows that the line is as fast as it says.
func BenchmarkLine(b *testing.B) {
	for _, mbit := range []int{10, 100} {
		b.Run(fmt.Sprintf("%dMbit", mbit), func(b *testing.B) {
			var arrived atomic.Int64
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				b.Fatal(err)
			}
			defer func() { _ = ln.Close() }()
			go func() {
				if c, err := ln.Accept(); err == nil {
					busy(c, false, &arrived)
				}
			}()
			c, err := net.Dial("tcp", slowLine(b, ln.Addr().String(), mbit*1e6/8, 25*time.Millisecond))
			if err != nil {
				b.Fatal(err)
			}
			defer func() { _ = c.Close() }()
			go busy(c, true, nil)
			time.Sleep(time.Second)
			arrived.Store(0)
			for b.Loop() {
				time.Sleep(time.Second)
			}
			b.ReportMetric(float64(arrived.Load())/1e6/b.Elapsed().Seconds(), "MB/s")
			b.ReportMetric(0, "ns/op")
		})
	}
}

// BenchmarkTerminalBesideForward is the time a key press takes to come
// back while forwarded connections send as fast as they can:
//
//	go test -run '^$' -bench TerminalBesideForward -benchtime 100x ./internal/forward
func BenchmarkTerminalBesideForward(b *testing.B) {
	near, far := 20*time.Millisecond, 100*time.Millisecond
	for _, c := range []struct {
		name string
		load
	}{
		{"10Mbit-40ms/idle", load{mbit: 10, delay: near}},
		{"10Mbit-40ms/1", load{mbit: 10, delay: near, conns: 1}},
		{"10Mbit-40ms/4", load{mbit: 10, delay: near, conns: 4}},
		{"10Mbit-40ms/16", load{mbit: 10, delay: near, conns: 16}},
		{"10Mbit-40ms/16-up", load{mbit: 10, delay: near, conns: 16, up: true}},
		{"10Mbit-40ms/128", load{mbit: 10, delay: near, conns: 128}},
		{"10Mbit-40ms/download", load{mbit: 10, delay: near, downloads: 1}},
		{"10Mbit-40ms/4-downloads", load{mbit: 10, delay: near, downloads: 4}},
		{"10Mbit-40ms/16-and-download", load{mbit: 10, delay: near, conns: 16, downloads: 1}},
		{"100Mbit-40ms/1", load{mbit: 100, delay: near, conns: 1}},
		{"100Mbit-40ms/4", load{mbit: 100, delay: near, conns: 4}},
		{"100Mbit-40ms/16", load{mbit: 100, delay: near, conns: 16}},
		{"100Mbit-200ms/download", load{mbit: 100, delay: far, downloads: 1}},
		{"100Mbit-200ms/1", load{mbit: 100, delay: far, conns: 1}},
		{"100Mbit-200ms/16", load{mbit: 100, delay: far, conns: 16}},
		{"100Mbit-200ms/64", load{mbit: 100, delay: far, conns: 64}},
	} {
		b.Run(c.name, func(b *testing.B) { besideForward(b, c.load) })
	}
}

// load is what runs beside the terminal. A download is a stream like that
// of a file: nothing but the window of yamux holds it back.
type load struct {
	mbit             int
	delay            time.Duration // one way
	conns, downloads int
	up               bool // the connections send to the agent
}

func besideForward(b *testing.B, l load) {
	var moved, downloaded atomic.Int64
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go busy(c, !l.up, &moved)
		}
	}()
	server := realLink(b, l.mbit*1e6/8, l.delay)
	for range l.conns {
		conn, _, err := Open(b.Context(), server, "127.0.0.1", uint16(ln.Addr().(*net.TCPAddr).Port), Grant{ThisHost: true}, "")
		if err != nil {
			b.Fatal(err)
		}
		go busy(conn, l.up, &moved)
	}
	for range l.downloads {
		file, err := server.Open(v2pb.StreamType_STREAM_TYPE_FILE_READ, nil, "")
		if err != nil {
			b.Fatal(err)
		}
		go busy(file, false, &downloaded)
	}
	terminal, err := server.Open(v2pb.StreamType_STREAM_TYPE_RPC, nil, "")
	if err != nil {
		b.Fatal(err)
	}
	time.Sleep(6 * time.Second) // until the queues are full and the budget has settled
	moved.Store(0)
	downloaded.Store(0)
	start := time.Now()
	key := make([]byte, 64)
	var took []time.Duration
	for b.Loop() {
		pressed := time.Now()
		_, _ = terminal.Write(key)
		if _, err := io.ReadFull(terminal, key); err != nil {
			b.Fatal(err)
		}
		took = append(took, time.Since(pressed))
		time.Sleep(20 * time.Millisecond)
	}
	b.ReportMetric(float64(moved.Load())/1e6/time.Since(start).Seconds(), "MB/s")
	b.ReportMetric(float64(downloaded.Load())/1e6/time.Since(start).Seconds(), "MB/s-files")
	slices.Sort(took)
	b.ReportMetric(float64(took[len(took)/2].Milliseconds()), "ms-median")
	b.ReportMetric(float64(took[len(took)*95/100].Milliseconds()), "ms-p95")
	b.ReportMetric(0, "ns/op")
}

// busy sends without end, or counts what arrives.
func busy(c io.ReadWriter, sends bool, arrived *atomic.Int64) {
	buf := make([]byte, 32<<10)
	for {
		if sends {
			if _, err := c.Write(buf); err != nil {
				return
			}
			continue
		}
		n, err := c.Read(buf)
		if err != nil {
			return
		}
		arrived.Add(int64(n))
	}
}
