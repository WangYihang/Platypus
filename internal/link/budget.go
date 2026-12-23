package link

import (
	"sync"
	"time"
)

const (
	// maxQueueing is the delay that the streams of a link may add to each
	// other, above all to a terminal. 50 ms more is hardly felt while
	// typing, and it is enough to keep a line busy.
	maxQueueing = 50 * time.Millisecond

	firstWindow = 256 << 10 // the window of one stream without a budget
	minWindow   = 2 * (pieceSize + overhead)
	maxWindow   = 16 << 20

	// lowLife is how long the shortest time counts. Then the queue is
	// emptied for a moment to measure it again: the route may have changed.
	lowLife = 30 * time.Second
	// samples of arrivals make one decision.
	samples = 4
	// offFor is how long the budget is not used after the peer did not tell
	// of an arrival.
	offFor = 30 * time.Second
)

// budget is how many bytes the streams of one link may have under way in one
// direction. They all wait in one queue, so what one sends ahead delays the
// others. The budget follows the line: it grows while the
// queue is shorter than maxQueueing, and shrinks when it is longer.
type budget struct {
	mu      sync.Mutex
	window  int
	used    int
	waiting []*waiter // in order, so that each stream gets its turn

	base    time.Duration // the shortest round trip, 0: unknown
	low     time.Duration // the shortest way there, see arrival
	lowAt   time.Time
	restore int // the window after the measurement of low, 0: none runs

	// Of the round, which starts one trip after the window last changed.
	since   time.Time
	short   arrival // the shortest times
	seen    int
	limited bool // someone had to wait

	off time.Time // until then nothing is held back
}

// arrival tells how long a piece took.
type arrival struct {
	trip time.Duration // until its arrival was known here
	// way is the time there alone, by the clocks of both sides. These differ
	// by some fixed amount, so only differences mean something: what is more
	// than the shortest is waiting. A trip would not do for that. It also
	// holds the waiting on the way back, which the other side's data causes
	// and less data from here does not change.
	way time.Duration
}

type waiter struct {
	n     int
	ready chan struct{}
}

func newBudget() *budget { return &budget{window: firstWindow} }

func (b *budget) fits(n int) bool {
	return b.used == 0 || b.used+n <= b.window || time.Now().Before(b.off)
}

// take waits until n more bytes may go. It always ends: what is under way
// arrives, or is given up. counted is false while the budget is off, then
// nothing is to be given back.
func (b *budget) take(n int) (counted bool) {
	b.mu.Lock()
	if time.Now().Before(b.off) {
		b.mu.Unlock()
		return false
	}
	if len(b.waiting) == 0 && b.fits(n) {
		if start := time.Now().Add(b.base); b.used == 0 && b.since.Before(start) {
			b.since = start // the first of a burst find no queue
		}
		b.used += n
		b.mu.Unlock()
		return true
	}
	b.limited = true
	w := &waiter{n: n, ready: make(chan struct{})}
	b.waiting = append(b.waiting, w)
	b.mu.Unlock()
	<-w.ready
	return true
}

// wake lets those go who fit now.
func (b *budget) wake() {
	for len(b.waiting) > 0 && b.fits(b.waiting[0].n) {
		b.used += b.waiting[0].n
		close(b.waiting[0].ready)
		b.waiting = b.waiting[1:]
	}
}

// isOff reports whether nothing is held back for now.
func (b *budget) isOff() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return time.Now().Before(b.off)
}

// unanswered turns the budget off for a while: without answers it would stop
// everything.
func (b *budget) unanswered() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.off = time.Now().Add(offFor)
	b.wake()
}

// drop gives back n bytes that were not sent or whose arrival is unknown.
func (b *budget) drop(n int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.used -= n
	b.wake()
}

// arrived gives back n bytes that were sent at sent and arrived.
func (b *budget) arrived(n int, sent time.Time, a arrival) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.used -= n
	b.learn(sent, a)
	b.wake()
}

// learn adjusts the window, about once in two round trips.
func (b *budget) learn(sent time.Time, a arrival) {
	now := sent.Add(a.trip)
	a.trip = max(a.trip, time.Microsecond)
	if b.base == 0 {
		b.since, b.base = now, a.trip
		b.low, b.lowAt = a.way, now
	}
	b.base = min(b.base, a.trip)
	if a.way <= b.low {
		b.low, b.lowAt = a.way, now
	}
	if sent.Before(b.since) {
		return // it does not tell of the present window
	}
	if b.seen == 0 {
		b.short = a
	}
	b.short = arrival{min(b.short.trip, a.trip), min(b.short.way, a.way)}
	if b.seen++; b.seen < samples {
		return
	}
	switch {
	case b.restore > 0:
		b.base, b.low, b.lowAt = b.short.trip, b.short.way, now
		b.window, b.restore = b.restore, 0
	case now.Sub(b.lowAt) > lowLife:
		// What the line itself holds, without a queue, and a bit less.
		b.restore = clampWindow(float64(b.window) * b.factor(0))
		b.window = clampWindow(float64(b.restore) * 3 / 4)
	case b.short.way > b.low+maxQueueing || b.limited:
		b.window = clampWindow(float64(b.window) * min(max(b.factor(maxQueueing), 0.5), 2))
	}
	// What is sent now does not wait yet for what the new window lets go.
	b.since, b.seen, b.limited = now.Add(b.short.trip), 0, false
}

// factor is by how much the window would have to change to make the queue as
// long as queueing.
func (b *budget) factor(queueing time.Duration) float64 {
	waits := b.short.way - b.low
	return float64(b.short.trip-waits+queueing) / float64(b.short.trip)
}

func clampWindow(window float64) int {
	return int(min(max(window, minWindow), maxWindow))
}
