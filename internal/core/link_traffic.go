package core

import (
	"sync"
	"time"
)

const (
	// rateWindow is the least time a rate is over. Who asks sooner gets the
	// last one again, so any number may ask.
	rateWindow = 2 * time.Second
	// rateTooOld is after how long without a question the counts are only
	// a new start: over a longer time a rate says nothing about now.
	rateTooOld = 15 * time.Second
)

// LinkRate is the traffic of an agent's link in bytes per second.
type LinkRate struct{ ToAgent, FromAgent int64 }

type linkCount struct{ in, out int64 }

// linkRates turns the counts of the links into rates. It works only when
// asked, and keeps the counts of the last time.
type linkRates struct {
	mu     sync.Mutex
	at     time.Time
	counts map[string]linkCount // by link session id
	rates  map[string]LinkRate  // the same; nil until counted twice
}

// Rates returns the traffic of the links of a project just now, by agent
// id. known is false when it cannot tell: at the first question for a
// while, and when other replicas hold links, whose counts are only there.
func (s *AgentLinkService) Rates(projectID string, now time.Time) (rates map[string]LinkRate, known bool) {
	s.mu.RLock()
	remote := s.remote
	ids := map[string]string{} // link session id by agent, of the project
	counts := make(map[string]linkCount, len(s.links))
	for agentID, rec := range s.links {
		if rec.sess == nil {
			continue
		}
		in, out := rec.sess.Traffic()
		counts[rec.sessionID] = linkCount{in: in, out: out}
		if rec.peer.ProjectID == projectID {
			ids[agentID] = rec.sessionID
		}
	}
	s.mu.RUnlock()
	if remote != nil && len(remote.RemoteIDs()) > 0 {
		return nil, false
	}
	all := s.rates.update(counts, now)
	if all == nil {
		return nil, false
	}
	rates = make(map[string]LinkRate, len(ids))
	for agentID, id := range ids {
		if r, ok := all[id]; ok {
			rates[agentID] = r
		}
	}
	return rates, true
}

func (r *linkRates) update(counts map[string]linkCount, now time.Time) map[string]LinkRate {
	r.mu.Lock()
	defer r.mu.Unlock()
	age := now.Sub(r.at)
	if age < rateWindow {
		return r.rates
	}
	last := r.counts
	r.at, r.counts, r.rates = now, counts, nil
	if last == nil || age > rateTooOld {
		return nil
	}
	r.rates = make(map[string]LinkRate, len(counts))
	for id, c := range counts {
		// A link that is new has no rate yet.
		if was, ok := last[id]; ok {
			per := func(n int64) int64 { return int64(float64(max(n, 0)) / age.Seconds()) }
			r.rates[id] = LinkRate{ToAgent: per(c.out - was.out), FromAgent: per(c.in - was.in)}
		}
	}
	return r.rates
}
