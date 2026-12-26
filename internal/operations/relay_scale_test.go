package operations

import (
	"fmt"
	"hash/fnv"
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
