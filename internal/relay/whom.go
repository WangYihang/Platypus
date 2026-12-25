package relay

import (
	"cmp"
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"time"
)

// Half of the questions go to neighbours with a short way, whatever they said
// of it, and the others to all in turn: so a gateway is found among hundreds of
// hosts, and nobody who lies can keep a host from asking the rest.
const (
	askShort  = mostAsked / 2
	askFound  = mostAsked / 8    // at least, of those that only a search found
	heardOnce = 10 * time.Minute // a host that never answered is asked early once in this time
)

// candidate is a peer with its address.
type candidate struct {
	*peer
	addr string
}

// known returns whom to ask.
func (r *Relay) known() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	all := make([]candidate, 0, len(r.peers))
	for a, p := range r.peers {
		all = append(all, candidate{p, a})
	}
	ask := make([]string, 0, mostAsked)
	if len(all) <= mostAsked {
		for _, c := range all {
			ask = append(ask, c.addr)
		}
		return ask
	}
	// Equal ones by chance, or all hosts would ask the same ones.
	rand.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] }) //nolint:gosec // G404: spreads load
	short, rest := shortest(all)
	slices.SortFunc(rest, func(p, q candidate) int { return p.asked.Compare(q.asked) })
	// A host that was moved knows only hosts that are far away, and those that
	// the search found; but anybody in the network can answer a search.
	var found, turn []candidate
	for _, c := range rest {
		if !c.listed && len(found) < askFound {
			found = append(found, c)
		} else if c.listed {
			turn = append(turn, c)
		}
	}
	for _, c := range slices.Concat(short, found, turn, rest) {
		if len(ask) < mostAsked && !slices.Contains(ask, c.addr) {
			ask = append(ask, c.addr)
		}
	}
	return ask
}

// shortest divides all: those with the shortest ways, one address of each host,
// and the rest. Who had no way of late comes after those that had.
func shortest(all []candidate) (short, rest []candidate) {
	var answered []candidate
	for _, c := range all {
		if c.hops > 0 {
			answered = append(answered, c)
		} else {
			rest = append(rest, c)
		}
	}
	slices.SortFunc(answered, func(p, q candidate) int {
		if p.failed != q.failed {
			if p.failed {
				return 1
			}
			return -1
		}
		return cmp.Compare(p.hops, q.hops)
	})
	names := map[string]bool{}
	for _, c := range answered {
		if len(short) == askShort || names[c.name] {
			rest = append(rest, c)
			continue
		}
		names[c.name] = c.name != "" && !c.seen.IsZero()
		short = append(short, c)
	}
	return short, rest
}

// asking notes that addr had its turn, also if nobody waits for the answer.
func (r *Relay) asking(addr string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p := r.peers[addr]; p != nil {
		p.asked = time.Now()
	}
}

func (r *Relay) saw(addr, name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p := r.peers[addr]; p != nil {
		p.name, p.seen, p.hops = name, time.Now(), cmp.Or(p.hops, mostHops)
	}
}

// heard keeps what a question to addr brought: the way path, or err.
func (r *Relay) heard(addr string, path []string, err error) {
	if errors.Is(err, context.Canceled) {
		return // that says nothing
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if p := r.peers[addr]; p != nil {
		if p.failed = err != nil; !p.failed {
			p.hops = len(path)
		} else if time.Since(p.seen) > longHeld {
			p.hops = 0
		}
	}
	if len(path) < 2 || len(path) > mostHops {
		return
	}
	// The hosts on its way are nearer to the server. Only a hint: they may not
	// be reached from here, and it may be a lie.
	hops := map[string]int{}
	for i, name := range path[1:] {
		hops[name] = len(path) - 1 - i
	}
	for _, p := range r.peers {
		if n := hops[p.name]; n > 0 && p.listed && (p.hops == 0 || p.failed) &&
			(time.Since(p.seen) < longHeld || time.Since(p.asked) > heardOnce) {
			p.hops, p.failed = n, false
		}
	}
}
