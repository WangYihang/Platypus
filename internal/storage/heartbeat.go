package storage

import (
	"context"
	"errors"
	"maps"
	"strings"
	"sync"
	"time"
)

// A host is online by hosts.last_seen_at, which each heartbeat of its agent
// writes. A database that takes no writes, such as with a full disk, would show
// every host offline, though all agents are connected. So this server remembers
// the heartbeats that it could not save, and those hosts are online too. Each
// is forgotten with the next that is saved, or with its link. There are none on
// a healthy server, whose queries stay as they are.

// beatTimeout is well below the online window: a write that waits must not make
// the host look offline.
const beatTimeout = 15 * time.Second

// unsureFor is how long after a failed write last_seen_at still says nothing
// about a host that seems offline: each agent has two more heartbeats.
const unsureFor = 90 * time.Second

// Heartbeat saves that the agent of one link was heard.
type Heartbeat struct {
	db      *DB
	agentID string
}

// Heartbeat is for one link of the agent. End it with the link.
func (db *DB) Heartbeat(agentID string) *Heartbeat { return &Heartbeat{db: db, agentID: agentID} }

// Beat is TouchLastSeen, and remembers the heartbeat if that fails.
func (b *Heartbeat) Beat(ctx context.Context, at time.Time, latencyMS *int64) error {
	writeCtx, cancel := context.WithTimeout(ctx, beatTimeout)
	defer cancel()
	err := b.db.Hosts().TouchLastSeen(writeCtx, b.agentID, at, latencyMS)
	switch {
	case err == nil || errors.Is(err, ErrNotFound):
		b.db.unsaved.forget(b.agentID, nil)
	case ctx.Err() == nil:
		b.db.unsaved.note(b, at, writeCtx.Err() == nil)
	}
	return err
}

// End forgets the heartbeat of a link that ended, unless the agent has another
// link by now.
func (b *Heartbeat) End() { b.db.unsaved.forget(b.agentID, b) }

// unsavedBeats are the heartbeats that the database did not take, by agent id.
type unsavedBeats struct {
	mu     sync.Mutex
	beats  map[string]unsavedBeat
	failed time.Time // the last that failed, but for a write that only took too long
}

type unsavedBeat struct {
	by *Heartbeat
	at time.Time
}

func (u *unsavedBeats) note(by *Heartbeat, at time.Time, failed bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.beats == nil {
		u.beats = map[string]unsavedBeat{}
	}
	u.beats[by.agentID] = unsavedBeat{by, at}
	if failed {
		u.failed = time.Now()
	}
}

// forget is for the heartbeat of any link when by is nil.
func (u *unsavedBeats) forget(agentID string, by *Heartbeat) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if by == nil || u.beats[agentID].by == by {
		delete(u.beats, agentID)
	}
}

// LastSeenUnsure reports whether the database did not take writes just now, so
// that a host may be online though its last_seen_at is old.
func (db *DB) LastSeenUnsure() bool {
	db.unsaved.mu.Lock()
	failed := db.unsaved.failed
	db.unsaved.mu.Unlock()
	if last := db.saving.lastFailure(); last.After(failed) {
		failed = last
	}
	return time.Since(failed) < unsureFor
}

// heardAgents are the agents that are connected though last_seen_at may not say
// so, by agent id, with when they were heard. It is taken once for a query and
// what is made of its rows.
type heardAgents map[string]time.Time

// heard is empty on a server that can save.
func (db *DB) heard(ctx context.Context) heardAgents {
	if db.unsaved == nil {
		return nil // no server's
	}
	db.unsaved.mu.Lock()
	heard := make(heardAgents, len(db.unsaved.beats))
	for id, b := range db.unsaved.beats {
		heard[id] = b.at
	}
	db.unsaved.mu.Unlock()
	if db.ReplicaID != "" && (len(heard) > 0 || db.saving.lastFailure().After(time.Now().Add(-unsureFor))) {
		maps.Copy(heard, db.linkedElsewhere(ctx))
	}
	return heard
}

// linkedElsewhere are the agents of the other replicas as far as they could
// save it: which link ended since is not known.
func (db *DB) linkedElsewhere(ctx context.Context) heardAgents {
	rows, err := db.QueryContext(ctx, `SELECT agent_id FROM agent_link_presence WHERE replica_id <> ?`, db.ReplicaID)
	if err != nil {
		return nil
	}
	ids, err := scanStrings(rows)
	if err != nil {
		return nil
	}
	out, now := make(heardAgents, len(ids)), time.Now()
	for _, id := range ids {
		out[id] = now
	}
	return out
}

// onlineSQL is hostOnlineSQL, and true for the approved hosts heard. The ids
// are literals, so that the arguments of a query stay the same.
func (a heardAgents) onlineSQL(table string) string {
	if len(a) == 0 {
		return hostOnlineSQL(table)
	}
	return `(` + hostOnlineSQL(table) + ` OR ` + table + `.approval_status = 'approved' AND ` + a.sql(table) + `)`
}

// sql is whether the host in table was heard.
func (a heardAgents) sql(table string) string {
	if len(a) == 0 {
		return `1 = 0`
	}
	var b strings.Builder
	b.WriteString(`COALESCE(` + table + `.agent_id, '') IN ('`)
	first := true
	for id := range a {
		if !first {
			b.WriteString(`','`)
		}
		first = false
		b.WriteString(strings.ReplaceAll(id, `'`, `''`))
	}
	b.WriteString(`')`)
	return b.String()
}

// seen corrects what was read of the host of an agent that was heard.
func (a heardAgents) seen(agentID string, lastSeenAt *time.Time, unlinked *bool) {
	if at, ok := a[agentID]; ok {
		*unlinked = false
		if at.After(*lastSeenAt) {
			*lastSeenAt = at.UTC()
		}
	}
}

// scan is scanHostRow with seen.
func (a heardAgents) scan(s rowScanner) (*Host, error) {
	h, err := scanHostRow(s)
	if err == nil {
		a.seen(h.AgentID, &h.LastSeenAt, &h.Unlinked)
	}
	return h, err
}
