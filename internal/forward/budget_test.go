package forward

import (
	"testing"
	"testing/synctest"
	"time"
)

// slack is two pieces on the slowest line of the tests.
const slack = 30 * time.Millisecond

// simulate sends pieces through b over a line of rate bytes a second for d
// and returns the longest queueing delay in its second half and the bytes
// that arrived.
func simulate(t *testing.T, b *budget, rate int, delay, d time.Duration) (queueing time.Duration, moved int) {
	t.Helper()
	const size = maxPiece + overhead
	start, end := time.Now(), time.Now().Add(d)
	free := start
	for time.Now().Before(end) {
		if err := b.take(size, nil); err != nil {
			t.Fatal(err)
		}
		sent := time.Now()
		if free.Before(sent) {
			free = sent
		}
		if sent.Sub(start) > d/2 {
			queueing = max(queueing, free.Sub(sent))
		}
		free = free.Add(size * time.Second / time.Duration(rate))
		moved += size
		time.AfterFunc(free.Add(delay).Sub(sent), func() { b.arrived(size, sent, time.Now()) })
	}
	time.Sleep(time.Minute) // everything arrives
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.used != 0 {
		t.Errorf("%d bytes are never given back", b.used)
	}
	return queueing, moved
}

// Whatever the line: it is used well, and what waits in it stays short.
func TestBudget_FollowsTheLine(t *testing.T) {
	for _, c := range []struct {
		mbit  int
		delay time.Duration
	}{{10, 40 * time.Millisecond}, {100, 40 * time.Millisecond}, {100, 200 * time.Millisecond}, {10, 300 * time.Millisecond}, {500, 5 * time.Millisecond}} {
		synctest.Test(t, func(t *testing.T) {
			rate := c.mbit * 1e6 / 8
			const d = 100 * time.Second // three measurements of the shortest trip
			queueing, moved := simulate(t, newBudget(), rate, c.delay, d)
			if queueing > maxQueueing+slack {
				t.Errorf("%d Mbit/s, %v: %v of waiting", c.mbit, c.delay, queueing)
			}
			if used := float64(moved) / (float64(rate) * d.Seconds()); used < 0.9 {
				t.Errorf("%d Mbit/s, %v: %.0f %% of the line used", c.mbit, c.delay, used*100)
			}
		})
	}
}

// A line that becomes slower or longer is noticed.
func TestBudget_LineChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBudget()
		simulate(t, b, 100e6/8, 40*time.Millisecond, 20*time.Second)
		if queueing, _ := simulate(t, b, 10e6/8, 40*time.Millisecond, 20*time.Second); queueing > maxQueueing+slack {
			t.Errorf("slower: %v of waiting", queueing)
		}
		_, moved := simulate(t, b, 10e6/8, 300*time.Millisecond, 200*time.Second)
		if used := float64(moved) / (10e6 / 8 * 200); used < 0.75 {
			t.Errorf("longer: %.0f %% of the line used", used*100)
		}
	})
}

// Who gives up while waiting leaves nothing behind, and the next one goes.
func TestBudget_GiveUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBudget()
		_ = b.take(firstWindow, nil)
		gone := make(chan struct{})
		first, second := make(chan error, 1), make(chan error, 1)
		go func() { first <- b.take(maxPiece, gone) }()
		synctest.Wait()
		go func() { second <- b.take(maxPiece, nil) }()
		synctest.Wait()
		close(gone)
		if err := <-first; err == nil {
			t.Error("the closed connection was let through")
		}
		b.drop(firstWindow)
		if err := <-second; err != nil {
			t.Error(err)
		}
		b.drop(maxPiece)
		if b.used != 0 || len(b.waiting) != 0 {
			t.Errorf("used %d, waiting %d", b.used, len(b.waiting))
		}
	})
}

// The same when its turn comes at the moment it gives up.
func TestBudget_GiveUpWhenGranted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBudget()
		for range 100 {
			_ = b.take(firstWindow, nil)
			gone := make(chan struct{})
			got := make(chan error, 1)
			go func() { got <- b.take(maxPiece, gone) }()
			synctest.Wait()
			b.mu.Lock()
			close(gone)
			b.used = 0
			b.wake()
			b.mu.Unlock()
			if <-got == nil {
				b.drop(maxPiece)
			}
			if b.used != 0 {
				t.Fatalf("%d bytes are never given back", b.used)
			}
		}
	})
}
