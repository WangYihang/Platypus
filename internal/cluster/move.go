package cluster

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/metrics"
)

// Moving agents (#438). A draining replica hands its agent links over:
// it announces the agents it is about to drop (agents.moving), refuses
// new streams to them (not_here) and closes each link once its open
// streams finished. Until such an agent registers again, on any
// replica, a stream opened to it waits for it to land instead of
// failing: opening a stream is a pure handshake, nothing reached the
// agent yet, so retrying it elsewhere is safe.

// maxMoveWait caps how long a stream open waits for a moving agent.
const maxMoveWait = 30 * time.Second

// movePoll is how often a waiting open looks for the agent.
const movePoll = 100 * time.Millisecond

// movingChunk keeps one agents.moving event under the NOTIFY limit.
const movingChunk = 150

type agentsMoving struct {
	ReplicaID string    `json:"replica_id"`
	AgentIDs  []string  `json:"agent_ids"`
	Until     time.Time `json:"until"`
}

type moveEntry struct {
	from  string // replica id the agent is leaving
	until time.Time
}

// AnnounceMoving records that this replica is about to drop the links
// of ids and tells the other replicas, so streams opened to those
// agents (here or there) wait up to within for them to reconnect.
func (n *Node) AnnounceMoving(ids []string, within time.Duration) {
	within = min(within, maxMoveWait)
	until := time.Now().UTC().Add(within)
	n.noteMoving(agentsMoving{ReplicaID: n.cfg.ReplicaID, AgentIDs: ids, Until: until})
	for len(ids) > 0 {
		k := min(len(ids), movingChunk)
		n.bus.Publish(TopicAgentsMoving, agentsMoving{ReplicaID: n.cfg.ReplicaID, AgentIDs: ids[:k], Until: until})
		ids = ids[k:]
	}
}

func (n *Node) onAgentsMoving(raw json.RawMessage) {
	var ev agentsMoving
	if json.Unmarshal(raw, &ev) != nil || ev.ReplicaID == "" {
		return
	}
	// An older or clock-skewed peer: never wait longer than the cap.
	if limit := time.Now().UTC().Add(maxMoveWait); ev.Until.IsZero() || ev.Until.After(limit) {
		ev.Until = limit
	}
	n.noteMoving(ev)
}

func (n *Node) noteMoving(ev agentsMoving) {
	n.moveMu.Lock()
	defer n.moveMu.Unlock()
	now := time.Now()
	for id, e := range n.moving { // drop stale entries as we go
		if now.After(e.until) {
			delete(n.moving, id)
		}
	}
	for _, id := range ev.AgentIDs {
		n.moving[id] = moveEntry{from: ev.ReplicaID, until: ev.Until}
	}
}

// onMovingQuery: a replica that just started asks which agents are in
// transit. Answer with what this one knows, grouped by the replica
// they leave, so the newcomer waits for them instead of failing.
func (n *Node) onMovingQuery(json.RawMessage) {
	for _, ev := range n.movingByReplica() {
		for ids := ev.AgentIDs; len(ids) > 0; {
			k := min(len(ids), movingChunk)
			n.bus.Publish(TopicAgentsMoving, agentsMoving{ReplicaID: ev.ReplicaID, AgentIDs: ids[:k], Until: ev.Until})
			ids = ids[k:]
		}
	}
}

// movingByReplica groups the live moving entries by the replica they
// leave (with the latest deadline among them).
func (n *Node) movingByReplica() map[string]*agentsMoving {
	n.moveMu.Lock()
	defer n.moveMu.Unlock()
	now := time.Now()
	out := map[string]*agentsMoving{}
	for id, e := range n.moving {
		if now.After(e.until) {
			continue
		}
		ev := out[e.from]
		if ev == nil {
			ev = &agentsMoving{ReplicaID: e.from}
			out[e.from] = ev
		}
		ev.AgentIDs = append(ev.AgentIDs, id)
		if e.until.After(ev.Until) {
			ev.Until = e.until
		}
	}
	return out
}

func (n *Node) landed(agentID string) {
	n.moveMu.Lock()
	delete(n.moving, agentID)
	n.moveMu.Unlock()
}

// movingFrom reports whether agentID is moving and from which replica.
func (n *Node) movingFrom(agentID string) (moveEntry, bool) {
	n.moveMu.Lock()
	defer n.moveMu.Unlock()
	e, ok := n.moving[agentID]
	if !ok || time.Now().After(e.until) {
		return moveEntry{}, false
	}
	return e, true
}

// MovingAgent implements the core link registry's move check: agentID
// is being handed over by a draining replica and has not landed yet.
func (n *Node) MovingAgent(agentID string) bool {
	_, ok := n.movingFrom(agentID)
	return ok
}

// movingSession is the session of an agent in transit: its streams
// open once the agent registered on a replica other than from.
func (n *Node) movingSession(agentID string, e moveEntry) *link.Session {
	return link.NewRemoteSession(func(ctx context.Context) (io.ReadWriteCloser, error) {
		return n.awaitAgent(ctx, agentID, e.from, e.until)
	}, "")
}

// awaitAgent opens a raw stream to agentID once it holds a link on a
// replica other than from (this one included), polling until until or
// ctx ends.
func (n *Node) awaitAgent(ctx context.Context, agentID, from string, until time.Time) (io.ReadWriteCloser, error) {
	ctx, cancel := context.WithDeadline(ctx, until)
	defer cancel()
	t := time.NewTicker(movePoll)
	defer t.Stop()
	for {
		if st, done, err := n.tryOpenMoved(ctx, agentID, from); done {
			return st, err
		}
		select {
		case <-ctx.Done():
			metrics.ClusterForward("out", "agent_stream", "move_timeout")
			return nil, ErrNotHere
		case <-t.C:
		}
	}
}

// tryOpenMoved opens the stream if the agent landed; done is false
// while it is still in transit.
func (n *Node) tryOpenMoved(ctx context.Context, agentID, from string) (io.ReadWriteCloser, bool, error) {
	if sess, _, ok := n.links.GetLocal(agentID); ok && !sess.Moving() {
		st, err := sess.OpenRaw()
		if errors.Is(err, link.ErrLinkMoving) {
			return nil, false, nil
		}
		return st, true, err
	}
	n.invalidateRemote()
	p, ok := n.snapshot()[agentID]
	// Back on a replica of the same name is landed too (a StatefulSet
	// pod replaced under its name): its registration ended the move.
	if _, still := n.movingFrom(agentID); !ok || (p.ReplicaID == from && still) {
		return nil, false, nil
	}
	st, err := n.openAgentStream(ctx, p.ReplicaAddr, agentID)
	if errors.Is(err, ErrNotHere) {
		return nil, false, nil
	}
	return st, true, err
}
