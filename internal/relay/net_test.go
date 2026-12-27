package relay

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
)

// A world is some hosts and a server in one process, in networks of memory.
// With testing/synctest its clock stands still while anybody works, so that
// hours take no time and every run measures the same.
type world struct {
	t     *testing.T
	ca    *project
	mu    sync.Mutex
	hosts map[string]*host
	conns []*wire
	// Links of the server, by host.
	links map[string]*simLink
	ups   map[string]int
	left  []Left // why links ended, but for those that just closed
	away  bool   // the server
	// Requests of new hosts that hosts passed on.
	enrolled atomic.Int64
}

type host struct {
	w      *world
	name   string
	nets   []string
	relay  *Relay
	listen *simListener
	delay  time.Duration // of all that leaves it
	busy   atomic.Bool
	stop   context.CancelFunc
	done   chan struct{}
	dead   bool            // no power: takes nothing and says nothing
	cut    map[string]bool // networks whose cable is pulled
}

const serverAddr = "server:9443"

func newWorld(t *testing.T) *world {
	return &world{t: t, ca: newProject(), hosts: map[string]*host{}, links: map[string]*simLink{}, ups: map[string]int{}}
}

// --- wires --------------------------------------------------------------------

type piece struct {
	b  []byte
	at time.Time
}

// wire is one direction and end of a connection, with a delay.
type wire struct {
	from, to string
	net      string
	w        *world
	mu       sync.Mutex // of what is sent
	closed   bool
	arrive   sync.Mutex // of what comes in; taken after mu, or the peer's mu
	queue    []piece
	wake     chan struct{}
	gone     bool
	peer     *wire
	deadline time.Time
	unsent   [][]byte // lost, and sent again later as TCP does; nil is the end
}

func (w *world) connect(from, to *host, netw string) (net.Conn, net.Conn) {
	a := &wire{from: from.name, to: to.name, net: netw, w: w, wake: make(chan struct{})}
	b := &wire{from: to.name, to: from.name, net: netw, w: w, wake: make(chan struct{})}
	a.peer, b.peer = b, a
	w.mu.Lock()
	w.conns = append(w.conns, a, b)
	w.mu.Unlock()
	return a, b
}

// lost tells whether a piece sent now never arrives.
func (w *world) lost(from, to, netw string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, n := range []string{from, to} {
		if h := w.hosts[n]; h != nil && (h.dead || h.cut[netw]) {
			return true
		}
	}
	return w.away && (from == "server" || to == "server")
}

func (c *wire) signal() { close(c.wake); c.wake = make(chan struct{}) }

func (c *wire) Write(b []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return 0, net.ErrClosed
	}
	return len(b), c.send(slices.Clone(b))
}

// send sends b, nil for the end, or keeps it for later. c.mu is held.
func (c *wire) send(b []byte) error {
	if len(c.unsent) > 0 || c.w.lost(c.from, c.to, c.net) {
		if c.unsent = append(c.unsent, b); len(c.unsent) == 1 {
			go c.sendAgain()
		}
		return nil
	}
	return c.deliver(b)
}

func (c *wire) sendAgain() {
	begin := time.Now()
	for wait := 200 * time.Millisecond; time.Since(begin) < 10*time.Minute; wait *= 2 {
		time.Sleep(wait)
		if c.w.lost(c.from, c.to, c.net) {
			continue
		}
		c.mu.Lock()
		for _, b := range c.unsent {
			_ = c.deliver(b)
		}
		c.unsent = nil
		c.mu.Unlock()
		return
	}
}

func (c *wire) deliver(b []byte) error {
	delay := time.Millisecond
	c.w.mu.Lock()
	for _, n := range []string{c.from, c.to} {
		if h := c.w.hosts[n]; h != nil {
			delay += h.delay
		}
	}
	c.w.mu.Unlock()
	p := c.peer
	p.arrive.Lock()
	defer p.arrive.Unlock()
	if p.gone {
		return errors.New("reset")
	}
	p.queue = append(p.queue, piece{b, time.Now().Add(delay)})
	p.signal()
	return nil
}

func (c *wire) Read(b []byte) (int, error) {
	for {
		c.arrive.Lock()
		if c.gone {
			c.arrive.Unlock()
			return 0, net.ErrClosed
		}
		wait := time.Hour
		if len(c.queue) > 0 {
			if wait = time.Until(c.queue[0].at); wait <= 0 {
				p := &c.queue[0]
				if p.b == nil {
					c.arrive.Unlock()
					return 0, io.EOF
				}
				n := copy(b, p.b)
				if p.b = p.b[n:]; len(p.b) == 0 {
					c.queue = c.queue[1:]
				}
				c.arrive.Unlock()
				return n, nil
			}
		}
		if !c.deadline.IsZero() {
			left := time.Until(c.deadline)
			if left <= 0 {
				c.arrive.Unlock()
				return 0, os.ErrDeadlineExceeded
			}
			wait = min(wait, left)
		}
		wake := c.wake
		c.arrive.Unlock()
		t := time.NewTimer(wait)
		select {
		case <-wake:
		case <-t.C:
		}
		t.Stop()
	}
}

func (c *wire) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	c.arrive.Lock()
	c.gone = true
	c.signal()
	c.arrive.Unlock()
	return c.send(nil)
}

func (c *wire) LocalAddr() net.Addr  { return simAddr(c.from) }
func (c *wire) RemoteAddr() net.Addr { return simAddr(c.to) }
func (c *wire) SetDeadline(t time.Time) error {
	c.arrive.Lock()
	defer c.arrive.Unlock()
	c.deadline = t
	c.signal()
	return nil
}
func (c *wire) SetReadDeadline(t time.Time) error { return c.SetDeadline(t) }
func (c *wire) SetWriteDeadline(time.Time) error  { return nil }

type simAddr string

func (simAddr) Network() string  { return "sim" }
func (a simAddr) String() string { return string(a) }

type simListener struct {
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func (l *simListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}
func (l *simListener) Close() error { l.once.Do(func() { close(l.done) }); return nil }
func (*simListener) Addr() net.Addr { return simAddr("listener") }

// dialFrom connects within a network that both are in.
func (w *world) dialFrom(h *host) func(context.Context, string) (net.Conn, error) {
	return func(ctx context.Context, addr string) (net.Conn, error) {
		name, _, _ := net.SplitHostPort(addr)
		to := &host{name: "server", nets: []string{"0"}}
		var listen *simListener
		far := 2 * time.Millisecond
		w.set(func() {
			if addr != serverAddr {
				if to = w.hosts[name]; to != nil {
					listen = to.listen
					far += 2 * to.delay
				}
			}
			far += 2 * h.delay
		})
		if to == nil {
			return nil, errors.New("no such host")
		}
		common := ""
		for _, n := range h.nets {
			if slices.Contains(to.nets, n) {
				common = n
			}
		}
		if common == "" {
			return nil, errors.New("network is unreachable")
		}
		if to.name != "server" && listen == nil {
			return nil, errors.New("connection refused")
		}
		if w.lost(h.name, to.name, common) {
			select {
			case <-ctx.Done():
			case <-time.After(askTimeout):
			}
			return nil, os.ErrDeadlineExceeded
		}
		time.Sleep(far)
		a, b := w.connect(h, to, common)
		if to.name == "server" {
			go w.serveLink(b)
			return a, nil
		}
		select {
		case listen.conns <- b:
			return a, nil
		case <-listen.done:
			return nil, errors.New("connection refused")
		}
	}
}

// --- the server and the agents ------------------------------------------------

// The link of the simulation: the host sends its name, "probe" or else, and
// the server sends each byte back that comes after it.
func (w *world) serveLink(c net.Conn) {
	defer func() { _ = c.Close() }()
	b := make([]byte, 64)
	for {
		n, err := c.Read(b)
		if err != nil {
			return
		}
		if _, err := c.Write(b[:n]); err != nil {
			return
		}
	}
}

type simLink struct {
	c     net.Conn
	mu    chan struct{} // one question at a time; synctest does not wait for a Mutex
	bytes atomic.Int64
	done  chan struct{}
	pong  chan struct{}
	host  *host
}

func newSimLink(c net.Conn, h *host) *simLink {
	l := &simLink{c: c, host: h, mu: make(chan struct{}, 1), done: make(chan struct{}), pong: make(chan struct{}, 1)}
	go func() {
		defer close(l.done)
		b := make([]byte, 64)
		for {
			n, err := c.Read(b)
			if err != nil {
				return
			}
			l.bytes.Add(int64(n))
			select {
			case l.pong <- struct{}{}:
			default:
			}
		}
	}()
	return l
}

func (l *simLink) Ping() (time.Duration, error) {
	l.mu <- struct{}{}
	defer func() { <-l.mu }()
	begin := time.Now()
	if _, err := l.c.Write([]byte("?")); err != nil {
		return 0, err
	}
	select {
	case <-l.pong:
		return time.Since(begin), nil
	case <-l.done:
		return 0, io.EOF
	}
}
func (l *simLink) Received() int64       { return l.bytes.Load() }
func (l *simLink) Idle() bool            { return !l.host.busy.Load() }
func (l *simLink) Done() <-chan struct{} { return l.done }

func simProbe(ctx context.Context, c net.Conn) (time.Duration, error) {
	begin := time.Now()
	if _, err := c.Write([]byte("!")); err != nil {
		return 0, err
	}
	_, err := io.ReadFull(c, make([]byte, 1))
	return time.Since(begin), errors.Join(err, ctx.Err())
}

func (w *world) add(name string, nets ...string) *host {
	h := &host{w: w, name: name, nets: nets, cut: map[string]bool{}}
	w.mu.Lock()
	w.hosts[name] = h
	w.mu.Unlock()
	return h
}

// start runs the relay of h and an agent that keeps a link.
func (h *host) start() {
	h.startWith(h.w.ca.cert(h.name), h.w.list())
}

func (h *host) startWith(cert tls.Certificate, l List) {
	w := h.w
	h.relay = New(Config{
		Name: h.name, Server: atServer, Roots: w.ca.pool, NameOf: commonName, Probe: simProbe,
		Certificate: func() (*tls.Certificate, error) { return &cert, nil },
		Log:         slog.New(slog.NewTextHandler(w.t.Output(), nil)).With("on", h.name),
		Dial:        w.dialFrom(h),
		Enroll: func(_ context.Context, sealed []byte) (int, []byte, error) {
			w.enrolled.Add(1)
			return 200, append([]byte("answer to "), sealed...), nil
		},
	})
	h.relay.Learn(l)
	listen := &simListener{conns: make(chan net.Conn), done: make(chan struct{})}
	w.set(func() { h.listen = listen })
	ctx, cancel := context.WithCancel(context.Background())
	h.stop, h.done = cancel, make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() { _ = h.relay.Serve(listen) })
	wg.Go(func() { h.agent(ctx) })
	go func() { wg.Wait(); close(h.done) }()
}

func (h *host) agent(ctx context.Context) {
	for ctx.Err() == nil {
		dctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		c, way, err := h.relay.Dial(dctx)
		cancel()
		if err != nil {
			wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			h.relay.Wait(wctx)
			cancel()
			continue
		}
		l := newSimLink(c, h)
		h.w.mu.Lock()
		h.w.links[h.name] = l
		h.w.ups[h.name]++
		h.w.mu.Unlock()
		err = h.relay.Watch(ctx, way, l)
		h.w.mu.Lock()
		if why := (*Left)(nil); errors.As(err, &why) {
			h.w.left = append(h.w.left, *why)
			if quiet := time.Since(why.Alive); why.Why == "" || quiet < 0 || quiet > time.Minute {
				h.w.t.Errorf("%s left with %+v", h.name, why)
			}
			if !supported(why) {
				h.w.t.Errorf("%s left as %q, from %+v to %+v", h.name, why.Why, why.Was, why.Now)
			}
		}
		delete(h.w.links, h.name)
		h.w.mu.Unlock()
		_ = c.Close()
	}
}

// kill ends the program: all its connections close.
func (h *host) kill() {
	h.stop()
	_ = h.listen.Close()
	h.w.mu.Lock()
	conns := slices.Clone(h.w.conns)
	h.w.mu.Unlock()
	for _, c := range conns {
		if c.from == h.name {
			_ = c.Close()
		}
	}
	<-h.done
}

func (w *world) set(change func()) { w.mu.Lock(); defer w.mu.Unlock(); change() }

func (w *world) list() List {
	l := List{Carry: true}
	w.mu.Lock()
	defer w.mu.Unlock()
	for n := range w.hosts {
		l.Hosts = append(l.Hosts, Host{Name: n, Addrs: []string{n + ":7420"}})
	}
	return l
}

func (w *world) stop() {
	for _, h := range w.hosts {
		if h.stop != nil {
			h.kill()
		}
	}
	w.mu.Lock()
	conns := slices.Clone(w.conns)
	w.mu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
	time.Sleep(20 * time.Minute) // what still waits ends
}

// online tells whether the link of name answers within a second.
func (w *world) online(name string) bool {
	w.mu.Lock()
	l := w.links[name]
	w.mu.Unlock()
	if l == nil {
		time.Sleep(100 * time.Millisecond)
		return false
	}
	n := l.Received()
	go func() { _, _ = l.Ping() }()
	time.Sleep(time.Second)
	return l.Received() > n
}

// settle returns how long it took until all but some answered.
func (w *world) settle(most time.Duration, but ...string) time.Duration {
	w.t.Helper()
	begin := time.Now()
	for {
		at := time.Since(begin)
		var missing []string
		var mu sync.Mutex
		var wg sync.WaitGroup
		for n := range w.hosts {
			if !slices.Contains(but, n) {
				wg.Go(func() {
					if !w.online(n) {
						mu.Lock()
						missing = append(missing, n)
						mu.Unlock()
					}
				})
			}
		}
		wg.Wait()
		if len(missing) == 0 {
			return at
		}
		if at > most {
			w.t.Fatalf("after %s without a link: %v", at, missing)
		}
	}
}

func (w *world) path(name string) []string {
	r := w.hosts[name].relay
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.now == nil {
		return nil
	}
	return slices.Clone(r.now.Path)
}

// --- certificates -------------------------------------------------------------

type project struct {
	pool *x509.CertPool
	ca   *x509.Certificate
	key  ed25519.PrivateKey
}

func newProject() *project {
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	t := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "project"}, NotAfter: time.Now().Add(1000 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, _ := x509.CreateCertificate(rand.Reader, t, t, pub, key)
	ca, _ := x509.ParseCertificate(der)
	p := &project{x509.NewCertPool(), ca, key}
	p.pool.AddCert(ca)
	return p
}

func (p *project) cert(name string) tls.Certificate {
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	t := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: name}, NotAfter: p.ca.NotAfter,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, t, p.ca, pub, p.key)
	if err != nil {
		panic(fmt.Sprint("certificate: ", err))
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func commonName(c *x509.Certificate) (string, error) { return c.Subject.CommonName, nil }

func atServer() string { return serverAddr }

// supported tells whether what was measured agrees with the reason.
func supported(l *Left) bool {
	was, now := l.Was, l.Now
	switch l.Why {
	case link.LeftSilent:
		return was == nil && now == nil
	case link.LeftLighter:
		return was.Load > now.Load
	case link.LeftSlow:
		return now.RTT < was.RTT
	case link.LeftFaster:
		return cost(now.RTT, now.Path) < cost(was.RTT, was.Path)
	}
	return was != nil && now != nil
}
