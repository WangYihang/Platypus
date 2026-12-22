package forward

import (
	"errors"
	"slices"
	"sync"
	"time"
)

const (
	// maxQueueing is the delay that the forwarded connections of a link may
	// add to everything else on it, a terminal above all. 50 ms more is
	// hardly felt while typing, and it is enough to keep a line busy.
	maxQueueing = 50 * time.Millisecond

	firstWindow = 128 << 10
	minWindow   = 2 * (maxPiece + overhead)
	maxWindow   = 16 << 20

	// baseLife is how long the shortest round trip counts. Then the queue
	// is emptied for a moment to measure it again: the route may have
	// changed.
	baseLife = 30 * time.Second
	// samples of round trips make one decision.
	samples = 4
)

var errClosed = errors.New("the connection is closed")

// budget is how many bytes the connections of one link may have under way
// in one direction. All streams of a link wait in one queue, so what these
// send ahead delays the others. The budget follows the line: it grows while
// the round trip stays within maxQueueing of the shortest one, and shrinks
// when it does not.
type budget struct {
	mu      sync.Mutex
	window  int
	used    int
	waiting []*waiter // in order, so that each connection gets its turn

	base    time.Duration // the shortest round trip, 0: unknown
	baseAt  time.Time
	restore int // the window after the measurement of base, 0: none runs

	// Of the round, which starts one trip after the window last changed.
	since   time.Time
	short   time.Duration // the shortest round trip
	seen    int
	limited bool // someone had to wait
}

type waiter struct {
	n     int
	ready chan struct{}
}

func newBudget() *budget { return &budget{window: firstWindow} }

func (b *budget) fits(n int) bool { return b.used == 0 || b.used+n <= b.window }

// take waits until n more bytes may go, or done is closed.
func (b *budget) take(n int, done <-chan struct{}) error {
	b.mu.Lock()
	if len(b.waiting) == 0 && b.fits(n) {
		if start := time.Now().Add(b.base); b.used == 0 && b.since.Before(start) {
			b.since = start // the first of a burst find no queue
		}
		b.used += n
		b.mu.Unlock()
		return nil
	}
	b.limited = true
	w := &waiter{n: n, ready: make(chan struct{})}
	b.waiting = append(b.waiting, w)
	b.mu.Unlock()
	select {
	case <-w.ready:
		return nil
	case <-done:
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if i := slices.Index(b.waiting, w); i >= 0 {
		b.waiting = slices.Delete(b.waiting, i, i+1)
	} else {
		b.used -= n // it was granted meanwhile
	}
	b.wake()
	return errClosed
}

// wake lets those go who fit now.
func (b *budget) wake() {
	for len(b.waiting) > 0 && b.fits(b.waiting[0].n) {
		b.used += b.waiting[0].n
		close(b.waiting[0].ready)
		b.waiting = b.waiting[1:]
	}
}

// drop gives back n bytes whose arrival nobody will confirm.
func (b *budget) drop(n int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.used -= n
	b.wake()
}

// arrived gives back n bytes that were sent at sent and arrived.
func (b *budget) arrived(n int, sent, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.used -= n
	b.learn(sent, now)
	b.wake()
}

// learn adjusts the window, about once in two round trips.
func (b *budget) learn(sent, now time.Time) {
	trip := max(now.Sub(sent), time.Microsecond)
	if b.base == 0 {
		b.since = now
	}
	if b.base == 0 || trip <= b.base {
		b.base, b.baseAt = trip, now
	}
	if sent.Before(b.since) {
		return // it does not tell of the present window
	}
	if b.seen == 0 || trip < b.short {
		b.short = trip
	}
	if b.seen++; b.seen < samples {
		return
	}
	switch {
	case b.restore > 0:
		b.base, b.baseAt = b.short, now
		b.window, b.restore = b.restore, 0
	case now.Sub(b.baseAt) > baseLife:
		// What the line itself holds, without a queue, and a bit less.
		b.restore = clampWindow(float64(b.window) * float64(b.base) / float64(b.short))
		b.window = clampWindow(float64(b.restore) * 3 / 4)
	case b.short > b.base+maxQueueing || b.limited:
		b.window = b.follow()
	}
	// What is sent now does not wait yet for what the new window lets go.
	b.since, b.seen, b.limited = now.Add(b.short), 0, false
}

// follow is the window that would bring the round trip to base plus
// maxQueueing, at most twice or half the present one.
func (b *budget) follow() int {
	factor := float64(b.base+maxQueueing) / float64(b.short)
	return clampWindow(float64(b.window) * min(max(factor, 0.5), 2))
}

func clampWindow(window float64) int {
	return min(max(int(window), minWindow), maxWindow)
}
