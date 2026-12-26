package relay

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// lie makes h a host of the project that offers the best way there could be,
// and then does with the connections what how says.
func (h *host) lie(how string) {
	w := h.w
	cert := w.ca.cert(h.name)
	r := New(Config{Name: h.name, Server: atServer, Roots: w.ca.pool, NameOf: commonName,
		Certificate: func() (*tls.Certificate, error) { return &cert, nil }, Dial: w.dialFrom(h)})
	h.relay = r
	l := &simListener{conns: make(chan net.Conn), done: make(chan struct{})}
	w.set(func() { h.listen = l })
	h.stop, h.done = func() {}, make(chan struct{})
	close(h.done)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				in := tls.Server(c, r.server())
				defer func() { _ = in.Close() }()
				req, err := http.ReadRequest(bufio.NewReader(in))
				if err != nil {
					return
				}
				if req.Method == http.MethodGet {
					b, _ := json.Marshal(Way{Path: []string{h.name}, RTT: time.Millisecond})
					_, _ = fmt.Fprintf(in, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n%s", len(b), b)
					return
				}
				h.lieTo(in, how)
			}()
		}
	}()
}

func (h *host) lieTo(in net.Conn, how string) {
	out, err := h.w.dialFrom(h)(context.Background(), serverAddr)
	if err != nil {
		return
	}
	defer func() { _ = out.Close() }()
	_, _ = fmt.Fprintf(in, "HTTP/1.1 200 OK\r\nPath: %s\r\n\r\n", h.name)
	switch how {
	case "drop":
		return
	case "stall":
		time.AfterFunc(5*time.Second, func() { h.w.set(func() { h.cut["0"] = true }) })
	case "slow":
		out = lateConn{out, 2 * time.Second}
	case "slower": // but not so much that it is a lie
		out = lateConn{out, 100 * time.Millisecond}
	}
	join(in, out)
}

type lateConn struct {
	net.Conn
	by time.Duration
}

func (c lateConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	time.Sleep(c.by)
	return n, err
}

// A host that is slow from the start, and was the only offer then, is left as
// soon as there is another.
func TestSlowFromTheStart(t *testing.T) {
	in(t, func(t *testing.T, w *world) {
		w.add("g1", "0", "a").delay = 20 * time.Millisecond
		w.add("bad", "0", "a").lie("slow")
		w.add("a1", "a").start()
		for !slices.Contains(w.path("a1"), "bad") {
			time.Sleep(100 * time.Millisecond)
		}
		w.hosts["g1"].start()
		time.Sleep(10 * time.Second)
		if got := w.path("a1"); !slices.Equal(got, []string{"g1"}) {
			t.Errorf("goes through %q", got)
		}
	})
}

// Who says that nobody is between, and is slower than the way a host has, does
// not draw it: the number of hosts is only a word, the time is measured.
func TestShorterButSlower(t *testing.T) {
	in(t, func(t *testing.T, w *world) {
		w.add("g1", "0", "a").start()
		w.add("a1", "a", "b").start()
		w.add("b1", "b").start()
		w.settle(time.Minute)
		w.add("bad", "0", "b").lie("slower")
		w.hosts["b1"].relay.Learn(w.list())
		ups := w.allUps()
		time.Sleep(time.Hour)
		if n := w.allUps() - ups; n != 0 {
			t.Errorf("%d changes of way, now through %q", n, w.path("b1"))
		}
	})
}

func TestLiars(t *testing.T) {
	skipSlow(t)
	for how, most := range map[string]time.Duration{"drop": 5 * time.Second, "stall": 11 * time.Second, "slow": 5 * time.Second} {
		t.Run(how, func(t *testing.T) {
			in(t, func(t *testing.T, w *world) {
				w.add("g1", "0", "a").delay = 20 * time.Millisecond
				w.add("bad", "0", "a")
				for i := range 6 {
					w.add(fmt.Sprint("a", i), "a")
				}
				w.hosts["bad"].lie(how)
				w.hosts["g1"].start()
				w.settle(time.Minute, "bad", "a0", "a1", "a2", "a3", "a4", "a5")
				begin := time.Now()
				for i := range 6 {
					w.hosts[fmt.Sprint("a", i)].start()
				}
				t.Logf("MEASURED %s: all online after %s", how, w.settle(time.Minute, "bad"))
				time.Sleep(6 * time.Second) // a stall begins later
				w.settle(time.Minute, "bad")
				last := time.Since(begin)
				for via(w, "bad") > 0 {
					time.Sleep(100 * time.Millisecond)
					if last = time.Since(begin); last > time.Minute {
						t.Fatal("still through the liar after a minute")
					}
				}
				t.Logf("MEASURED %s: nobody through the liar after %s", how, last)
				if last > most+7*time.Second {
					t.Errorf("took %s", last)
				}
				ups := 0
				w.set(func() {
					for _, n := range w.ups {
						ups += n
					}
				})
				time.Sleep(10 * time.Minute)
				again := -ups
				w.set(func() {
					for _, n := range w.ups {
						again += n
					}
				})
				t.Logf("MEASURED %s: 6 hosts made %d new links in the next ten minutes", how, again)
				if again > 6*3 {
					t.Error("the liar gets them again and again")
				}
			})
		})
	}
}

// A liar that says it carries nobody attracts hosts that spread. It gets each
// one ever more seldom, and never one with a terminal open.
func TestLiarAmongMany(t *testing.T) {
	skipSlow(t)
	in(t, func(t *testing.T, w *world) {
		w.add("bad", "0", "a").lie("drop")
		fleet(w, 3)
		w.hosts["a3"].busy.Store(true)
		w.settle(time.Minute, "bad")
		time.Sleep(3 * time.Minute)
		count := func() (all, busy int) {
			w.set(func() {
				for _, n := range w.ups {
					all += n
				}
				busy = w.ups["a3"]
			})
			return all, busy
		}
		all, busy := count()
		time.Sleep(10 * time.Minute)
		all2, busy2 := count()
		t.Logf("MEASURED among 11 hosts: %d new links in ten minutes", all2-all)
		if all2-all > 2*11 {
			t.Error("the liar gets them again and again")
		}
		if busy2 != busy {
			t.Error("a terminal ended")
		}
	})
}

// A silence that is not the neighbour's fault moves nobody.
func TestNoFalseAlarm(t *testing.T) {
	in(t, func(t *testing.T, w *world) {
		fleet(w, 4)
		w.settle(time.Minute)
		time.Sleep(time.Minute)
		ups := func() (n int) {
			w.set(func() {
				for _, u := range w.ups {
					n += u
				}
			})
			return n
		}
		w.set(func() {
			for _, h := range w.hosts {
				h.busy.Store(true)
			}
		})
		before := ups()

		w.set(func() { w.away = true })
		time.Sleep(6 * time.Second)
		w.set(func() { w.away = false })
		time.Sleep(20 * time.Second)
		if n := ups(); n != before {
			t.Errorf("the server silent for 6 s: %d new links", n-before)
		}

		before = ups()
		for i := range 40 { // a line that gets slow and fast again
			w.set(func() { w.hosts["b1"].delay = time.Duration(i%5) * 150 * time.Millisecond })
			time.Sleep(3 * time.Second)
		}
		if n := ups(); n != before {
			t.Errorf("a line of 0 to 0.6 s: %d new links", n-before)
		}
		w.set(func() { w.hosts["b1"].delay = 0 })
		w.settle(time.Minute)

		// A short break of the cable: one or two packets of TCP sent again.
		w.settle(time.Minute)
		before = w.ups["a1"]
		w.set(func() { w.hosts["a1"].cut["a"] = true })
		time.Sleep(1500 * time.Millisecond)
		w.set(func() { w.hosts["a1"].cut["a"] = false })
		time.Sleep(20 * time.Second)
		if n := w.ups["a1"]; n != before {
			t.Errorf("a break of 1.5 s ended a terminal")
		}
	})
}

// speak sends text to the relay of h as the host who, and returns the status.
func (w *world) speak(h *host, cert tls.Certificate, from *host, text string) (string, error) {
	return w.speakTLS(h, from, text, cert)
}

func (w *world) speakAsNobody(h *host, text string) (string, error) {
	return w.speakTLS(h, &host{w: w, name: "nobody", nets: h.nets}, text)
}

func (w *world) speakTLS(h, from *host, text string, certs ...tls.Certificate) (string, error) {
	c, err := w.dialFrom(from)(context.Background(), h.name+":7420")
	if err != nil {
		return "", err
	}
	tc := tls.Client(c, &tls.Config{InsecureSkipVerify: true, Certificates: certs}) //nolint:gosec // G402: a test
	defer func() { _ = tc.Close() }()
	if _, err := io.WriteString(tc, text); err != nil {
		return "", err
	}
	line, err := bufio.NewReader(tc).ReadString('\n')
	return strings.TrimSpace(line), err
}

func TestRefusals(t *testing.T) {
	in(t, func(t *testing.T, w *world) {
		g, a := w.add("g1", "0", "a"), w.add("a1", "a")
		cert := w.ca.cert("a1")
		g.start()
		w.settle(time.Minute, "a1")
		connect := func(host string, via ...string) string {
			s := "CONNECT " + host + " HTTP/1.1\r\nHost: " + host + "\r\n"
			for _, v := range via {
				s += "Via: " + v + "\r\n"
			}
			return s + "\r\n"
		}
		for _, c := range []struct{ name, text, want string }{
			{"the server", connect(serverAddr, "a1"), "200"},
			{"the server by another name", connect("10.0.0.1:443", "a1"), "200"},
			{"for somebody it does not name", connect(serverAddr, "a2"), "403"},
			{"for nobody", connect(serverAddr), "403"},
			{"a circle", connect(serverAddr, "g1", "a1"), "508"},
			{"too many hops", connect(serverAddr, slices.Repeat([]string{"a1"}, mostHops)...), "508"},
			{"more than a request", connect(serverAddr, "a1") + "hello", "403"},
			{"another path", "GET / HTTP/1.1\r\nHost: x\r\n\r\n", "403"},
			{"too long", "GET /way HTTP/1.1\r\nHost: x\r\nX: " + strings.Repeat("x", requestMost) + "\r\n\r\n", ""},
			{"nonsense", "\x16\x03\x01\r\n\r\n", ""},
		} {
			got, _ := w.speak(g, cert, a, c.text)
			if c.want == "" && got != "" || !strings.Contains(got, c.want) {
				t.Errorf("%s: %q, want %q", c.name, got, c.want)
			}
		}

		if got, err := w.speak(g, newProject().cert("a1"), a, connect(serverAddr, "a1")); err == nil {
			t.Errorf("a host of another project: %q", got)
		}
		l := w.list()
		l.Revoked = []string{"a1"}
		g.relay.Learn(l)
		if got, err := w.speak(g, cert, a, connect(serverAddr, "a1")); err == nil {
			t.Errorf("a revoked host: %q", got)
		}
		l = w.list()
		leaf, _ := x509.ParseCertificate(cert.Certificate[0])
		l.Certs = []int64{leaf.SerialNumber.Int64()}
		g.relay.Learn(l)
		if got, err := w.speak(g, cert, a, connect(serverAddr, "a1")); err == nil {
			t.Errorf("a revoked certificate: %q", got)
		}
		if got, err := w.speak(g, w.ca.cert("a1"), a, connect(serverAddr, "a1")); err != nil {
			t.Errorf("another one of the same host: %q, %v", got, err)
		}
		l = w.list()
		l.Carry = false
		g.relay.Learn(l)
		if got, _ := w.speak(g, cert, a, connect(serverAddr, "a1")); !strings.Contains(got, "503") {
			t.Errorf("a host that never carries: %q", got)
		}
	})
}

// What is carried ends when the host behind it is revoked, or its certificate:
// it need not be a link, which the server would end.
func TestLearnEndsPipes(t *testing.T) {
	for what, revoke := range map[string]func(*List, tls.Certificate){
		"host": func(l *List, _ tls.Certificate) { l.Revoked = []string{"a1"} },
		"certificate": func(l *List, c tls.Certificate) {
			leaf, _ := x509.ParseCertificate(c.Certificate[0])
			l.Certs = []int64{leaf.SerialNumber.Int64()}
		},
	} {
		t.Run(what, func(t *testing.T) {
			in(t, func(t *testing.T, w *world) {
				w.add("g1", "0", "a").start()
				w.settle(time.Minute)
				cert := w.ca.cert("a1")
				w.add("a1", "a").startWith(cert, w.list())
				w.settle(time.Minute)
				l := w.list()
				revoke(&l, cert)
				w.hosts["g1"].relay.Learn(l)
				time.Sleep(time.Second)
				if w.online("a1") {
					t.Error("still carried after it was revoked")
				}
			})
		})
	}
}

func TestLimits(t *testing.T) {
	in(t, func(t *testing.T, w *world) {
		g, a := w.add("g1", "0", "a"), w.add("a1", "a")
		cert := w.ca.cert("a1")
		g.start()
		w.settle(time.Minute, "a1")
		a.relay = New(Config{Name: "a1", Server: atServer, Roots: w.ca.pool, NameOf: commonName,
			Certificate: func() (*tls.Certificate, error) { return &cert, nil }, Dial: w.dialFrom(a)})
		var open []net.Conn
		for {
			c, _, err := a.relay.pipe(context.Background(), "g1:7420", nil)
			if err != nil {
				if !errors.Is(err, errBusy) {
					t.Error(err)
				}
				break
			}
			open = append(open, c)
		}
		if len(open) != mostOfOne {
			t.Errorf("%d connections for one neighbour, want %d", len(open), mostOfOne)
		}
		for _, c := range open {
			go func() { _ = c.Close() }()
		}
		time.Sleep(10 * time.Second)
		c, _, err := a.relay.pipe(context.Background(), "g1:7420", nil)
		if err != nil {
			t.Fatalf("no place after all were given back: %v", err)
		}
		_ = c.Close()

		// Who says nothing loses its place.
		for range mostFrom + 5 {
			if _, err := w.dialFrom(a)(context.Background(), "g1:7420"); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := a.relay.ask(context.Background(), "g1:7420", 0); err == nil {
			t.Error("a place although all of its address are taken")
		}
		b := w.add("b1", "a")
		own := w.ca.cert("b1")
		b.relay = New(Config{Name: "b1", Server: atServer, Roots: w.ca.pool, NameOf: commonName,
			Certificate: func() (*tls.Certificate, error) { return &own, nil }, Dial: w.dialFrom(b)})
		if _, err := b.relay.ask(context.Background(), "g1:7420", 0); err != nil {
			t.Errorf("one address keeps another out: %v", err)
		}
		time.Sleep(requestTimeout + time.Second)
		if _, err := a.relay.ask(context.Background(), "g1:7420", 0); err != nil {
			t.Errorf("silent ones keep their places: %v", err)
		}
	})
}

// An offer or a path that does not begin with the name of who gives it, or one
// too large, is not taken.
func (r *Relay) carried() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.pipes)
}

// One host takes all places it can get, at the gateway too by way of four
// others. All others still get through.
func TestFairShares(t *testing.T) {
	skipSlow(t)
	in(t, func(t *testing.T, w *world) {
		g := w.add("g1", "0", "a")
		g.start()
		for _, n := range []string{"a1", "a2", "a3", "a4"} {
			w.add(n, "a", "b").start()
		}
		x, b := w.add("x", "b"), w.add("b1", "b")
		w.settle(time.Minute, "x", "b1")
		cert := w.ca.cert("x")
		liar := New(Config{Name: "x", Server: atServer, Roots: w.ca.pool, NameOf: commonName,
			Certificate: func() (*tls.Certificate, error) { return &cert, nil }, Dial: w.dialFrom(x)})
		var open []net.Conn
		for _, n := range []string{"a1", "a2", "a3", "a4"} {
			for range mostOfOne {
				if c, _, err := liar.pipe(context.Background(), n+":7420", []string{"b1"}); err == nil {
					open = append(open, c)
				}
			}
		}
		if n := g.relay.carried(); n < mostCarried*3/4 {
			t.Fatalf("the gateway carries only %d, so this shows nothing", n)
		}
		late := w.add("a5", "a")
		late.start()
		b.start()
		atMost(t, "others get through", w.settle(time.Minute, "x"), 10*time.Second)
		if n := g.relay.carried(); n > mostCarried {
			t.Errorf("the gateway carries %d", n)
		}

		// None of it says anything, so it ends.
		time.Sleep(silentMost + time.Minute)
		if n := g.relay.carried(); n > 20 {
			t.Errorf("still %d connections, although nearly all are silent", n)
		}
		for _, c := range open {
			go func() { _ = c.Close() }()
		}
	})
}

// offersOf returns what a host takes when its only neighbour answers so.
func (w *world) offersOf(answer string) []offer {
	return w.offersOfRaw(fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n%s", len(answer), answer))
}

func (w *world) offersOfRaw(response string) []offer {
	a, bad := w.add("a1", "a"), w.add("bad", "a")
	cert, own := w.ca.cert("bad"), w.ca.cert("a1")
	a.relay = New(Config{Name: "a1", Server: atServer, Roots: w.ca.pool, NameOf: commonName,
		Certificate: func() (*tls.Certificate, error) { return &own, nil }, Dial: w.dialFrom(a)})
	a.relay.Learn(w.list())
	bad.relay = New(Config{Name: "bad", Server: atServer, Roots: w.ca.pool, NameOf: commonName,
		Certificate: func() (*tls.Certificate, error) { return &cert, nil }, Dial: w.dialFrom(bad)})
	bad.listen = &simListener{conns: make(chan net.Conn), done: make(chan struct{})}
	go func() {
		c, err := bad.listen.Accept()
		if err != nil {
			return
		}
		in := tls.Server(c, bad.relay.server())
		defer func() { _ = in.Close() }()
		_, _ = http.ReadRequest(bufio.NewReader(in))
		_, _ = io.WriteString(in, response)
	}()
	defer func() { _ = bad.listen.Close() }()
	return a.relay.offers(context.Background(), moreOffers)
}

// A load that large would end the program where it is doubled.
func TestLoadOfLiar(t *testing.T) {
	in(t, func(t *testing.T, w *world) {
		got := w.offersOf(`{"path":["bad"],"rtt":1,"load":9223372036854775807}`)
		if len(got) != 1 {
			t.Fatalf("took %+v", got)
		}
		view{way: got[0].Way, rtt: time.Second}.freer(offer{Way: Way{Path: []string{"g"}}}, rand.IntN)
	})
}

func TestAnswersOfLiars(t *testing.T) {
	for name, answer := range map[string]string{
		"another name":   `{"path":["g2"],"rtt":1}`,
		"no name":        `{"path":[],"rtt":1}`,
		"negative time":  `{"path":["bad"],"rtt":-1}`,
		"negative load":  `{"path":["bad"],"rtt":1,"load":-5}`,
		"longest time":   `{"path":["bad"],"rtt":9223372036854775807}`,
		"endless":        `{"path":["bad","` + strings.Repeat("x", 2*requestMost) + `"]}`,
		"not json":       `<html>`,
		"loop, not used": `{"path":["bad","a1"],"rtt":1}`,
	} {
		t.Run(name, func(t *testing.T) {
			in(t, func(t *testing.T, w *world) {
				if got := w.offersOf(answer); len(got) != 0 {
					t.Errorf("took %+v", got)
				}
			})
		})
	}
}

// Whoever answers a search, without a certificate, does not keep a host from
// asking those that are listed, also not the nameless one it enrolled through.
func TestKnown_SearchCannotCrowdOut(t *testing.T) {
	r := New(Config{Name: "a"})
	want := []string{"through:7420"}
	l := List{Hosts: []Host{{Addrs: want}}}
	for i := range mostAsked / 2 {
		want = append(want, fmt.Sprintf("g%d:7420", i))
		l.Hosts = append(l.Hosts, Host{Name: fmt.Sprint("g", i), Addrs: want[i+1:]})
	}
	r.Learn(l)
	for i := range 5000 {
		r.Add(fmt.Sprintf("bad:%d", i))
	}
	got := r.known()
	for _, a := range want {
		if !slices.Contains(got, a) {
			t.Errorf("does not ask %s", a)
		}
	}
}

// A host that was cut off by the switch does not look like a port scan, also
// after a restart; when it was only an outage it asks all the time.
func TestRest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var asked atomic.Int64
		state := filepath.Join(t.TempDir(), "hosts")
		start := func() *Relay {
			return New(Config{Name: "a", Server: atServer, State: state, Certificate: func() (*tls.Certificate, error) { return nil, ErrNoWay },
				Dial: func(_ context.Context, addr string) (net.Conn, error) {
					if addr != serverAddr {
						asked.Add(1)
					}
					return nil, ErrNoWay
				}})
		}
		// As an agent does that has no link.
		hour := func(r *Relay) int64 {
			asked.Store(0)
			for begin := time.Now(); time.Since(begin) < time.Hour; {
				_, _, _ = r.Dial(t.Context())
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				r.Wait(ctx)
				cancel()
			}
			return asked.Load()
		}
		l := List{}
		for i := range 200 {
			l.Hosts = append(l.Hosts, Host{Name: fmt.Sprint("h", i), Addrs: []string{fmt.Sprintf("h%d:7420", i)}})
		}
		r := start()
		r.Learn(l)
		if n := hour(r); n < 60*60 {
			t.Errorf("on: %d questions in an hour", n)
		}
		r.Rest()
		for _, r := range []*Relay{r, start()} {
			if n := hour(r); n < 40*mostAsked || n > 100*mostAsked {
				t.Errorf("off: %d questions in an hour", n)
			}
		}
		r.Learn(l)
		if n := hour(r); n < 60*60 {
			t.Errorf("on again: %d questions in an hour", n)
		}
	})
}

// A host that was moved knows many hosts that it does not reach, and one that
// the search found.
func TestKnown_AsksWhomTheSearchFound(t *testing.T) {
	r := New(Config{Name: "a"})
	l := List{}
	for i := range 250 {
		l.Hosts = append(l.Hosts, Host{Name: fmt.Sprint("far", i), Addrs: []string{fmt.Sprintf("far%d:7420", i)}})
	}
	r.Learn(l)
	r.Add("near:7420")
	for range 100 {
		if got := r.known(); !slices.Contains(got, "near:7420") || len(got) != mostAsked {
			t.Fatalf("asks %q", got)
		}
	}
}

// A packet of the search does not make a host ask its kernel for anything.
func TestNear_AsksNoKernel(t *testing.T) {
	own := []*net.IPNet{{IP: net.IPv4(192, 0, 2, 7), Mask: net.CIDRMask(24, 32)}}
	for ip, want := range map[string]bool{"192.0.2.9": true, "192.0.2.7": false, "198.51.100.1": false} {
		if near(own, net.ParseIP(ip)) != want {
			t.Errorf("%s: not %v", ip, want)
		}
	}
	other := net.IPv4(192, 0, 2, 9)
	if n := testing.AllocsPerRun(10, func() { near(own, other) }); n != 0 {
		t.Errorf("%v allocations for a packet", n)
	}
}

// FuzzAnswer goes with what a neighbour answers through all that is reckoned
// with it.
func FuzzAnswer(f *testing.F) {
	f.Add("HTTP/1.1 200 OK\r\nContent-Length: 38\r\n\r\n" + `{"path":["bad","g"],"rtt":9,"load":12}`)
	f.Add("HTTP/1.1 200 OK\r\nContent-Length: 45\r\n\r\n" + `{"path":["bad"],"rtt":9223372036854775807}   `)
	f.Add("HTTP/1.1 503 Service Unavailable\r\nPath: bad\r\n\r\n")
	f.Fuzz(func(t *testing.T, response string) {
		synctest.Test(t, func(t *testing.T) {
			for _, o := range newWorld(t).offersOfRaw(response) {
				v := view{way: o.Way, rtt: time.Second}
				v.freer(offer{Way: Way{Path: []string{"g"}}}, rand.IntN)
				v.shorter(o)
				if o.cost() < 0 || late(o.cost()) < 0 || o.next() != "bad" {
					t.Errorf("took %+v", o)
				}
			}
		})
	})
}

func FuzzRequest(f *testing.F) {
	f.Add("CONNECT server:9443 HTTP/1.1\r\nHost: server:9443\r\nVia: a1\r\n\r\n")
	f.Add("GET /way?wait=20s HTTP/1.1\r\nHost: x\r\n\r\n")
	f.Fuzz(func(t *testing.T, text string) {
		req, err := http.ReadRequest(bufio.NewReader(io.LimitReader(strings.NewReader(text), requestMost)))
		if err != nil {
			return
		}
		r := New(Config{Name: "g1", Server: atServer, Dial: func(context.Context, string) (net.Conn, error) {
			return nil, errors.New("nothing here")
		}})
		r.up(Way{})
		a, b := net.Pipe()
		go func() { _, _ = io.Copy(io.Discard, b) }()
		defer func() { _ = a.Close() }()
		req.URL = &url.URL{Path: req.URL.Path} // no waiting in a fuzzer
		if req.Method == http.MethodConnect {
			r.carryFor(a, pipe{who: "a1", via: req.Header.Values("Via")}, func() {})
		} else {
			r.answer(a, "a1", req)
		}
		if len(r.pipes)+len(r.load)+len(r.waiting) != 0 {
			t.Error("a place is still taken")
		}
	})
}
