// Package relay lets a host reach the server through other hosts of its
// project, and carries their connections in turn. See docs/design/mesh.md.
//
// All rests on one rule: a host offers a way only while its own link to the
// server is up. The link is authenticated from end to end, so "up" is proof.
// Nobody passes on what others said.
package relay

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"log/slog"
	"math/big"
	"net"
	"sync"
	"time"
)

// Limits and times. Those of a protocol are the same on every host.
const (
	mostHops    = 8
	mostAsked   = 16  // neighbours asked at once
	mostCarried = 512 // connections of others
	mostOfOne   = 128 // of these, by one neighbour, with all behind it
	mostWaiting = 256 // connections that have not said what they want, or wait
	mostFrom    = 32  // of these, from one address
	mostWaitOne = 8   // questions one neighbour may have open

	requestMost    = 4 << 10
	requestTimeout = 10 * time.Second
	askTimeout     = 2 * time.Second
	holdTime       = 20 * time.Second // a question may wait so long for a way
	pipeTimeout    = 8 * time.Second
	restTime       = time.Minute
	silentMost     = 5 * time.Minute // of what is carried; a link asks every 2 s
)

// Config is what a Relay needs from its agent.
type Config struct {
	Name   string        // of this host, as in its certificate
	Server func() string // host:port, the only address anything is carried to
	// Heard, when set, is told the address by which a neighbour with a way
	// reached the server, if it is another. It is only that host's word.
	Heard func(server string)

	// Certificate is the present one of this host, issued by its project.
	Certificate func() (*tls.Certificate, error)
	Roots       *x509.CertPool // the project's CA
	NameOf      func(*x509.Certificate) (string, error)

	// Probe proves that the server is at the other end of a connection, which
	// it may use up, and returns the time of a round trip.
	Probe func(context.Context, net.Conn) (time.Duration, error)

	// Enroll passes the sealed request of a new host with a join key to the
	// server, and returns its answer. nil: no such host is answered.
	Enroll func(ctx context.Context, sealed []byte) (status int, body []byte, err error)

	State string // file for the hosts known; "" keeps none
	Log   *slog.Logger
	Dial  func(ctx context.Context, addr string) (net.Conn, error) // nil is TCP

	Rest time.Duration // between questions after Rest; 0 is restTime
}

// Way is a way to the server.
type Way struct {
	Path []string      `json:"path"` // hosts on it, the next one first
	RTT  time.Duration `json:"rtt"`  // to the server
	Load int           `json:"load"` // connections carried by the busiest host on it
	// Server is the address by which the host that offers this reached the
	// server, "" from hosts older than this.
	Server string `json:"server,omitempty"`

	addr string // of the next host, "" is the server itself
}

// pipe is a connection carried for the neighbour who, to the host next.
type pipe struct {
	who, next string
	via       []string // all it passed, the last one is who
	cert      *big.Int // serial of who's certificate, nil for a guest
}

// next is the name of the next host, "" is the server itself.
func (w Way) next() string {
	if len(w.Path) == 0 {
		return ""
	}
	return w.Path[0]
}

// Relay finds ways for one host. It is safe for concurrent use.
type Relay struct {
	cfg  Config
	log  *slog.Logger
	dial func(ctx context.Context, addr string) (net.Conn, error)

	mu         sync.Mutex
	now        *Way                 // nil while the link is down
	doubt      bool                 // the link is silent: offer nothing
	news       chan struct{}        // closed when a way can be offered again
	needed     chan struct{}        // who has no way asked, and this one is too long for them
	chosen     *Way                 // proven, for the next Dial
	directDown time.Time            // when the server was last not reached directly
	peers      map[string]*peer     // by address
	strikes    map[string]*mark     // by name
	revoked    map[string]bool      // names
	certs      map[int64]bool       // revoked too
	tickets    map[string]time.Time // of new hosts, by hash: good until then
	doors      []door               // of join keys
	carry      bool
	list       List               // the last one taken
	askAgain   time.Time          // while resting
	pipes      map[io.Closer]pipe // carried
	load       map[string]int     // carried, by neighbour
	waiting    map[string]int     // questions open, by neighbour

	joins *joins
}

// Port is where hosts carry others.
const Port = searchPort

// New returns a Relay that knows the hosts of its state file.
func New(cfg Config) *Relay {
	if cfg.Rest == 0 {
		cfg.Rest = restTime
	}
	r := &Relay{
		cfg: cfg, log: cfg.Log, dial: cfg.Dial,
		news: make(chan struct{}), needed: make(chan struct{}, 1), peers: map[string]*peer{}, strikes: map[string]*mark{},
		pipes: map[io.Closer]pipe{}, load: map[string]int{}, waiting: map[string]int{},
		joins: newJoins(),
	}
	if r.log == nil {
		r.log = slog.New(slog.DiscardHandler)
	}
	if r.dial == nil {
		d := net.Dialer{Timeout: askTimeout}
		r.dial = func(ctx context.Context, addr string) (net.Conn, error) { return d.DialContext(ctx, "tcp", addr) }
	}
	r.load0()
	return r
}

// offered is the way that others may use, nil if there is none; it waits for
// one until ctx ends.
func (r *Relay) offered(ctx context.Context) *Way {
	for {
		r.mu.Lock()
		w, news := r.now, r.news
		if w != nil {
			c := *w
			c.Load = max(c.Load, len(r.pipes))
			w = &c
		}
		if r.doubt || !r.carry {
			w = nil
		}
		r.mu.Unlock()
		if w != nil {
			return w
		}
		select {
		case <-news:
		case <-ctx.Done():
			return nil
		}
	}
}

// up says that the link goes by w. Others may use it from now on.
func (r *Relay) up(w Way) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.now, r.doubt = &w, false
	r.tell()
}

// tell wakes those that wait for a way. r.mu is held.
func (r *Relay) tell() {
	close(r.news)
	r.news = make(chan struct{})
}

// leaveWay is for a change to a better way: nothing is offered until the new
// link is up, but what is carried goes on by the old way, which works.
func (r *Relay) leaveWay() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.now = nil
}

func (r *Relay) choseNext(w *Way) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.chosen = w
}

// measured keeps what is told to others about the way up to date.
func (r *Relay) measured(change func(*Way)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.now != nil {
		change(r.now)
	}
}

// down ends all that is carried by the way of the link, so that those behind
// know at once.
func (r *Relay) down() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.now == nil {
		return
	}
	next := r.now.next()
	r.now = nil
	r.cut(func(p pipe) bool { return p.next == next })
}

// cut ends what is carried and meant by which. r.mu is held.
func (r *Relay) cut(which func(pipe) bool) {
	for c, p := range r.pipes {
		if which(p) {
			go func() { _ = c.Close() }() // closing TLS may wait for the other end
		}
	}
}

func (r *Relay) setDoubt(doubt bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.doubt = doubt
	if !doubt {
		r.tell()
	}
}
