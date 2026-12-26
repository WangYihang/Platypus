package relay

import (
	"fmt"
	"testing"
	"time"
)

// deep has networks n1 to n4 one behind the other, joined by two hosts each,
// and two gateways in n1. While these are off, all go by 6 hosts of other sites
// that end in n4, and those that are more than 2 networks from there have none.
func deep(w *world, each int, delay time.Duration) {
	for i := range 6 {
		w.add(fmt.Sprint("side", i), fmt.Sprint("s", i), fmt.Sprint("s", i+1))
	}
	w.hosts["side0"].nets[0], w.hosts["side5"].nets[1] = "0", "n4"
	w.hosts["side0"].delay = delay
	for n := 1; n <= 4; n++ {
		for i := range each {
			nets := []string{fmt.Sprint("n", n)}
			if i < 2 {
				nets = append(nets, fmt.Sprint("n", n+1))
			}
			w.add(fmt.Sprintf("h%d-%d", n, i), nets...)
		}
	}
	for i := range 3 {
		w.add(fmt.Sprint("last", i), "n5")
	}
	for i := 1; i <= 2; i++ {
		w.add(fmt.Sprint("g", i), "0", "n1").delay = delay
	}
}

// shortest returns how many hosts are between each host and the server at least.
func (w *world) shortest() map[string]int {
	between := map[string]int{}
	near := map[string]bool{"0": true}
	for n := 0; len(near) > 0; n++ {
		next := map[string]bool{}
		for name, h := range w.hosts {
			if _, ok := between[name]; ok {
				continue
			}
			for _, a := range h.nets {
				if near[a] {
					between[name] = n
				}
			}
		}
		for name, h := range w.hosts {
			if d, ok := between[name]; ok && d == n {
				for _, a := range h.nets {
					next[a] = true
				}
			}
		}
		if near = next; n > mostHops {
			break
		}
	}
	return between
}

// When nothing changes any more, no host is offline that has a way within the
// limit, and each has the shortest one. That they stop going to and fro among
// equal ones is in TestSpreading_ComesToRest: here it would hang on chance.
func TestShortestInTheEnd(t *testing.T) {
	skipSlow(t)
	for _, rtt := range []time.Duration{time.Millisecond, 100 * time.Millisecond} {
		t.Run(rtt.String(), func(t *testing.T) {
			in(t, func(t *testing.T, w *world) {
				deep(w, 5, rtt/4) // its delay counts four times in a round trip
				l := w.list()
				for n, h := range w.hosts {
					if n != "g1" && n != "g2" {
						h.startWith(w.ca.cert(n), l)
					}
				}
				time.Sleep(3 * time.Minute)
				w.hosts["g1"].startWith(w.ca.cert("g1"), l)
				w.hosts["g2"].startWith(w.ca.cert("g2"), l)
				begin := time.Now()
				for left := w.notShortest(); len(left) > 0; left = w.notShortest() {
					if time.Since(begin) > time.Hour {
						t.Fatalf("after an hour offline or by a longer way than there is: %v", left)
					}
					time.Sleep(30 * time.Second)
				}
				t.Logf("MEASURED all by the shortest way: %s", time.Since(begin))
				time.Sleep(20 * time.Minute) // they spread among equal ways
				before := w.allUps()
				time.Sleep(20 * time.Minute)
				t.Logf("MEASURED changes of way in 20 quiet minutes: %d", w.allUps()-before)
				if left := w.notShortest(); len(left) > 0 {
					t.Errorf("no longer by the shortest way: %v", left)
				}
			})
		})
	}
}

func (w *world) allUps() (n int) {
	w.set(func() {
		for _, u := range w.ups {
			n += u
		}
	})
	return n
}

// notShortest are the hosts that are offline or have a longer way than needed.
func (w *world) notShortest() (left []string) {
	for name, n := range w.shortest() {
		up := false
		w.set(func() { up = w.links[name] != nil })
		if !up || len(w.path(name)) > n {
			left = append(left, name)
		}
	}
	return left
}

// A way that carries more is taken if it is shorter: who is behind this host
// may have none else.
func TestShorterMayCarryMore(t *testing.T) {
	v := view{way: Way{Path: []string{"a", "b", "c", "d", "e", "f", "g"}, Load: 3}, rtt: time.Millisecond}
	if !v.shorter(offer{Way: Way{Path: []string{"h", "i", "j"}, RTT: time.Millisecond, Load: 90}}) {
		t.Error("kept a way with 7 hosts between for one with 3")
	}
	if v.shorter(offer{Way: Way{Path: []string{"h"}, RTT: time.Second}}) {
		t.Error("took a way that is far slower")
	}
}
