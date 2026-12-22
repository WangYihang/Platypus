package operations

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// After a restart all agents connect at once: no more than the limit are
// worked on, and none is left out.
func TestTurnsLimitAndServeAll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := make(turns, 3)
		var running, most, done atomic.Int64
		var wg sync.WaitGroup
		for range 100 {
			wg.Go(func() {
				q.take(t.Context(), func() {
					if n := running.Add(1); n > most.Load() {
						most.Store(n)
					}
					time.Sleep(time.Second)
					running.Add(-1)
					done.Add(1)
				})
			})
		}
		wg.Wait()
		if done.Load() != 100 || most.Load() != 3 {
			t.Errorf("%d done, at most %d at once; want 100 and 3", done.Load(), most.Load())
		}
	})
}

// A link that ends while it waits gives up its place.
func TestTurnsLeaveWithTheLink(t *testing.T) {
	q := make(turns, 1)
	q <- struct{}{}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if q.take(ctx, func() { t.Error("ran without a link") }) {
		t.Error("take reported a turn")
	}
	<-q
	if q.take(ctx, func() { t.Error("ran without a link") }) {
		t.Error("take reported a turn after the link had ended")
	}
}

// A host that does not answer keeps its step going, not its turn.
func TestTurnsPassHostsThatHang(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := make(turns, 1)
		start := time.Now()
		go q.take(t.Context(), func() { time.Sleep(5 * time.Minute) })
		synctest.Wait()
		for range 2 {
			if !q.take(t.Context(), func() {}) {
				t.Fatal("no turn")
			}
		}
		if waited := time.Since(start); waited != turnMost {
			t.Errorf("the next hosts waited %v, want %v", waited, turnMost)
		}
		time.Sleep(5 * time.Minute) // the slow step ends and gives back nothing
		if len(q) != 0 {
			t.Errorf("%d turns taken at the end", len(q))
		}
	})
}
