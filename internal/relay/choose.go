package relay

import (
	"cmp"
	"context"
	"errors"
	"math/rand/v2"
	"net"
	"slices"
	"sync"
	"time"
)

const (
	hopCost     = 5 * time.Millisecond   // of a host between
	directFirst = time.Second            // how long the direct way is waited for
	directAgain = 10 * time.Minute       // and not at all if it failed within this
	moreOffers  = 300 * time.Millisecond // after the first one
)

// ErrNoWay: neither the server nor a neighbour with a way was reached.
var ErrNoWay = errors.New("relay: no way to the server")

// Dial connects to the server: by the way of the link while it is up, else by
// the best there is, which it proves first.
func (r *Relay) Dial(ctx context.Context) (net.Conn, Way, error) {
	r.mu.Lock()
	ready := r.now
	if ready == nil {
		ready, r.chosen = r.chosen, nil
	}
	r.mu.Unlock()
	if ready != nil {
		if c, w, err := r.open(ctx, *ready); err == nil {
			return c, w, nil
		}
	}
	w, err := r.choose(ctx, nil)
	if err != nil {
		return nil, Way{}, err
	}
	return r.open(ctx, w)
}

// open connects by w. The path returned is that of the connection, which may
// have changed since w was offered.
func (r *Relay) open(ctx context.Context, w Way) (net.Conn, Way, error) {
	c, path, err := r.pipe(ctx, w.addr, nil)
	w.Path = path
	return c, w, err
}

// Failed says that no link came of w, although Dial had proven it.
func (r *Relay) Failed(w Way) { r.strike(w.next(), "no link through it") }

// Wait returns when a neighbour has a way, or the server is there again, or
// ctx ends. After an outage ways spread at once and not at the next try.
func (r *Relay) Wait(ctx context.Context) {
	if r.resting() {
		<-ctx.Done()
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	asked := map[string]bool{}
	again := time.NewTicker(time.Second / 4)
	defer again.Stop()
	for {
		for _, addr := range r.known() { // a search may find more meanwhile
			if !asked[addr] && len(asked) < 2*mostAsked {
				asked[addr] = true
				go func() {
					if r.waitFor(ctx, addr) {
						cancel()
					}
				}()
			}
		}
		select {
		case <-again.C:
		case <-ctx.Done():
			return
		}
	}
}

// waitFor returns true when the neighbour at addr has a way for this host.
func (r *Relay) waitFor(ctx context.Context, addr string) bool {
	for ctx.Err() == nil {
		if o, err := r.ask(ctx, addr, holdTime); err == nil && r.usable(o) {
			return true
		}
		select { // it may start only now
		case <-time.After(time.Second/2 + rand.N(time.Second)): //nolint:gosec // G404: spreads load
		case <-ctx.Done():
		}
	}
	return false
}

// late is when a round trip that was promised to take rtt is a lie.
func late(rtt time.Duration) time.Duration { return 3*rtt + 200*time.Millisecond }

func (o offer) cost() time.Duration { return cost(o.RTT+o.took/3, o.Path) }

// cost is what ways are compared by, also the present one.
func cost(rtt time.Duration, path []string) time.Duration {
	return rtt + time.Duration(len(path))*hopCost
}

func (r *Relay) usable(o offer) bool {
	return len(o.Path) > 0 && len(o.Path) < mostHops && !slices.Contains(o.Path, r.cfg.Name)
}

// offers asks all neighbours at once and returns their ways, best first and
// those with a strike last. It waits for more after the first one.
func (r *Relay) offers(ctx context.Context, more time.Duration) []offer {
	if !r.mayAsk() {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	known := r.known()
	got := make(chan offer, len(known))
	for _, addr := range known {
		go func() {
			o, _ := r.ask(ctx, addr, 0)
			got <- o
		}()
	}
	var list []offer
	var enough <-chan time.Time
	for range known {
		select {
		case o := <-got:
			if r.usable(o) {
				list = append(list, o)
			}
			if len(list) == 1 && enough == nil {
				enough = time.After(more)
			}
			continue
		case <-enough:
		}
		break
	}
	r.sort(list)
	return list
}

// sort puts ways of about the same time in an order by chance, or all hosts
// would choose the same one.
func (r *Relay) sort(list []offer) {
	type key struct {
		bad  bool
		cost time.Duration
	}
	keys := map[string]key{}
	for _, o := range list {
		c := o.cost()
		keys[o.addr] = key{r.struck(o.next()), c + rand.N(c/4+2*time.Millisecond)} //nolint:gosec // G404: spreads load
	}
	slices.SortFunc(list, func(a, b offer) int {
		x, y := keys[a.addr], keys[b.addr]
		if x.bad != y.bad {
			if x.bad {
				return 1
			}
			return -1
		}
		return cmp.Compare(x.cost, y.cost)
	})
}

// prove connects by w to the server, and returns w with the time it took.
func (r *Relay) prove(ctx context.Context, w Way, most time.Duration) (Way, error) {
	ctx, cancel := context.WithTimeout(ctx, most)
	defer cancel()
	c, w, err := r.open(ctx, w)
	if err != nil {
		return w, err
	}
	defer func() { go c.Close() }() //nolint:errcheck // it was only a question
	defer context.AfterFunc(ctx, func() { _ = c.Close() })()
	w.RTT, err = r.cfg.Probe(ctx, c)
	return w, err
}

// choose returns a way that was proven: the direct one, or the first of the
// others that keeps what it promises, or else the fastest of the rest. It does
// not return one through a host that not wants.
func (r *Relay) choose(ctx context.Context, not func(next string) bool) (Way, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if not == nil {
		not = func(string) bool { return false }
	}
	direct := make(chan *Way, 1)
	if not("") {
		direct <- nil
	} else {
		go func() { direct <- r.proveDirect(ctx) }()
	}
	list := r.offers(ctx, moreOffers)
	list = slices.DeleteFunc(list, func(o offer) bool { return not(o.next()) })

	head := time.After(r.directHead())
	if len(list) == 0 {
		head = nil // nothing else to do
	}
	select {
	case w := <-direct:
		if w != nil {
			return *w, nil
		}
		direct <- nil
	case <-head:
	}
	w, rest := r.first(ctx, list)
	if w != nil {
		return *w, nil
	}
	if w := <-direct; w != nil {
		return *w, nil
	}
	return r.race(ctx, rest)
}

// first returns the first way of list that keeps what it promises, or else the
// fastest that works; nil if none does, and those that may only need more time.
func (r *Relay) first(ctx context.Context, list []offer) (spare *Way, rest []offer) {
	for _, o := range list {
		w, err := r.prove(ctx, o.Way, time.Second+4*o.cost())
		switch {
		case errors.Is(err, errBusy):
		case err != nil:
			rest = append(rest, o)
		case w.RTT <= late(o.cost()):
			return &w, nil
		default:
			r.strike(o.next(), "slower than it said")
			if spare == nil || w.RTT < spare.RTT {
				spare = &w
			}
		}
	}
	return spare, rest
}

// race gives those that failed in the time they had a last chance, all at once.
func (r *Relay) race(ctx context.Context, list []offer) (Way, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	won := make(chan Way, len(list))
	var wg sync.WaitGroup
	for _, o := range list {
		wg.Go(func() {
			w, err := r.prove(ctx, o.Way, pipeTimeout)
			if err == nil {
				won <- w
			} else if ctx.Err() == nil && !errors.Is(err, errBusy) {
				r.strike(o.next(), "no way through it: "+err.Error())
			}
		})
	}
	go func() { wg.Wait(); close(won) }()
	w, ok := <-won
	if !ok {
		return Way{}, errors.Join(ErrNoWay, ctx.Err())
	}
	return w, nil
}

func (r *Relay) proveDirect(ctx context.Context) *Way {
	w, err := r.prove(ctx, Way{}, pipeTimeout)
	if ctx.Err() != nil {
		return nil // not wanted any more, that says nothing
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		r.directDown = time.Now()
		return nil
	}
	r.directDown = time.Time{}
	return &w
}

func (r *Relay) directHead() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	if time.Since(r.directDown) < directAgain {
		return 0
	}
	return directFirst
}
