package relay

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// A site is only what spreading needs of hosts: what each knows of the load,
// and when it looks. The decisions are those of the relay. One goroutine and a
// seed do all, so every run is the same, and hours take no time.
type spread struct {
	hosts []*spreadHost
	rand  *rand.Rand
}

type spreadHost struct {
	name    string
	above   []*spreadHost // each may be the next one
	path    []*spreadHost // of its link: it stays if one of these changes its own
	load    int           // of the way, when it last looked
	carries int
	look    time.Duration // the next one
}

// newSpread has levels of hosts one behind the other, of which two each are
// ways for the next level. All go by the first gateway.
func newSpread(gates, levels, each int, seed uint64) *spread {
	s := &spread{rand: rand.New(rand.NewPCG(seed, 0))}
	var above []*spreadHost
	add := func(name string) *spreadHost {
		h := &spreadHost{name: name, above: above}
		s.hosts = append(s.hosts, h)
		return h
	}
	next := []*spreadHost{}
	for i := range gates {
		next = append(next, add(fmt.Sprint("g", i)))
	}
	for l := range levels {
		above, next = next, nil
		for i := range each {
			h := add(fmt.Sprintf("h%d-%d", l, i))
			h.goBy(above[0])
			h.look = s.wait()
			if i < 2 {
				next = append(next, h)
			}
		}
	}
	return s
}

func (s *spread) wait() time.Duration {
	return lookTime/2 + time.Duration(s.rand.Int64N(int64(lookTime)))
}

func (h *spreadHost) goBy(next *spreadHost) {
	for _, p := range h.path {
		p.carries--
	}
	h.path = append([]*spreadHost{next}, next.path...)
	for _, p := range h.path {
		p.carries++
	}
	h.load = max(next.load, next.carries)
}

// left tells whether the next host has changed its own way.
func (h *spreadHost) left() bool { return !slices.Equal(h.path[0].path, h.path[1:]) }

func (h *spreadHost) offer() offer {
	o := offer{Way: Way{Path: []string{h.name}, RTT: 100 * time.Millisecond, Load: max(h.load, h.carries)}}
	for _, p := range h.path {
		o.Path = append(o.Path, p.name)
	}
	return o
}

func (h *spreadHost) refresh() {
	if len(h.path) > 0 && !h.left() {
		h.path[0].refresh()
		h.load = h.path[0].offer().Load
	}
}

// change is a look of h, and tells whether it changed its way.
func (s *spread) change(h *spreadHost) bool {
	next := h.path[0]
	if h.left() {
		h.goBy(next)
		return true
	}
	h.load = next.offer().Load
	v := view{way: next.offer().Way, rtt: 100 * time.Millisecond, behind: h.carries}
	for _, i := range s.rand.Perm(len(h.above)) {
		o := h.above[i]
		if o == next || !v.freer(o.offer(), s.rand.IntN) {
			continue
		}
		h.refresh() // stillFreer
		o.refresh()
		if v.way.Load = h.load; v.fewer(o.offer()) > 0 {
			h.goBy(o)
			return true
		}
	}
	return false
}

// run returns how many changed their way from minute 40 to 100.
func (s *spread) run() (late int) {
	looking := slices.DeleteFunc(slices.Clone(s.hosts), func(h *spreadHost) bool { return len(h.path) == 0 })
	for {
		h := slices.MinFunc(looking, func(a, b *spreadHost) int { return int(a.look - b.look) })
		if h.look > 100*time.Minute {
			return late
		}
		if s.change(h) && h.look > 40*time.Minute {
			late++
		}
		h.look += s.wait()
	}
}

// Hosts spread among ways that are as good, and then stay where they are. A
// few may still go after 40 minutes, but not to and fro in crowds.
func TestSpreading_ComesToRest(t *testing.T) {
	for _, site := range []struct{ gates, levels, each int }{{2, 5, 5}, {2, 1, 100}, {5, 1, 100}, {4, 4, 20}} {
		worst, moved := 0, 0
		for seed := range uint64(300) {
			s := newSpread(site.gates, site.levels, site.each, seed)
			late := s.run()
			if worst = max(worst, late); late > 0 {
				moved++
			}
			var most, all int
			for _, g := range s.hosts[:site.gates] {
				most, all = max(most, g.carries), all+g.carries
			}
			if site.levels == 1 && most > 2*all/site.gates {
				t.Errorf("%+v, seed %d: a gateway carries %d of %d", site, seed, most, all)
			}
		}
		if worst > 5 {
			t.Errorf("%+v: %d changes after 40 minutes", site, worst)
		}
		t.Logf("MEASURED %+v: after 40 minutes changes in %d of 300 runs, at most %d", site, moved, worst)
	}
}

// Who is asked how many the way carries now asks the hosts on it first.
func TestAskNow(t *testing.T) {
	in(t, func(t *testing.T, w *world) {
		fleet(w, 6)
		w.settle(time.Minute)
		time.Sleep(20 * time.Minute)
		for _, n := range []string{"c3", "c4", "c5", "c6", "b5", "b6"} {
			w.hosts[n].kill()
		}
		synctest.Wait()
		time.Sleep(time.Second)
		before := 0
		for _, name := range []string{"b1", "b2"} {
			r := w.hosts["b3"].relay
			old, err := r.ask(t.Context(), name+":7420", 0)
			if err != nil {
				t.Fatal(err)
			}
			now, err := r.askNow(t.Context(), name+":7420", mostHops-1)
			if err != nil {
				t.Fatal(err)
			}
			want := 0
			for _, p := range now.Path {
				q := w.hosts[p].relay
				q.mu.Lock()
				want = max(want, len(q.pipes))
				q.mu.Unlock()
			}
			if now.Load != want {
				t.Errorf("%s says %d by %v, want %d", name, now.Load, now.Path, want)
			}
			before += old.Load - now.Load
		}
		if before <= 0 {
			t.Error("nothing was old, so this says nothing")
		}
	})
}
