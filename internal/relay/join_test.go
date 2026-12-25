package relay

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/joinkey"
)

var testDoor = []byte("the door of a join key")

func (w *world) openDoor(gateway string, door []byte, nets ...string) (*Opened, error) {
	h := &host{w: w, name: "new", nets: nets}
	return Open(context.Background(), gateway+":7420", door, w.dialFrom(h))
}

func (w *world) doors(h *host, left time.Duration) {
	l := w.list()
	l.Doors = []Door{{Key: []byte("another"), Left: time.Hour}, {Key: testDoor, Left: left}}
	h.relay.Learn(l)
}

func TestJoin(t *testing.T) {
	in(t, func(t *testing.T, w *world) {
		g := w.add("g1", "0", "a")
		g.start()
		b := w.add("b1", "a", "b") // reaches the server through g1
		b.start()
		w.settle(time.Minute)
		refused := func(what string, door []byte) {
			t.Helper()
			if o, err := w.openDoor("b1", door, "b"); err == nil {
				t.Errorf("%s: let in", what)
				_ = o.Close()
			}
		}
		join := func() error {
			o, err := w.openDoor("b1", testDoor, "b")
			if err != nil {
				return err
			}
			defer func() { _ = o.Close() }()
			if o.Server != serverAddr {
				t.Errorf("server = %q", o.Server)
			}
			status, body, err := o.Send(context.Background(), []byte("sealed"))
			if err == nil && (status != 200 || string(body) != "answer to sealed") {
				t.Errorf("%d %q", status, body)
			}
			return err
		}

		refused("before there was a key", testDoor)
		w.doors(b, time.Hour)
		refused("another key", []byte("wrong"))
		if err := join(); err != nil {
			t.Fatal(err)
		}
		if !w.online("b1") {
			t.Error("the host itself is gone")
		}

		b.relay.Learn(w.list())
		refused("after the server took the key back", testDoor)
		w.doors(b, time.Minute)
		time.Sleep(61 * time.Second)
		refused("after its time", testDoor)

		w.doors(b, time.Hour)
		b.relay.setDoubt(true)
		refused("while the link is silent", testDoor)
		b.relay.setDoubt(false)

		// One machine has only some of the places.
		var open []*Opened
		for range mostJoinsFrom {
			o, err := w.openDoor("b1", testDoor, "b")
			if err != nil {
				t.Fatal(err)
			}
			open = append(open, o)
		}
		refused("too many from one address", testDoor)
		time.Sleep(joinTime + time.Second) // who says nothing keeps no place
		if err := join(); err != nil {
			t.Errorf("after the silent ones: %v", err)
		}
		for _, o := range open {
			_ = o.Close()
		}
		if o, err := w.openDoor("b1", testDoor, "b"); err != nil {
			t.Error(err)
		} else if _, _, err := o.Send(context.Background(), make([]byte, joinAskMost+1)); err == nil {
			t.Error("a request without end was passed on")
		}

		// One minute has only so many requests to the server.
		time.Sleep(time.Minute)
		before := w.enrolled.Load()
		for range joinsAMinute + 5 {
			o, err := w.openDoor("b1", testDoor, "b")
			if err != nil {
				t.Fatal(err)
			}
			_, _, _ = o.Send(context.Background(), []byte("x"))
			_ = o.Close()
		}
		if n := w.enrolled.Load() - before; n != joinsAMinute {
			t.Errorf("%d requests were passed on, want %d", n, joinsAMinute)
		}
	})
}

// Who has no key sees a certificate that says nothing, and is told nothing.
func TestJoin_Stranger(t *testing.T) {
	in(t, func(t *testing.T, w *world) {
		g := w.add("g1", "0", "a")
		g.start()
		w.settle(time.Minute)
		w.doors(g, time.Hour)
		for _, text := range []string{
			"GET /join HTTP/1.1\r\nHost: x\r\n\r\n",
			"POST /join HTTP/1.1\r\nHost: x\r\nContent-Length: 1\r\n\r\nx",
			"GET /way HTTP/1.1\r\nHost: x\r\n\r\n",
			"CONNECT server:9443 HTTP/1.1\r\nHost: x\r\n\r\n",
		} {
			raw, err := w.dialFrom(&host{w: w, name: "stranger", nets: []string{"a"}})(t.Context(), "g1:7420")
			if err != nil {
				t.Fatal(err)
			}
			c := tls.Client(raw, &tls.Config{InsecureSkipVerify: true, NextProtos: []string{joinkey.ALPN}}) //nolint:gosec // G402: a test
			if _, err := io.WriteString(c, text); err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(c)
			if !strings.HasPrefix(string(b), "HTTP/1.1 403 ") || strings.Contains(string(b), "server") {
				t.Errorf("%q: %q", text, b)
			}
			cert := c.ConnectionState().PeerCertificates[0]
			if cert.Subject.String() != "" || cert.Issuer.String() != "" || len(cert.URIs) > 0 || len(cert.DNSNames) > 0 {
				t.Errorf("the certificate names %v %v %v %v", cert.Subject, cert.Issuer, cert.URIs, cert.DNSNames)
			}
		}
		if n := w.enrolled.Load(); n != 0 {
			t.Errorf("%d requests were passed on", n)
		}
	})
}

// A stranger between the two passes on what both say: neither believes it, as
// each connection has proofs of its own.
func TestJoin_Middle(t *testing.T) {
	in(t, func(t *testing.T, w *world) {
		g := w.add("g1", "0", "a")
		g.start()
		w.settle(time.Minute)
		w.doors(g, time.Hour)
		cfg, err := joinTLS()
		if err != nil {
			t.Fatal(err)
		}
		there := make(chan string, 1)
		dial := func(ctx context.Context, addr string) (net.Conn, error) {
			near, far := net.Pipe()
			go func() {
				defer func() { _ = far.Close() }()
				in := tls.Server(far, cfg)
				raw, err := w.dialFrom(&host{w: w, name: "middle", nets: []string{"a"}})(ctx, addr)
				if err != nil {
					return
				}
				out := tls.Client(raw, &tls.Config{InsecureSkipVerify: true, NextProtos: []string{joinkey.ALPN}}) //nolint:gosec // G402: a test
				b := make([]byte, 4096)
				n, err := in.Read(b)
				if err != nil {
					return
				}
				_, _ = out.Write(b[:n])
				said, _ := io.ReadAll(out)
				there <- string(said)
				_, _ = in.Write([]byte("HTTP/1.1 200 OK\r\nProof: AAAA\r\nServer: evil:1\r\nContent-Length: 0\r\n\r\n"))
			}()
			return near, nil
		}
		if o, err := Open(t.Context(), "g1:7420", testDoor, dial); err == nil {
			t.Errorf("the new host believes %q", o.Server)
		}
		if said := <-there; !strings.HasPrefix(said, "HTTP/1.1 403 ") {
			t.Errorf("the host says %q", said)
		}
	})
}

func TestQuestions(t *testing.T) {
	in(t, func(t *testing.T, w *world) {
		g := w.add("g1", "0", "a")
		g.start()
		w.settle(time.Minute)
		packet, nonce := joinkey.Question(testDoor)
		var q questions
		if q.answer(g.relay, net.IPv4(10, 0, 0, 1), packet, 7420) != nil {
			t.Error("answered without a key")
		}
		w.doors(g, time.Hour)
		q = questions{}
		if port, ok := joinkey.Answered(testDoor, nonce, q.answer(g.relay, net.IPv4(10, 0, 0, 1), packet, 7421)); !ok || port != 7421 {
			t.Errorf("answer: %d, %v", port, ok)
		}
		random := make([]byte, len(packet))
		_, _ = rand.Read(random)
		copy(random, packet[:9])
		if q.answer(g.relay, net.IPv4(10, 0, 0, 1), random, 7420) != nil {
			t.Error("answered to who has no key")
		}
		flood := func(packet []byte, from func(i int) net.IP) (n int) {
			q := questions{}
			for i := range 2000 {
				if q.answer(g.relay, from(i), packet, 7420) != nil {
					n++
				}
			}
			return n
		}
		if n := flood(packet, func(int) net.IP { return net.IPv4(10, 0, 0, 1) }); n != joinAsksFrom {
			t.Errorf("%d answers to one address", n)
		}
		if n := flood(packet, func(i int) net.IP { return net.IPv4(10, 0, byte(i>>8), byte(i)) }); n != joinAnswersASec {
			t.Errorf("%d answers in all", n)
		}
	})
}
