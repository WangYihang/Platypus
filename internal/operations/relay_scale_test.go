package operations

import (
	"cmp"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
)

// BenchmarkPickRelayHosts is what one change of a project's hosts costs for
// each of its agents.
func BenchmarkPickRelayHosts(b *testing.B) {
	for _, n := range []int{1000, 5000} {
		all := make([]storage.RelayHost, n)
		for i := range all {
			all[i] = storage.RelayHost{AgentID: fmt.Sprintf("agent-%d", i), Addrs: []string{fmt.Sprintf("10.%d.%d.7:9443", i/250, i%250)}}
		}
		own := relayNets(all[0].Addrs)
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				pickRelayHosts(all, "agent-0", own)
			}
		})
	}
}

// Another order would tell every agent of other hosts after an upgrade of the
// server, all at once.
func TestFirstKeepsTheOrderOfFNV(t *testing.T) {
	f := fnv.New64a()
	_, _ = f.Write([]byte("agent-1 agent-2"))
	if got := fnvAdd(fnvAdd(fnvAdd(fnvStart, "agent-1"), " "), "agent-2"); got != f.Sum64() {
		t.Errorf("fnvAdd = %d, hash/fnv = %d", got, f.Sum64())
	}
}

// oldPick is what every agent was told until v2.8.0.
func oldPick(all []storage.RelayHost, agentID string, own []netip.Prefix) []storage.RelayHost {
	used := map[string]bool{}
	for _, h := range all {
		used[h.Next] = true
	}
	var near, inUse, rest []storage.RelayHost
	for _, h := range all {
		switch {
		case h.AgentID == agentID || h.Never || len(h.Addrs) == 0:
		case slices.ContainsFunc(relayNets(h.Addrs), func(n netip.Prefix) bool { return slices.Contains(own, n) }):
			near = append(near, h)
		case used[h.AgentID]:
			inUse = append(inUse, h)
		default:
			rest = append(rest, h)
		}
	}
	sum := func(h storage.RelayHost) uint64 {
		f := fnv.New64a()
		_, _ = f.Write([]byte(agentID + " " + h.AgentID))
		return f.Sum64()
	}
	for _, l := range [][]storage.RelayHost{near, inUse, rest} {
		slices.SortFunc(l, func(a, b storage.RelayHost) int { return cmp.Compare(sum(a), sum(b)) })
	}
	rest = append(inUse, rest...)
	picked := slices.Clone(near[:min(len(near), max(relayNear, relayMost-len(rest)))])
	picked = append(picked, rest[:min(len(rest), relayMost-len(picked))]...)
	slices.SortFunc(picked, func(a, b storage.RelayHost) int { return strings.Compare(a.AgentID, b.AgentID) })
	return picked
}

func TestPickRelayHostsPicksAsBefore(t *testing.T) {
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 0)) //nolint:gosec // G404: random networks, repeatable
		n, nets, through := 1+r.IntN(900), 1+r.IntN(12), 1+r.IntN(400)
		all := make([]storage.RelayHost, n)
		for i := range all {
			h := storage.RelayHost{AgentID: fmt.Sprintf("agent-%d", i), Never: r.IntN(10) == 0}
			for range r.IntN(4) {
				switch r.IntN(8) {
				case 0:
					h.Addrs = append(h.Addrs, "no address")
				case 1:
					h.Addrs = append(h.Addrs, fmt.Sprintf("[2001:db8:0:%x::%x]:9443", r.IntN(nets), i+1))
				default:
					h.Addrs = append(h.Addrs, fmt.Sprintf("10.0.%d.%d:9443", r.IntN(nets), r.IntN(256)))
				}
			}
			if r.IntN(3) == 0 {
				h.Next = fmt.Sprintf("agent-%d", r.IntN(min(n, through)))
			}
			all[i] = h
		}
		me := all[r.IntN(n)]
		got, want := pickRelayHosts(all, me.AgentID, relayNets(me.Addrs)), oldPick(all, me.AgentID, relayNets(me.Addrs))
		if len(got) != len(want) || len(got) > 0 && !reflect.DeepEqual(got, want) {
			t.Fatalf("network %d of %d hosts: %d picked, not the %d of before", seed, n, len(got), len(want))
		}
	}
}
