package link

import (
	"testing"
	"testing/synctest"
	"time"
)

// slack is two pieces on the slowest line of the tests.
const slack = 30 * time.Millisecond

// simulate sends pieces through b over a line of rate bytes a second for d,
// on whose way back they wait for back, and returns the longest queueing delay in its second half and the bytes
// that arrived.
func simulate(t *testing.T, b *budget, rate int, delay, back, d time.Duration) (queueing time.Duration, moved int64) {
	t.Helper()
	const size = pieceSize + overhead
	start, end := time.Now(), time.Now().Add(d)
	free := start
	for time.Now().Before(end) {
		b.take(size)
		sent := time.Now()
		if free.Before(sent) {
			free = sent
		}
		if sent.Sub(start) > d/2 {
			queueing = max(queueing, free.Sub(sent))
		}
		free = free.Add(size * time.Second / time.Duration(rate))
		moved += size
		way := free.Add(delay).Sub(sent)
		time.AfterFunc(way+back, func() {
			b.arrived(size, sent, arrival{trip: time.Since(sent), way: way - time.Hour}) // another clock
		})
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
			queueing, moved := simulate(t, newBudget(), rate, c.delay, 0, d)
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
		simulate(t, b, 100e6/8, 40*time.Millisecond, 0, 20*time.Second)
		if queueing, _ := simulate(t, b, 10e6/8, 40*time.Millisecond, 0, 20*time.Second); queueing > maxQueueing+slack {
			t.Errorf("slower: %v of waiting", queueing)
		}
		_, moved := simulate(t, b, 10e6/8, 300*time.Millisecond, 0, 200*time.Second)
		if used := float64(moved) / (10e6 / 8 * 200); used < 0.75 {
			t.Errorf("longer: %.0f %% of the line used", used*100)
		}
	})
}

// What waits on the way back belongs to the other side: it does not make this
// one slower.
func TestBudget_OtherDirection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBudget()
		simulate(t, b, 10e6/8, 40*time.Millisecond, 0, 10*time.Second)
		queueing, moved := simulate(t, b, 10e6/8, 40*time.Millisecond, maxQueueing, 60*time.Second)
		if queueing > maxQueueing+slack {
			t.Errorf("%v of waiting", queueing)
		}
		if used := float64(moved) / (10e6 / 8 * 60); used < 0.9 {
			t.Errorf("%.0f %% of the line used", used*100)
		}
	})
}
