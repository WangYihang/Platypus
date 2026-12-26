package operations

import (
	"context"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
)

const (
	// laterMost is how much may wait. What comes then is done at once, and its
	// caller waits, so nothing is left out.
	laterMost = 1000
	// laterWithin is for one piece of work.
	laterWithin = 10 * time.Second
)

// Later does small work that an answer need not wait for, such as noting a
// sign-in, one after the other. An error is logged. A nil Later does it at once.
type Later struct {
	mu      sync.Mutex
	waiting []func() // the first is under way
}

// Do does the work after its caller goes on, also when ctx has ended by then.
func (l *Later) Do(ctx context.Context, what string, do func(context.Context) error) {
	work := func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), laterWithin)
		defer cancel()
		if err := log.Guard(what, func() error { return do(ctx) }); err != nil {
			log.L.WarnContext(ctx, "later.failed", "what", what, "error", err.Error())
		}
	}
	if l == nil || !l.queue(work) {
		work()
	}
}

func (l *Later) queue(work func()) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.waiting) >= laterMost {
		return false
	}
	l.waiting = append(l.waiting, work)
	if len(l.waiting) == 1 {
		go l.run(work)
	}
	return true
}

func (l *Later) run(work func()) {
	for work != nil {
		work()
		work = l.next()
	}
}

// next returns nil when nothing is left.
func (l *Later) next() func() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.waiting = l.waiting[1:]
	if len(l.waiting) == 0 {
		return nil
	}
	return l.waiting[0]
}

// Wait waits until nothing is left to do, or ctx ends: a server that stops
// calls it when no request is left.
func (l *Later) Wait(ctx context.Context) {
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for l.left() > 0 {
		select {
		case <-ctx.Done():
			log.L.WarnContext(ctx, "later.lost", "left", l.left())
			return
		case <-tick.C:
		}
	}
}

func (l *Later) left() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.waiting)
}
