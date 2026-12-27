package relay

import (
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
)

// Link is the agent's link to the server.
type Link interface {
	Ping() (time.Duration, error) // a round trip, from end to end
	Received() int64              // bytes so far; any is a sign of life
	Idle() bool                   // no terminal, transfer or the like is open
	Done() <-chan struct{}        // closed when it ended
}

// Why Watch returned. The agent closes the link and dials again.
var (
	ErrEnded  = errors.New("relay: the link ended")
	ErrSilent = errors.New("relay: the server does not answer")
	ErrBetter = errors.New("relay: there is a better way")
)

// Left is the error of Watch: why, and what else is to be told of it.
type Left struct {
	Why   string    // one of link.Left…
	Alive time.Time // when the server was heard last
	// Was and Now are the old way and the better one, if there is a better one.
	Was, Now *Way
	err      error
}

func (l *Left) Error() string { return l.err.Error() }
func (l *Left) Unwrap() error { return l.err }

// left makes err a Left, unless the link only ended.
func (h *watcher) left(err error) error {
	switch {
	case errors.Is(err, ErrBetter):
		was := h.way
		was.RTT = h.last.median()
		h.r.measured(func(w *Way) { was.Load = w.Load })
		return &Left{Why: h.why, Alive: time.Now(), Was: &was, Now: h.now, err: err}
	case errors.Is(err, ErrSilent):
		return &Left{Why: link.LeftSilent, Alive: h.alive, err: err}
	}
	return err
}

const (
	beat     = 2 * time.Second // between questions to the server
	glance   = 250 * time.Millisecond
	leastSay = time.Second // an answer is not missed before
	mostSay  = 4 * time.Second
	silentAt = 10 * time.Second // the link is given up, whatever else there is
	proofAge = 3 * time.Second
	lookTime = 2 * time.Minute  // between looks for a better way
	needTime = 15 * time.Second // the same, for others that this way is too long for
	longHeld = time.Hour
	slowOnes = 3           // slow answers in a row until it looks for another way
	poor     = time.Second // a round trip that is slow, whatever was said of it
)

// watcher follows one link. Only its own goroutine uses it.
type watcher struct {
	r     *Relay
	way   Way
	link  Link
	begin time.Time

	rtt     time.Duration // smoothed, for what it decides
	last    lastRTTs      // for what it tells
	slowest time.Duration // of late, for how long an answer may take
	slow    int           // slow answers in a row

	asked time.Time // when the question without an answer was sent
	bytes int64
	alive time.Time // when bytes came last

	other   *Way // another way that reached the server, while this link is silent
	proven  time.Time
	enough  time.Duration // of silence, now that the server answers elsewhere
	proving bool
	found   chan *Way

	looking bool
	looked  time.Time
	saw     chan seen
	better  int    // looks in a row that found a better way
	now     *Way   // the one that it goes over to
	why     string // that is better
}

// Watch lets others use the way of the link while it is up, and returns when
// the link should end. w is what Dial returned with the connection of l.
func (r *Relay) Watch(ctx context.Context, w Way, l Link) error {
	begin := time.Now()
	rtt, err := firstPing(ctx, l)
	if err != nil {
		r.strike(w.next(), "no link through it")
		return (&watcher{alive: begin}).left(err)
	}
	w.RTT = rtt
	h := &watcher{r: r, way: w, link: l, begin: time.Now(), rtt: rtt, last: lastRTTs{rtt}, slowest: rtt, alive: time.Now(), found: make(chan *Way, 1), saw: make(chan seen, 1)}
	r.log.Info("relay: up", "path", w.Path, "rtt", rtt)
	r.up(w)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	err = h.run(ctx)
	r.log.Info("relay: down", "path", w.Path, "why", err)
	err = h.left(err)
	if errors.Is(err, ErrBetter) {
		// What is carried goes on by the old way, that works.
		r.leaveWay()
		return err
	}
	r.down()
	if ctx.Err() == nil && time.Since(h.begin) < longHeld {
		r.strike(w.next(), err.Error())
	}
	return err
}

func firstPing(ctx context.Context, l Link) (time.Duration, error) {
	got := make(chan time.Duration, 1)
	go func() {
		if rtt, err := l.Ping(); err == nil {
			got <- rtt
		}
	}()
	select {
	case rtt := <-got:
		return rtt, nil
	case <-ctx.Done():
		return 0, ctx.Err()
	case <-l.Done():
		return 0, ErrEnded
	case <-time.After(pipeTimeout):
		return 0, ErrSilent
	}
}

func (h *watcher) run(ctx context.Context) error {
	pongs := make(chan time.Duration, 1)
	first := lookTime
	if h.rtt >= poor { // the only offer when it began, perhaps
		first = beat
	}
	timer, look := time.NewTimer(beat), time.NewTimer(lookIn(first))
	defer timer.Stop()
	defer look.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-h.link.Done():
			return ErrEnded
		case rtt := <-pongs:
			h.answered(rtt)
			timer.Reset(beat)
			if h.slow == slowOnes { // and then with every other look
				look.Reset(0)
			}
		case w := <-h.found:
			h.reached(w)
		case <-timer.C:
			next, silent := h.tick(ctx, pongs)
			if silent {
				return ErrSilent
			}
			timer.Reset(next)
		case <-look.C:
			look.Reset(lookIn(lookTime))
			h.look(ctx)
		case <-h.r.needed:
			h.hurry(look)
		case s := <-h.saw:
			if h.change(s) {
				return ErrBetter
			}
		}
	}
}

// hurry looks at once, unless it just did: the neighbours that wait ask often.
func (h *watcher) hurry(look *time.Timer) {
	if time.Since(h.looked) > needTime {
		look.Reset(0)
	}
}

// tick asks the server, or looks how long it has not answered. It returns when
// to come back, and whether the link is given up.
func (h *watcher) tick(ctx context.Context, pongs chan<- time.Duration) (next time.Duration, silent bool) {
	if h.asked.IsZero() {
		h.ask(pongs)
		return h.patience(), false
	}
	return glance, h.silent(ctx)
}

func lookIn(d time.Duration) time.Duration { return d/2 + rand.N(d) } //nolint:gosec // G404: spreads load

func (h *watcher) ask(pongs chan<- time.Duration) {
	h.asked, h.bytes = time.Now(), h.link.Received()
	h.alive = h.asked
	go func() {
		if rtt, err := h.link.Ping(); err == nil {
			pongs <- rtt
		}
	}()
}

func (h *watcher) answered(rtt time.Duration) {
	h.asked, h.other = time.Time{}, nil
	h.r.setDoubt(false)
	h.rtt = (3*h.rtt + rtt) / 4
	h.last.add(rtt)
	h.slowest = max(rtt, h.slowest*9/10)
	if rtt > late(h.way.RTT) {
		h.slow++
	} else {
		h.slow = 0
	}
	if time.Since(h.begin) > longHeld {
		h.r.held(h.way.next())
	}
	h.r.measured(func(w *Way) { w.RTT = h.rtt })
}

// lastRTTs are the last three round trips. After as many slow ones a way may be
// left, when the smoothed time is still far below what the line took.
type lastRTTs []time.Duration

func (l *lastRTTs) add(rtt time.Duration) {
	*l = append(*l, rtt)
	*l = (*l)[max(0, len(*l)-slowOnes):]
}

// median is of two the shorter, as the server has it.
func (l lastRTTs) median() time.Duration {
	sorted := slices.Sorted(slices.Values(l))
	return sorted[(len(sorted)-1)/2]
}

// patience is how long an answer may take: more on a line that was slow of
// late, and more when it would end a terminal.
func (h *watcher) patience() time.Duration {
	p := max(leastSay, min(2*h.slowest+leastSay/2, mostSay))
	if !h.link.Idle() {
		p = min(2*p, mostSay)
	}
	return p
}

// reached notes that the server answered by w, or by no other way.
func (h *watcher) reached(w *Way) {
	h.proving = false
	if h.proven = time.Now(); w != nil && h.other == nil {
		h.enough = h.patienceAfterProof()
	}
	h.other = w
}

// patienceAfterProof is the silence that ends the link once the server answers
// by another way. If the line was only away, TCP sends again after about as
// long as the silence was: a terminal is worth that wait.
func (h *watcher) patienceAfterProof() time.Duration {
	if h.link.Idle() {
		return 2 * h.patience()
	}
	return max(2*h.patience(), 2*time.Since(h.alive))
}

// silent tells whether to give the link up. A silence alone says little: the
// server may be away, or the cable of this host. So it first looks whether the
// server answers by another way, and offers its own to nobody meanwhile.
func (h *watcher) silent(ctx context.Context) bool {
	if n := h.link.Received(); n != h.bytes {
		h.bytes, h.alive, h.other = n, time.Now(), nil
	}
	quiet, patience := time.Since(h.alive), h.patience()
	h.r.setDoubt(quiet >= patience)
	if quiet < patience {
		return false
	}
	if h.other != nil && time.Since(h.proven) < proofAge && quiet >= h.enough {
		h.r.choseNext(h.other)
		return true
	}
	if !h.proving && (h.other == nil || time.Since(h.proven) >= proofAge) && time.Since(h.proven) > leastSay {
		h.proving = true
		go func() {
			this := h.way.next()
			w, err := h.r.choose(ctx, func(next string) bool { return next == this })
			if err != nil {
				h.found <- nil
				return
			}
			h.found <- &w
		}()
	}
	return quiet >= silentAt
}

// look looks for a better way, unless the change would end something.
func (h *watcher) look(ctx context.Context) {
	if h.way.addr == "" || h.looking {
		return
	}
	h.looking, h.looked = true, time.Now()
	v := view{way: h.way, rtt: h.rtt, slow: h.slow >= slowOnes || h.rtt >= poor}
	h.r.measured(func(w *Way) { v.way.Load = w.Load })
	idle := h.link.Idle()
	go func() {
		follow := h.r.reload(ctx, &v)
		if !idle {
			h.saw <- seen{}
			return
		}
		h.saw <- h.r.look(ctx, v, follow)
	}()
}

// change tells whether to go over to what a look found.
func (h *watcher) change(s seen) bool {
	h.looking = false
	if s.twice == nil {
		h.better = 0
	} else if h.better++; h.better >= 2 {
		s.now = s.twice
	}
	if s.now == nil || !h.link.Idle() {
		return false
	}
	h.now, h.why = s.now, s.why
	h.r.choseNext(s.now)
	return true
}

// view is what a look for a better way needs of the watcher.
type view struct {
	way    Way
	rtt    time.Duration
	slow   bool
	behind int // connections that this host carries
}

func (v view) cost() time.Duration { return cost(v.rtt, v.way.Path) }

// alike is the cost of a way that is just about as good as the present one.
func (v view) alike() time.Duration { return cost(v.rtt*13/10, v.way.Path) + 2*hopCost }

// seen is what a look found: a way that is worth a change at once, or only one
// that is if the next look finds one too.
type seen struct {
	now, twice *Way
	why        string // one of link.Left…
}

// reload asks the next host how many its way carries now, for v and for those
// behind. It returns what that one offers if it has changed its own way: this
// link still goes by the old one.
func (r *Relay) reload(ctx context.Context, v *view) *offer {
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	o, err := r.ask(ctx, v.way.addr, 0)
	if err != nil {
		return nil
	}
	if !slices.Equal(o.Path, v.way.Path) {
		return &o
	}
	v.way.Load = o.Load
	v.rtt = max(v.rtt, o.RTT+o.took/3) // measured as the others are
	r.mu.Lock()
	defer r.mu.Unlock()
	v.behind = len(r.pipes)
	if r.now != nil {
		r.now.Load = o.Load
	}
	return nil
}

// look looks for a way worth a change, and proves it.
func (r *Relay) look(ctx context.Context, v view, follow *offer) seen {
	if w := r.proveDirect(ctx); w != nil {
		return seen{twice: w, why: link.LeftDirect}
	}
	// The next host left the old way for a reason.
	if follow != nil && r.usable(*follow) && follow.cost() <= v.alike() {
		if w, err := r.prove(ctx, follow.Way, pipeTimeout); err == nil && cost(w.RTT, w.Path) <= v.alike() {
			return seen{now: &w, why: link.LeftFollow}
		}
	}
	for _, o := range r.offers(ctx, askTimeout) {
		if o.next() == v.way.next() || !r.trusted(o.next()) {
			continue
		}
		if s := r.compare(ctx, v, o); s != (seen{}) {
			return s
		}
	}
	return seen{}
}

// compare proves o if it promises to be better than the present way.
func (r *Relay) compare(ctx context.Context, v view, o offer) seen {
	faster, shorter := o.cost() < v.cost()*7/10-hopCost, v.shorter(o)
	if !faster && !shorter && !v.freer(o, rand.IntN) { //nolint:gosec // G404: spreads load
		return seen{}
	}
	w, err := r.prove(ctx, o.Way, time.Second+4*o.cost())
	switch {
	case errors.Is(err, errBusy):
	case err != nil || w.RTT > late(o.cost()):
		r.strike(o.next(), "not as good as it said")
	case w.RTT < v.rtt && v.slow && faster:
		r.strike(v.way.next(), "it became slow")
		return seen{now: &w, why: link.LeftSlow}
	case cost(w.RTT, w.Path) > v.alike(): // its hosts and load are only a word, this is measured
	case shorter:
		return seen{twice: &w, why: link.LeftShorter}
	case !faster:
		if r.stillFreer(ctx, v, o) {
			return seen{now: &w, why: link.LeftLighter}
		}
	case cost(w.RTT, w.Path) < v.cost():
		return seen{twice: &w, why: link.LeftFaster}
	}
	return seen{}
}

// shorter tells whether o has fewer hosts that can fail. It may carry more:
// else a long way could be kept for good, and those behind it have none. Who is
// full says so, and freer spreads the hosts among ways of the same length.
func (v view) shorter(o offer) bool {
	return len(o.Path) < len(v.way.Path) && o.cost() <= v.alike()
}

// freer tells whether to leave a way that carries many for one with few that
// is about as good. Each host decides by chance, so that together about half
// the difference moves, and not all at once to the other side.
func (v view) freer(o offer, chance func(n int) int) bool {
	less := v.fewer(o)
	return less > 0 && chance(2*v.way.Load) < less
}

// fewer is how many fewer o carries, 0 if that or o is not worth a change.
// Those behind a host follow it, so one that carries many moves only if it is
// worth that.
func (v view) fewer(o offer) int {
	load := v.way.Load
	less := load - o.Load - v.behind
	if less <= max(2, load/5) || len(o.Path) > len(v.way.Path) || o.cost() > v.alike() {
		return 0
	}
	return less
}

// stillFreer asks on both ways how many they carry now. What was known of the
// present one may be minutes old: hosts went on leaving it when enough had, and
// then came back.
func (r *Relay) stillFreer(ctx context.Context, v view, o offer) bool {
	r.refresh(ctx, mostHops)
	r.measured(func(w *Way) { v.way.Load = w.Load })
	ctx, cancel := context.WithTimeout(ctx, pipeTimeout)
	defer cancel()
	now, err := r.askNow(ctx, o.addr, mostHops-1)
	return err == nil && slices.Equal(now.Path, o.Path) && v.fewer(offer{Way: now.Way, took: o.took}) > 0
}
