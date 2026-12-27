// Package ways is how the agent reaches its server: directly, and through
// other hosts of its project while the server has that switched on
// (docs/design/mesh.md). The rules are in internal/relay.
package ways

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/relay"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Port is where a host carries others.
const Port = relay.Port

// stateFile keeps the hosts known. That it exists says that this is on.
const stateFile = "relay-hosts.json"

// offAfter is how long a host goes on after it was switched off: those behind
// it are told by way of it, and would else keep their port open and search on.
const offAfter = 10 * time.Second

// Options of an agent.
type Options struct {
	Root     string // of the identity
	Server   string // host:port, as in the URLs that are asked for, until Use
	TLSCAPEM []byte
	Port     int
	NoCarry  bool // carries nobody, whatever the server says
	Log      *slog.Logger
	// Through is the relay.ProxyURL of a host by which a new one enrolls.
	Through string
	// Dial replaces the network, in tests.
	Dial func(ctx context.Context, addr string) (net.Conn, error)
	// OffAfter replaces offAfter, in tests.
	OffAfter time.Duration
	// Rest replaces the time between questions while it is off, in tests.
	Rest time.Duration
}

// Ways is safe for concurrent use. It implements agent.Reach.
type Ways struct {
	o      Options
	server atomic.Pointer[string]
	heard  atomic.Pointer[func(string)]

	mu   sync.Mutex
	join *relay.Guest // for enrolling, nil when that is done
	on   *running     // nil while it is off
	link *linked      // nil without a link
	way  relay.Way
	soon bool // the link ended for a better way
	// left is about the last link: why it ended, and when the server was heard last.
	left relay.Left
	// reached: the way was there, but there is no link since. hurried: the last
	// wait was cut short, and there is no link since.
	reached, hurried bool
	end              *time.Timer
}

type running struct {
	relay  *relay.Relay
	ctx    context.Context
	cancel context.CancelFunc
	listen net.Listener // nil while it carries nobody
}

type linked struct {
	ctx  context.Context
	sess *link.Session
	open *atomic.Int64
}

// New returns the ways of an agent, with the hosts it knew before.
func New(o Options) (*Ways, error) {
	if o.Dial == nil {
		o.Dial = func(ctx context.Context, addr string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", addr)
		}
	}
	if o.OffAfter == 0 {
		o.OffAfter = offAfter
	}
	w := &Ways{o: o, left: relay.Left{Why: link.LeftStarted}}
	w.Use(o.Server)
	if o.Through != "" {
		var err error
		if w.join, err = relay.ParseProxyURL(o.Through); err != nil {
			return nil, err
		}
	}
	if _, err := os.Stat(w.state()); err == nil && !w.proxied() {
		w.mu.Lock()
		w.start()
		w.mu.Unlock()
	}
	return w, nil
}

// Use makes addr the address of the server.
func (w *Ways) Use(addr string) { w.server.Store(&addr) }

// OnServer sets who hears of another address by which a neighbour reached the
// server. Nothing but a link proves that it is the server's.
func (w *Ways) OnServer(f func(addr string)) { w.heard.Store(&f) }

func (w *Ways) addr() string { return *w.server.Load() }

func (w *Ways) state() string { return filepath.Join(w.o.Root, stateFile) }

// proxied: with a proxy in its environment a host has a way, and could carry
// nobody by it.
func (w *Ways) proxied() bool {
	req, err := http.NewRequest(http.MethodGet, "https://"+w.addr(), http.NoBody)
	if err != nil {
		return true
	}
	p, err := http.ProxyFromEnvironment(req)
	return err != nil || p != nil
}

// Direct tells whether the link goes from this host to the server by itself.
func (w *Ways) Direct() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.way.Path) == 0 && !w.proxied()
}

// Transport implements agent.Reach. Without a link it is for enrolling.
func (w *Ways) Transport(cfg *tls.Config) *http.Transport {
	w.mu.Lock()
	join := w.join
	if w.link != nil {
		join = nil
	}
	w.mu.Unlock()
	t := w.transport(cfg, func(relay.Way, bool) {})
	if join != nil {
		t.Proxy = nil // who is told of a host means that one
		t.DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) { return join.Dial(ctx, addr, w.o.Dial) }
	}
	return t
}

// LinkTransport implements agent.Reach.
func (w *Ways) LinkTransport(cfg *tls.Config) *http.Transport {
	return w.transport(cfg, func(way relay.Way, reached bool) {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.way, w.reached = way, reached
	})
}

func (w *Ways) transport(cfg *tls.Config, by func(way relay.Way, reached bool)) *http.Transport {
	return &http.Transport{
		Proxy:           http.ProxyFromEnvironment,
		TLSClientConfig: cfg,
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			w.mu.Lock()
			on := w.on
			w.mu.Unlock()
			if on == nil || addr != w.addr() {
				c, err := w.o.Dial(ctx, addr)
				by(relay.Way{}, err == nil)
				return c, err
			}
			c, way, err := on.relay.Dial(ctx)
			by(way, err == nil)
			return c, err
		},
	}
}

// Hello implements agent.Reach.
func (w *Ways) Hello() *link.HelloRelay {
	if w.proxied() {
		return nil // so the server sends no hosts
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	h := &link.HelloRelay{Refuses: w.o.NoCarry}
	if !w.o.NoCarry {
		h.Addrs = addresses(w.o.Port)
	}
	if len(w.way.Path) > 0 {
		h.Next = w.way.Path[0]
	}
	if h.Why = w.left.Why; !w.left.Alive.IsZero() {
		h.QuietMS = time.Since(w.left.Alive).Milliseconds()
	}
	if was, now := w.left.Was, w.left.Now; was != nil && now != nil {
		h.Better = &link.Better{WasRTTMS: was.RTT.Milliseconds(), RTTMS: now.RTT.Milliseconds(), WasLoad: int64(was.Load), Load: int64(now.Load)}
	}
	return h
}

// Linked says that the link is sess, with open streams. Call the returned
// func when it has ended.
func (w *Ways) Linked(ctx context.Context, sess *link.Session, open *atomic.Int64) (ended func()) {
	ctx, cancel := context.WithCancel(ctx)
	w.mu.Lock()
	defer w.mu.Unlock()
	l := &linked{ctx, sess, open}
	w.link, w.soon, w.reached, w.hurried = l, false, false, false
	w.left = relay.Left{}
	w.watch()
	return func() {
		cancel()
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.link == l {
			w.link = nil
			if w.left.Why == "" {
				w.left = relay.Left{Why: link.LeftEnded, Alive: time.Now()}
			}
		}
	}
}

// watch lets others use the way of the link. w.mu is held.
func (w *Ways) watch() {
	on, l, way := w.on, w.link, w.way
	if on == nil || l == nil {
		return
	}
	go func() {
		err := on.relay.Watch(on.ctx, way, watched{l})
		if on.ctx.Err() != nil {
			return
		}
		w.mu.Lock()
		w.soon = errors.Is(err, relay.ErrBetter)
		var why *relay.Left
		if errors.As(err, &why) && w.link == l {
			w.left = *why
		}
		w.mu.Unlock()
		_ = l.sess.Close()
	}()
}

// watched is what the relay has to know of the link.
type watched struct{ *linked }

func (l watched) Ping() (time.Duration, error) { return l.sess.Ping() }
func (l watched) Received() int64              { in, _ := l.sess.Traffic(); return in }
func (l watched) Idle() bool                   { return l.open.Load() == 0 }
func (l watched) Done() <-chan struct{}        { return l.ctx.Done() }

// Wait waits for d before the next attempt, or until there is a way. If there
// was one and still no link, it waits for all of d: the server may have said
// no, or the host between lies, and either would be asked again without end.
func (w *Ways) Wait(ctx context.Context, d time.Duration) {
	w.mu.Lock()
	on, way, soon, reached, all := w.on, w.way, w.soon, w.reached, w.reached || w.hurried
	w.soon, w.reached, w.hurried = false, false, false
	w.mu.Unlock()
	if soon {
		return
	}
	if on != nil && reached {
		on.relay.Failed(way)
	}
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	if on == nil || all {
		<-ctx.Done()
		return
	}
	on.relay.Wait(ctx)
	w.mu.Lock()
	w.hurried = ctx.Err() == nil
	w.mu.Unlock()
}

// Take does what the server says.
func (w *Ways) Take(h *v2pb.RelayHosts) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.end != nil {
		w.end.Stop()
		w.end = nil
	}
	if !h.GetOn() || w.proxied() {
		w.offLater()
		return
	}
	if w.on == nil {
		if !w.start() {
			return
		}
		defer w.watch()
	}
	l := relay.List{Revoked: h.GetRevoked(), Certs: h.GetRevokedCerts(), Carry: w.carry(h.GetCarry() && !w.o.NoCarry)}
	for _, x := range h.GetHosts() {
		l.Hosts = append(l.Hosts, relay.Host{Name: x.GetAgentId(), Addrs: x.GetAddrs()})
	}
	for _, x := range h.GetTickets() {
		l.Tickets = append(l.Tickets, relay.Ticket{Hash: x.GetHash(), Left: time.Duration(x.GetSecondsLeft()) * time.Second})
	}
	for _, x := range h.GetDoors() {
		l.Doors = append(l.Doors, relay.Door{Key: x.GetDoor(), Left: time.Duration(x.GetSecondsLeft()) * time.Second})
	}
	w.on.relay.Learn(l)
}

// Prepare is for a host that enrolls before it has Ways: the next Ways of root
// ask the host at first before others. Without one what was known is forgotten.
func Prepare(root, first string) error {
	path := filepath.Join(root, stateFile)
	if first == "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	b, err := json.Marshal(relay.List{Hosts: []relay.Host{{Addrs: []string{first}}}})
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

// Enrolled is for an agent that has a new identity: what it knew was of
// another project, perhaps. The host it enrolled through is the first it asks.
func (w *Ways) Enrolled() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.end != nil { // that was about the old hosts
		w.end.Stop()
		w.end = nil
	}
	w.off()
	join := w.join
	if w.join = nil; join != nil && w.start() {
		w.on.relay.Learn(relay.List{Hosts: []relay.Host{{Addrs: []string{join.Addr}}}})
	}
}

// offLater is off after a while, unless the server says otherwise until then.
// One that is here by way of another is cut off then: it goes on looking for a
// way, but seldom, or switching it on again would not bring it back. w.mu is held.
func (w *Ways) offLater() {
	if w.on == nil {
		w.off()
		return
	}
	behind := len(w.way.Path) > 0 // the link is up, so this is its way
	var end *time.Timer
	end = time.AfterFunc(w.o.OffAfter, func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		switch {
		case w.end != end:
		case behind:
			w.on.relay.Rest()
			w.carry(false)
			w.o.Log.Info("relay: off, but this host has no other way and looks for one about every minute")
		default:
			w.off()
		}
	})
	w.end = end
}

// off ends all of it. w.mu is held.
func (w *Ways) off() {
	if w.on != nil {
		w.on.relay.Learn(relay.List{}) // ends what is carried
		w.carry(false)
		w.on.cancel()
		w.on = nil
		w.o.Log.Info("relay: off")
	}
	if err := os.Remove(w.state()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		w.o.Log.Warn("relay: hosts known are not removed", "error", err)
	}
}

// carry opens or closes the port, and tells whether it is open. w.mu is held.
func (w *Ways) carry(open bool) bool {
	on := w.on
	if !open {
		if on.listen != nil {
			_ = on.listen.Close()
			on.listen = nil
		}
		return false
	}
	if on.listen != nil {
		return true
	}
	l, err := net.Listen("tcp", ":"+strconv.Itoa(w.o.Port)) //nolint:gosec // G102: other hosts are to reach it
	if err != nil {
		w.o.Log.Warn("relay: this host cannot carry others", "error", err)
		return false
	}
	on.listen = l
	go func() { _ = on.relay.Serve(l) }()
	return true
}

// start needs the identity of the agent. w.mu is held.
func (w *Ways) start() bool {
	c, err := newCertificate(w.o.Root)
	if err != nil {
		w.o.Log.Warn("relay: not started", "error", err)
		return false
	}
	tlsCfg, err := agent.OuterTLSConfig(w.o.TLSCAPEM)
	if err != nil {
		w.o.Log.Warn("relay: not started", "error", err)
		return false
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.on = &running{ctx: ctx, cancel: cancel, relay: relay.New(relay.Config{
		Name: c.name, Server: w.addr, Roots: c.roots, NameOf: nameOf, Certificate: c.get,
		State: w.state(), Log: w.o.Log, Dial: w.o.Dial, Rest: w.o.Rest,
		Heard: func(addr string) {
			if f := w.heard.Load(); f != nil {
				(*f)(addr)
			}
		},
		Probe: func(ctx context.Context, c net.Conn) (time.Duration, error) {
			cfg := tlsCfg.Clone()
			cfg.ServerName, _, _ = net.SplitHostPort(w.addr())
			begin := time.Now()
			err := tls.Client(c, cfg).HandshakeContext(ctx)
			return time.Since(begin), err
		},
		Enroll: func(ctx context.Context, sealed []byte) (int, []byte, error) {
			t := w.Transport(tlsCfg.Clone())
			defer t.CloseIdleConnections()
			return agent.PostEnroll(ctx, &http.Client{Transport: t}, "https://"+w.addr(), sealed)
		},
	})}
	go func(r *relay.Relay) {
		if err := r.Search(ctx, w.o.Port); err != nil && ctx.Err() == nil {
			w.o.Log.Warn("relay: no search of the local networks", "error", err)
		}
	}(w.on.relay)
	w.o.Log.Info("relay: on")
	return true
}

// nameOf is the agent id in a certificate of the project.
func nameOf(c *x509.Certificate) (string, error) {
	for _, u := range c.URIs {
		if u.Scheme == "platypus" && u.Host == "agent" && len(u.Path) > 1 {
			return u.Path[1:], nil
		}
	}
	return "", errors.New("relay: not the certificate of an agent")
}
