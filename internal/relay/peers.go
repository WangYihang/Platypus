package relay

import (
	"encoding/json"
	"math/big"
	"math/rand/v2"
	"net"
	"os"
	"time"
)

// Host is a host of the project, as the server knows it.
type Host struct {
	Name  string   `json:"name"`
	Addrs []string `json:"addrs"` // host:port of its relay
}

// List is what the server says about the project.
type List struct {
	Hosts   []Host   `json:"hosts"`
	Revoked []string `json:"revoked"` // names whose certificates are not to be taken
	Carry   bool     `json:"carry"`   // this host carries others
	// Certs are serials of revoked certificates of hosts that have another one.
	Certs []int64 `json:"certs"`
	// Tickets let new hosts in. They are not kept: the link tells them again.
	Tickets []Ticket `json:"-"`
	// Doors are for new hosts with a join key, and not kept either.
	Doors []Door `json:"-"`
	// Resting is set by Rest, and kept over a restart.
	Resting bool `json:"resting,omitempty"`
}

type peer struct {
	name   string // "" until it is known
	listed bool   // by the server or the install command, not found by a search
	seen   time.Time
	asked  time.Time
	hops   int  // on its way when it last had one, mostHops before; 0 if it never answered
	failed bool // the last question brought no way
}

// A mark is what a neighbour has against it.
type mark struct {
	strikes int
	until   time.Time // asked last before
	again   time.Time // no working way is left for it before
}

const (
	strikeFirst = 10 * time.Second // doubles with each
	strikeMost  = time.Hour
)

// Learn takes the list of the server, and keeps it for the next start.
func (r *Relay) Learn(l List) {
	r.take(l)
	if r.cfg.State == "" {
		return
	}
	b, err := json.Marshal(l)
	if err == nil {
		tmp := r.cfg.State + ".new"
		if err = os.WriteFile(tmp, b, 0o600); err == nil {
			err = os.Rename(tmp, r.cfg.State)
		}
	}
	if err != nil {
		r.log.Warn("relay: hosts not kept", "error", err)
	}
}

// Rest is for a host that has no other way when all is switched off. It carries
// nobody any more, and keeps the hosts known for itself, but asks them seldom:
// they are off too. The next list ends it.
func (r *Relay) Rest() {
	r.mu.Lock()
	l := r.list
	r.askAgain = time.Now().Add(r.rest())
	r.mu.Unlock()
	l.Carry, l.Tickets, l.Doors, l.Resting = false, nil, nil, true
	r.Learn(l)
}

// rest is the time between two rounds of questions while resting. The next
// attempt to connect after it asks, so it is up to 20 s more.
func (r *Relay) rest() time.Duration {
	return r.cfg.Rest/2 + rand.N(r.cfg.Rest/2) //nolint:gosec // G404: spreads load
}

func (r *Relay) resting() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.list.Resting
}

// mayAsk tells whether the neighbours may be asked now, and counts it as done.
func (r *Relay) mayAsk() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.list.Resting {
		return true
	}
	if time.Now().Before(r.askAgain) {
		return false
	}
	r.askAgain = time.Now().Add(r.rest())
	return true
}

func (r *Relay) load0() {
	b, err := os.ReadFile(r.cfg.State)
	if err != nil {
		return
	}
	var l List
	if err := json.Unmarshal(b, &l); err != nil {
		r.log.Warn("relay: hosts kept are not readable", "error", err)
		return
	}
	r.take(l)
}

func (r *Relay) take(l List) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.list = l
	r.revoked = map[string]bool{}
	for _, n := range l.Revoked {
		r.revoked[n] = true
	}
	r.certs = map[int64]bool{}
	for _, c := range l.Certs {
		r.certs[c] = true
	}
	r.takeTickets(l.Tickets)
	r.takeDoors(l.Doors)
	// The list is the truth: who is not on it any more is forgotten.
	old := r.peers
	r.peers = map[string]*peer{}
	for _, h := range l.Hosts {
		if h.Name == r.cfg.Name || r.revoked[h.Name] {
			continue
		}
		for _, a := range h.Addrs {
			p := &peer{name: h.Name, listed: true}
			if o := old[a]; o != nil {
				p.seen, p.asked, p.hops, p.failed = o.seen, o.asked, o.hops, o.failed
			}
			r.peers[a] = p
		}
	}
	r.cut(func(p pipe) bool { return !l.Carry || r.barred(p.who, p.cert) || r.revoked[p.next] })
	if r.carry = l.Carry; r.carry {
		r.tell()
	}
}

// Add makes an address known that did not come from the server.
func (r *Relay) Add(addr string) {
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.peers[addr] == nil && len(r.peers) < 10_000 {
		r.peers[addr] = &peer{}
	}
}

// strike notes that a way through name failed. Only what this host saw itself
// counts. It costs an honest neighbour little: some seconds of being last.
func (r *Relay) strike(name, why string) {
	if name == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.strikes[name]
	if m == nil {
		m = &mark{}
		r.strikes[name] = m
	}
	d := min(strikeMost, strikeFirst<<min(m.strikes, 10))
	m.strikes++
	m.until, m.again = time.Now().Add(d), time.Now().Add(10*d)
	r.log.Info("relay: strike", "host", name, "for", d, "why", why)
}

// struck tells whether name is asked last at the moment.
func (r *Relay) struck(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.strikes[name]
	return m != nil && time.Now().Before(m.until)
}

// trusted tells whether a way that works may be left for one through name. A
// gateway that was restarted is again after two minutes, and is asked about then
// (see again), or all would stay on the other one; who fails again and again
// gets there ever more seldom.
func (r *Relay) trusted(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.strikes[name]
	return m == nil || time.Now().After(m.again)
}

// held forgets the strikes of name: a way through it was good for long.
func (r *Relay) held(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.strikes, name)
}

func (r *Relay) isRevoked(name string, cert *big.Int) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.barred(name, cert)
}

// barred is isRevoked with r.mu held.
func (r *Relay) barred(name string, cert *big.Int) bool {
	return r.revoked[name] || cert != nil && cert.IsInt64() && r.certs[cert.Int64()]
}
