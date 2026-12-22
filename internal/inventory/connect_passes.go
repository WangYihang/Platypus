package inventory

import "sync"

// passes counts the running CollectOnConnect of each agent. A slow host
// takes longer than the scheduler's tick, which would find due what is
// not collected yet, and collect it a second time beside the first.
type passes struct {
	mu sync.Mutex
	n  map[string]int
}

// onConnect are those of this server.
var onConnect = passes{n: map[string]int{}}

// begin returns what ends the pass.
func (p *passes) begin(agentID string) func() {
	p.add(agentID, 1)
	return func() { p.add(agentID, -1) }
}

func (p *passes) add(agentID string, d int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.n[agentID] += d; p.n[agentID] == 0 {
		delete(p.n, agentID)
	}
}

func (p *passes) running(agentID string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.n[agentID] > 0
}
