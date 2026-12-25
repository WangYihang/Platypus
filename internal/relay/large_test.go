package relay

import (
	"fmt"
	"testing"
	"testing/synctest"
	"time"
)

// site has 40 hosts in network a. While its two gateways are off, the only way
// is through 7 hosts of other sites, and so the hosts of network z behind it
// have none: they would be the ninth. All know 200 hosts that they do not reach.
func site(w *world) (far List) {
	for i := range 7 {
		w.add(fmt.Sprint("side", i), fmt.Sprint("s", i), fmt.Sprint("s", i+1))
	}
	w.hosts["side0"].nets[0], w.hosts["side6"].nets[1] = "0", "a"
	for i := range 40 {
		w.add(fmt.Sprint("a", i), "a")
	}
	w.hosts["a0"].nets = []string{"a", "z"}
	for i := range 4 {
		w.add(fmt.Sprint("z", i), "z")
	}
	w.add("g1", "0", "a")
	w.add("g2", "0", "a")
	far = w.list()
	for i := range 200 {
		far.Hosts = append(far.Hosts, Host{Name: fmt.Sprint("far", i), Addrs: []string{fmt.Sprintf("far%d:7420", i)}})
	}
	return far
}

// In a large site everybody finds the gateways, although most neighbours are
// no gateways and most hosts of the list are not reached.
func TestLargeSite(t *testing.T) {
	skipSlow(t)
	in(t, func(t *testing.T, w *world) {
		l := site(w)
		for n, h := range w.hosts {
			if n != "g1" && n != "g2" {
				h.startWith(w.ca.cert(n), l)
			}
		}
		behind := []string{"g1", "g2", "z0", "z1", "z2", "z3"}
		atMost(t, "all but those behind the limit online", w.settle(10*time.Minute, behind...), 2*time.Minute)
		w.hosts["g1"].startWith(w.ca.cert("g1"), l)
		w.hosts["g2"].startWith(w.ca.cert("g2"), l)
		begin := time.Now()
		atMost(t, "those behind the limit online, with gateways", w.settle(time.Hour), 12*time.Minute)

		longer := func() (n int) { // hosts of the site with more than a gateway between
			for i := range 40 {
				if len(w.path(fmt.Sprint("a", i))) > 1 {
					n++
				}
			}
			return n
		}
		for longer() > 0 && time.Since(begin) < time.Hour {
			time.Sleep(10 * time.Second)
		}
		atMost(t, "all right behind a gateway", time.Since(begin), 40*time.Minute)
		if a, b := via(w, "g1"), via(w, "g2"); min(a, b) < 5 {
			t.Errorf("%d hosts through g1 and %d through g2, want them spread", a, b)
		}
	})
}

// Neighbours that say they have the best way, and name others as nearly as
// good, do not keep a host from asking everybody in turn.
func TestKnown_LiarsHideNobody(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := New(Config{Name: "a"})
		l := List{}
		for i := range 256 {
			l.Hosts = append(l.Hosts, Host{Name: fmt.Sprint("h", i), Addrs: []string{fmt.Sprintf("h%d:7420", i)}})
		}
		r.Learn(l)
		asked := map[string]bool{}
		for range 256 / (mostAsked - askShort) {
			time.Sleep(lookTime)
			for _, a := range r.known() {
				asked[a] = true
				r.asking(a)
			}
			for i := range 20 {
				r.saw(fmt.Sprintf("h%d:7420", i), fmt.Sprint("h", i))
				r.heard(fmt.Sprintf("h%d:7420", i), []string{fmt.Sprint("h", i), "h30", "h31", "h32"}, nil)
			}
		}
		if len(asked) != 256 {
			t.Errorf("asked %d of 256", len(asked))
		}
	})
}
