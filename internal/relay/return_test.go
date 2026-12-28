package relay

import (
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// many is a host that goes by h0 and knows 232 others, of which the first few
// are gateways. All have answered.
func many(gateways int) (r *Relay, addr func(i int) string, answer func(i int)) {
	addr = func(i int) string { return fmt.Sprintf("h%d:7420", i) }
	r = New(Config{Name: "a"})
	l := List{}
	for i := range 232 {
		l.Hosts = append(l.Hosts, Host{Name: fmt.Sprint("h", i), Addrs: []string{addr(i)}})
	}
	r.Learn(l)
	answer = func(i int) {
		path := []string{fmt.Sprint("h", i)}
		if i >= gateways {
			path = append(path, "h0")
		}
		r.asking(addr(i))
		r.saw(addr(i), path[0])
		r.heard(addr(i), path, nil)
	}
	for i := range 232 {
		answer(i)
	}
	r.up(Way{Path: []string{"h0"}, addr: addr(0)})
	return r, addr, answer
}

// A gateway that failed is asked every few minutes, also when many hosts failed
// that are no gateways, and when a liar says that it is far away.
func TestKnown_AsksAgainWhoFailed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, addr, answer := many(2)
		for i := 1; i < 100; i++ {
			r.asking(addr(i))
			r.heard(addr(i), nil, ErrNoWay)
		}
		for look := range 10 {
			time.Sleep(lookTime)
			r.heard(addr(200), []string{"h200", "h1", "h201", "h202", "h203", "h204"}, nil)
			ask := r.known()
			if !slices.Contains(ask, addr(1)) {
				t.Fatalf("not asked in look %d", look)
			}
			for _, a := range ask {
				var i int
				_, _ = fmt.Sscanf(a, "h%d:", &i)
				if i == 0 || i >= 100 {
					answer(i)
				} else {
					r.asking(a)
					r.heard(a, nil, ErrNoWay)
				}
			}
		}
	})
}

// When many gateways failed at once, each has its turn, and they take few
// places of those that work. Who is gone for more than a day gets none.
func TestKnown_ManyFailed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, addr, answer := many(40)
		failed := map[string]bool{}
		for i := 10; i < 40; i++ {
			failed[addr(i)] = true
			r.asking(addr(i))
			r.heard(addr(i), nil, ErrNoWay)
		}
		time.Sleep(2 * time.Hour)
		asked := map[string]bool{}
		for range len(failed) / askAgain {
			time.Sleep(lookTime)
			ask := r.known()
			works := 0
			for i := range 10 {
				if slices.Contains(ask, addr(i)) {
					works++
					answer(i)
				}
			}
			if works < askShort-askAgain || len(ask) != mostAsked {
				t.Fatalf("asks %d, of these %d gateways that work", len(ask), works)
			}
			for _, a := range ask {
				if failed[a] {
					asked[a] = true
					r.asking(a)
					r.heard(a, nil, ErrNoWay)
				}
			}
		}
		if len(asked) != len(failed) {
			t.Errorf("asked %d of %d again", len(asked), len(failed))
		}
		time.Sleep(longAway)
		for a := range failed {
			r.heard(a, nil, ErrNoWay)
		}
		for a := range failed {
			if r.peers[a].hops != 0 {
				t.Errorf("%s is still asked again after a day", a)
			}
		}
	})
}

// A host with several addresses gets one place, and none if one of them works.
func TestAgain_OneAddress(t *testing.T) {
	lost := func(name, addr string, failed bool) candidate {
		return candidate{&peer{name: name, listed: true, hops: 1, failed: failed}, addr}
	}
	got := again([]candidate{lost("g1", "1", true), lost("g1", "2", true), lost("g2", "3", true), lost("g2", "4", false)}, 1)
	if len(got) != 1 || got[0].name != "g1" {
		t.Errorf("asks %d", len(got))
	}
}

// A gateway that was off for ten minutes gets hosts again soon, although each
// host knows 230 others and nearly all of them have a way.
func TestReturnOfGateway(t *testing.T) {
	skipSlow(t)
	in(t, func(t *testing.T, w *world) {
		w.add("g1", "0", "a")
		w.add("g2", "0", "a")
		for i := range 30 {
			w.add(fmt.Sprint("a", i), "a")
		}
		l := w.list()
		for i := range 200 {
			l.Hosts = append(l.Hosts, Host{Name: fmt.Sprint("far", i), Addrs: []string{fmt.Sprintf("far%d:7420", i)}})
		}
		for n, h := range w.hosts {
			h.startWith(w.ca.cert(n), l)
		}
		w.settle(time.Minute)
		time.Sleep(20 * time.Minute) // they spread, and get to know each other
		w.hosts["g1"].kill()
		time.Sleep(10 * time.Minute)
		w.hosts["g1"].startWith(w.ca.cert("g1"), l)
		begin := time.Now()
		until := func(n int) time.Duration {
			for via(w, "g1") < n && time.Since(begin) < 2*time.Hour {
				time.Sleep(10 * time.Second)
			}
			return time.Since(begin)
		}
		atMost(t, "one host through the gateway again", until(1), 6*time.Minute)
		atMost(t, "ten of 30 hosts through it", until(10), 15*time.Minute)
	})
}
