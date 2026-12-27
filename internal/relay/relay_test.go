package relay

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
)

// slow is set with the race detector, which makes hours of simulated time take
// a minute. The CI job "relay" runs those tests without it.
var slow bool

func skipSlow(t *testing.T) {
	if slow {
		t.Skip("takes long with the race detector")
	}
}

// fleet is the one of the design note: two gateways, and three networks one
// behind the other, a and b joined by two hosts each.
func fleet(w *world, each int) {
	w.add("g1", "0", "a").delay = 5 * time.Millisecond
	w.add("g2", "0", "a").delay = 5 * time.Millisecond
	for i, n := range []string{"a", "b", "c"} {
		for k := range each {
			nets := []string{n}
			if k < 2 && i < 2 {
				nets = append(nets, string(rune('a'+i+1)))
			}
			w.add(fmt.Sprint(n, k+1), nets...)
		}
	}
	for _, h := range w.hosts {
		if h.relay == nil {
			h.start()
		}
	}
}

// via counts the hosts whose way has name on it.
func via(w *world, name string) int {
	n := 0
	for h := range w.hosts {
		if slices.Contains(w.path(h), name) {
			n++
		}
	}
	return n
}

// in runs f in a world of its own, with a clock of its own.
func in(t *testing.T, f func(*testing.T, *world)) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		defer w.stop()
		f(t, w)
	})
}

func atMost(t *testing.T, what string, got, most time.Duration) {
	t.Helper()
	t.Logf("MEASURED %s: %s", what, got)
	if got > most {
		t.Errorf("%s: %s, want at most %s", what, got, most)
	}
}

func TestHeal(t *testing.T) {
	in(t, func(t *testing.T, w *world) {
		fleet(w, 3)
		atMost(t, "first start", w.settle(time.Minute), 10*time.Second)
		if p := w.path("c3"); len(p) != 3 {
			t.Fatalf("path of c3: %v, want three hosts", p)
		}

		w.hosts["g1"].kill()
		atMost(t, "a gateway killed", w.settle(time.Minute, "g1"), 4*time.Second)
		w.hosts["g1"].start()
		w.settle(time.Minute)

		gone := w.path("c3")[2]
		w.set(func() { w.hosts[gone].dead, w.left = true, nil })
		atMost(t, "a gateway without power", w.settle(time.Minute, gone), 7*time.Second)
		w.set(func() {
			if !slices.ContainsFunc(w.left, func(l Left) bool { return l.Why == link.LeftSilent }) {
				t.Errorf("nobody says that the server was silent: %+v", w.left)
			}
		})
		w.set(func() { w.hosts[gone].dead = false })
		w.settle(time.Minute)

		gone = w.path("c3")[2]
		w.set(func() { w.hosts[gone].cut["0"] = true })
		atMost(t, "a gateway without its cable to the server", w.settle(time.Minute), 9*time.Second)
		w.set(func() { w.hosts[gone].cut["0"] = false })
		w.settle(time.Minute)

		w.set(func() { w.away = true })
		time.Sleep(time.Minute)
		w.set(func() { w.away = false })
		atMost(t, "the server back after a minute", w.settle(time.Minute), 10*time.Second)
	})
}

// After a failure all are on the gateway that was left. They spread again, and
// those with a terminal open stay where they are.
func TestSpread(t *testing.T) {
	skipSlow(t)
	in(t, func(t *testing.T, w *world) {
		fleet(w, 5)
		w.settle(time.Minute)
		w.hosts["g1"].kill()
		w.settle(time.Minute, "g1")
		all := via(w, "g2")
		w.hosts["g1"].start()
		busy := []string{"a3", "b4", "c5"}
		ups := map[string]int{}
		for _, n := range busy {
			w.hosts[n].busy.Store(true)
			w.set(func() { ups[n] = w.ups[n] })
		}
		// Each host decides by chance, so there is no time that always holds.
		begin := time.Now()
		for via(w, "g1") < all/3 {
			time.Sleep(time.Minute)
			if time.Since(begin) > time.Hour {
				t.Fatalf("after an hour %d hosts through g1 and %d through g2, want them spread", via(w, "g1"), via(w, "g2"))
			}
		}
		took := time.Since(begin)
		time.Sleep(15 * time.Minute)
		t.Logf("MEASURED through g2 after the failure %d, a third left after %s, 15 minutes later %d and %d", all, took, via(w, "g1"), via(w, "g2"))
		for _, n := range busy {
			if w.ups[n] != ups[n] {
				t.Errorf("%s had a terminal open and lost it", n)
			}
		}
		// And then it is quiet: nobody goes to and fro.
		before := 0
		for _, n := range w.ups {
			before += n
		}
		time.Sleep(10 * time.Minute)
		after := 0
		for _, n := range w.ups {
			after += n
		}
		t.Logf("MEASURED changes of way in 10 quiet minutes, %d hosts: %d", len(w.hosts), after-before)
		if after-before > len(w.hosts) {
			t.Errorf("%d changes of way in 10 quiet minutes", after-before)
		}
	})
}

// A way that became slow is left after three answers, and the server is told
// how slow the line was, not the smoothed time.
func TestLeavesWithTheTimeOfTheLine(t *testing.T) {
	const usual, slow = 20 * time.Millisecond, 300 * time.Millisecond
	h := &watcher{r: New(Config{}), way: Way{RTT: usual}, begin: time.Now(), rtt: usual, last: lastRTTs{usual}}
	for range slowOnes {
		h.answered(slow)
	}
	if h.slow != slowOnes || h.rtt >= slow*2/3 {
		t.Errorf("%d slow answers, smoothed %s", h.slow, h.rtt)
	}
	h.now, h.why = &Way{}, link.LeftSlow
	var left *Left
	if !errors.As(h.left(ErrBetter), &left) || left.Was.RTT != slow {
		t.Errorf("left with %+v, want %s", left, slow)
	}
}
