package core

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
)

// AgentLinkService is the process-wide registry of live v2 agent
// links, keyed by agent_id. Handlers that need to open a yamux
// stream against a specific agent (terminal WS, file API, exec RPC,
// etc.) look up the Session here instead of hunting through some
// global map.
//
// Each registered link also carries a server-generated session_id
// that stays stable for the lifetime of the underlying yamux session.
// HTTP handlers and RPC plumbing thread this id through into the
// StreamHeader so every log line on both sides of the wire can be
// grouped by `link_session_id`.
//
// All mutations are serialised by a single RWMutex; reads go
// through RLock so a busy "list agents" handler doesn't starve
// links being registered.
type AgentLinkService struct {
	mu    sync.RWMutex
	links map[string]*linkRecord

	// Multi-replica hooks (#425), nil on a single server. presence
	// hears every register / unregister so the shared presence table
	// knows which replica holds each agent; remote resolves agents
	// whose link another replica holds.
	presence LinkPresence
	remote   RemoteLinks

	// tracked are the credentials live links were let in with
	// (agent_link_revoke.go), by a per-link id.
	tracked   map[uint64]*trackedLink
	trackedID uint64

	displacedLinks displacedLinks // link_displaced.go
	rates          linkRates      // link_traffic.go
}

// LinkPresence hears this replica's link registrations (#425).
type LinkPresence interface {
	Registered(agentID, sessionID string, peer LinkPeer)
	Unregistered(agentID, sessionID string)
}

// RemoteLinks resolves agents whose link another replica holds (#425).
type RemoteLinks interface {
	// Lookup returns a remote session for agentID (streams forwarded
	// to the owning replica) and that link's session id.
	Lookup(agentID string) (sess *link.Session, sessionID string, ok bool)
	// RemoteIDs lists the agents other live replicas hold.
	RemoteIDs() []string
}

// SetCluster attaches the multi-replica hooks. Call once at startup,
// before links register.
func (s *AgentLinkService) SetCluster(p LinkPresence, r RemoteLinks) {
	s.mu.Lock()
	s.presence, s.remote = p, r
	s.mu.Unlock()
}

// linkRecord bundles a live agent Session with its server-generated
// session_id and connect timestamp. Stored by value through a
// pointer so concurrent readers and a single writer can share it
// without copying.
type linkRecord struct {
	sess        *link.Session
	sessionID   string
	connectedAt time.Time
	peer        LinkPeer
}

// NewAgentLinkService returns an empty registry.
func NewAgentLinkService() *AgentLinkService {
	return &AgentLinkService{links: make(map[string]*linkRecord)}
}

// Register installs sess under agentID and returns the freshly
// generated session_id together with any prior *Session that the
// caller is responsible for Close()-ing. Reconnect-before-old-died
// races resolve to "second login wins"; the displaced session is
// returned (non-nil) so the caller can tear it down.
func (s *AgentLinkService) Register(agentID string, sess *link.Session) (sessionID string, displaced *link.Session) {
	return s.RegisterPeer(agentID, sess, LinkPeer{})
}

// RegisterPeer is Register that also knows where the link comes from.
func (s *AgentLinkService) RegisterPeer(agentID string, sess *link.Session, peer LinkPeer) (sessionID string, displaced *link.Session) {
	rec := &linkRecord{
		sess:        sess,
		sessionID:   newLinkSessionID(),
		connectedAt: time.Now().UTC(),
		peer:        peer,
	}
	if sess != nil {
		sess.SetLinkSessionID(rec.sessionID)
	}
	s.mu.Lock()
	prev := s.links[agentID]
	s.links[agentID] = rec
	presence := s.presence
	s.mu.Unlock()
	if presence != nil {
		presence.Registered(agentID, rec.sessionID, peer)
	}
	if prev != nil {
		displaced = prev.sess
		s.displaced(agentID, prev, peer)
	}
	return rec.sessionID, displaced
}

// Unregister removes agentID, but only if the currently registered
// session is `sess`. Compare-and-delete avoids a reconnect-displacement
// race: when a second Register replaces the entry and the displaced
// session's deferred Unregister fires later, we must not remove the
// new live entry. Safe to call on an id that isn't in the registry.
// Does NOT Close the session — the caller owns its lifecycle.
func (s *AgentLinkService) Unregister(agentID string, sess *link.Session) {
	s.mu.Lock()
	var removed string
	if rec, ok := s.links[agentID]; ok && rec.sess == sess {
		delete(s.links, agentID)
		removed = rec.sessionID
	}
	presence := s.presence
	s.mu.Unlock()
	if presence != nil && removed != "" {
		presence.Unregistered(agentID, removed)
	}
}

// CloseIfConnectedBefore closes this replica's link for agentID when
// it was registered before t: the agent reconnected (to another
// replica, from newer) at t and the old link only lingers until its keepalive
// fails. Its handler's deferred Unregister then removes it.
func (s *AgentLinkService) CloseIfConnectedBefore(agentID string, t time.Time, newer LinkPeer) {
	s.mu.RLock()
	rec, ok := s.links[agentID]
	s.mu.RUnlock()
	if ok && rec.connectedAt.Before(t) {
		s.displaced(agentID, rec, newer)
		_ = rec.sess.Close()
	}
}

// GetLocal is Get limited to links this replica holds. The replica
// channel serves forwarded streams from it, so a stale presence row
// can never bounce a stream back and forth.
func (s *AgentLinkService) GetLocal(agentID string) (sess *link.Session, sessionID string, ok bool) {
	s.mu.RLock()
	rec, ok := s.links[agentID]
	s.mu.RUnlock()
	if !ok {
		return nil, "", false
	}
	return rec.sess, rec.sessionID, true
}

// remoteLookup resolves agentID on another replica, if any.
func (s *AgentLinkService) remoteLookup(agentID string) (*link.Session, string, bool) {
	s.mu.RLock()
	remote := s.remote
	s.mu.RUnlock()
	if remote == nil {
		return nil, "", false
	}
	return remote.Lookup(agentID)
}

// Get looks up the session for agentID. The bool return
// distinguishes "no agent with that id" from "registered agent but
// nil session" (which should never happen, but defend).
//
// With several replicas (#425) an agent whose link another replica
// holds resolves to a remote session: its streams are forwarded to
// that replica.
func (s *AgentLinkService) Get(agentID string) (*link.Session, bool) {
	sess, _, ok := s.GetWithSessionID(agentID)
	return sess, ok
}

// GetWithSessionID is the variant CallAgentRPC uses: returns both
// the live Session and its server-generated id in one lookup so the
// per-call log line and the StreamHeader can carry the same value
// without a second lock acquisition.
func (s *AgentLinkService) GetWithSessionID(agentID string) (sess *link.Session, sessionID string, ok bool) {
	if sess, sessionID, ok = s.GetLocal(agentID); ok {
		// A link being handed over (#438) refuses new streams; with
		// several replicas the agent is reached where it reconnects.
		if !sess.Moving() {
			return sess, sessionID, true
		}
		if rs, rid, rok := s.remoteLookup(agentID); rok {
			return rs, rid, true
		}
		return sess, sessionID, true
	}
	return s.remoteLookup(agentID)
}

// mover is optionally implemented by RemoteLinks: whether a draining
// replica is handing agentID's link over (#438).
type mover interface {
	MovingAgent(agentID string) bool
}

// Moving reports whether agentID's link is being handed over by a
// draining server (#438), here or, with several replicas, on another
// replica: a stream to it that just broke was cut by the move.
func (s *AgentLinkService) Moving(agentID string) bool {
	if sess, _, ok := s.GetLocal(agentID); ok && sess.Moving() {
		return true
	}
	s.mu.RLock()
	m, ok := s.remote.(mover)
	s.mu.RUnlock()
	return ok && m.MovingAgent(agentID)
}

// SessionIDFor returns just the session_id for agentID. Empty when
// the agent isn't registered. Cheap for handlers that only need the
// id for a log line.
func (s *AgentLinkService) SessionIDFor(agentID string) string {
	_, id, _ := s.GetWithSessionID(agentID)
	return id
}

// All returns a defensive copy of this replica's registry (remote
// links are not included). Callers iterate
// the returned map freely; mutating it doesn't affect the
// registry.
func (s *AgentLinkService) All() map[string]*link.Session {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]*link.Session, len(s.links))
	for k, v := range s.links {
		out[k] = v.sess
	}
	return out
}

// CloseAll closes every registered session and empties the registry.
// Server shutdown calls this before http.Server.Shutdown so the
// hijacked-WS accept loops in handler_agent_link_v2 unblock —
// otherwise the 30s grace window expires waiting on yamux Accepts
// that nothing else would ever unblock. Idempotent.
func (s *AgentLinkService) CloseAll() {
	s.mu.Lock()
	links := s.links
	s.links = make(map[string]*linkRecord)
	s.mu.Unlock()
	for _, rec := range links {
		_ = rec.sess.Close()
	}
}

// Count returns the number of live links this replica holds.
func (s *AgentLinkService) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.links)
}

// IDs returns a snapshot of every agent_id with a live link. Cheap
// alternative to All() when callers only need the set of identifiers
// — typically to build a `map[string]bool` for SQL-result intersection
// (the "is this row's agent actually live right now?" check the
// sessions handler uses to filter audit-tail rows out of the live
// view).
//
// With several replicas (#425) it covers every live replica.
func (s *AgentLinkService) IDs() []string {
	s.mu.RLock()
	out := make([]string, 0, len(s.links))
	for k := range s.links {
		out = append(out, k)
	}
	remote := s.remote
	s.mu.RUnlock()
	if remote == nil {
		return out
	}
	seen := make(map[string]struct{}, len(out))
	for _, id := range out {
		seen[id] = struct{}{}
	}
	for _, id := range remote.RemoteIDs() {
		if _, dup := seen[id]; !dup {
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}
	return out
}

// newLinkSessionID returns a 16-hex-char (8 byte) random id used to
// identify a single agent link instance in logs. Long enough that
// short-lived reconnects don't collide; short enough to fit on one
// log line. Not a wire identifier — never authenticates anything.
func newLinkSessionID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "0000000000000000"
	}
	return hex.EncodeToString(b[:])
}
