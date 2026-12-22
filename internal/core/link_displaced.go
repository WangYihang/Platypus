package core

import (
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/metrics"
)

// A newer link of an agent displaces the one before it. That is normal
// once: the agent noticed a dead connection before the server did. Two
// live agents with one identity (started twice on a host, or a copied
// data dir) displace each other for ever, and each time every terminal
// and transfer of the host is cut.
//
// An agent needs about 30s to notice a dead link by its keepalive, so a
// link displaced younger than displacedYoung hints at a second agent.
// displacedAlarm of them within displacedWindow count as one.
const (
	displacedYoung  = 20 * time.Second
	displacedWindow = 5 * time.Minute
	displacedAlarm  = 4
	// displacedWarnEvery spaces the warnings about one agent.
	displacedWarnEvery = 10 * time.Minute
)

// LinkPeer is the agent's end of a link.
type LinkPeer struct {
	ProjectID string
	ClientIP  string
}

// LinkDisplaced is one link a newer one of the same agent displaced.
type LinkDisplaced struct {
	AgentID       string `json:"agent_id"`
	LinkSessionID string `json:"link_session_id"`
	// Young: the link was not up long enough to be a dead one.
	Young bool `json:"young,omitempty"`
}

// displacedRelay tells the other replicas about a displaced link (#425),
// so each of them can say why a terminal ended and whether two agents
// compete. The cluster node implements it next to LinkPresence.
type displacedRelay interface {
	LinkDisplaced(d LinkDisplaced)
}

// displacedLinks remembers the links displaced in the last
// displacedWindow, by agent.
type displacedLinks struct {
	mu     sync.Mutex
	agents map[string]*displacedAgent
}

type displacedAgent struct {
	links  []displacedLink // the newest last
	warned time.Time
}

type displacedLink struct {
	LinkDisplaced
	at time.Time
}

func (a *displacedAgent) prune(now time.Time) {
	for len(a.links) > 0 && now.Sub(a.links[0].at) > displacedWindow {
		a.links = a.links[1:]
	}
}

func (a *displacedAgent) competing() bool {
	young := 0
	for _, l := range a.links {
		if l.Young {
			young++
		}
	}
	return young >= displacedAlarm
}

// add records d and reports whether to warn that two agents compete.
func (r *displacedLinks) add(d LinkDisplaced, now time.Time) (warn bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, a := range r.agents { // drop stale entries as we go
		if a.prune(now); len(a.links) == 0 && now.Sub(a.warned) > displacedWarnEvery {
			delete(r.agents, id)
		}
	}
	a := r.agents[d.AgentID]
	if a == nil {
		if r.agents == nil {
			r.agents = map[string]*displacedAgent{}
		}
		a = &displacedAgent{}
		r.agents[d.AgentID] = a
	}
	a.links = append(a.links, displacedLink{d, now})
	if !a.competing() || now.Sub(a.warned) < displacedWarnEvery {
		return false
	}
	a.warned = now
	return true
}

func (r *displacedLinks) competing(agentID string, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	a := r.agents[agentID]
	if a == nil {
		return false
	}
	a.prune(now)
	return a.competing()
}

func (r *displacedLinks) has(agentID, linkSessionID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if a := r.agents[agentID]; a != nil {
		for _, l := range a.links {
			if l.LinkSessionID == linkSessionID {
				return true
			}
		}
	}
	return false
}

// displaced records that a link of agentID from newer displaced old,
// here and on the other replicas. Call it before closing old, so that
// whoever it cuts finds the reason.
func (s *AgentLinkService) displaced(agentID string, old *linkRecord, newer LinkPeer) {
	now := time.Now()
	d := LinkDisplaced{AgentID: agentID, LinkSessionID: old.sessionID, Young: now.Sub(old.connectedAt) < displacedYoung}
	metrics.AgentDisplaced()
	fields := []any{
		"agent_id", agentID, "project_id", old.peer.ProjectID, "link_session_id", old.sessionID,
		"client_ip", newer.ClientIP, "previous_client_ip", old.peer.ClientIP,
	}
	log.L.Warn("link.displaced", fields...)
	if s.displacedLinks.add(d, now) {
		log.L.Warn("link.duplicate_agent", append(fields,
			"hint", "two running agents share this identity and keep cutting each other's link: "+
				"stop one of them (pgrep -af platypus-agent), or enroll the copied machine anew")...)
	}
	s.mu.RLock()
	r, _ := s.presence.(displacedRelay)
	s.mu.RUnlock()
	if r != nil {
		r.LinkDisplaced(d)
	}
}

// NoteDisplaced records a link displaced on another replica, which has
// logged it.
func (s *AgentLinkService) NoteDisplaced(d LinkDisplaced) { s.displacedLinks.add(d, time.Now()) }

// WasDisplaced reports whether a newer link of the agent recently
// displaced the link linkSessionID, on any replica.
func (s *AgentLinkService) WasDisplaced(agentID, linkSessionID string) bool {
	return s.displacedLinks.has(agentID, linkSessionID)
}

// DuplicateAgent reports whether two agents with agentID's identity have
// been displacing each other in the last minutes.
func (s *AgentLinkService) DuplicateAgent(agentID string) bool {
	return s.displacedLinks.competing(agentID, time.Now())
}
