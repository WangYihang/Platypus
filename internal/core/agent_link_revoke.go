package core

import (
	"io"
	"time"
)

// Revoking an agent's access ends its live link at once, on whichever
// replica holds it: revoking the certificate it connected with,
// rejecting or archiving its host. The database change alone only
// stops the next connect.

// LinkCredential is what a live link was let in with: the agent, its
// project and the serial, key and expiry of the certificate it proved.
type LinkCredential struct {
	AgentID   string
	ProjectID string
	Serial    int64
	// Key is that certificate's public key as pki.PublicKeyPEM writes it.
	Key string
	// NotAfter is when that certificate expires; zero when unknown.
	NotAfter time.Time
}

type trackedLink struct {
	cred   LinkCredential
	closer io.Closer
}

// RevocationRelay tells the other replicas about a revocation, so
// they close the links they hold. The cluster node implements
// it next to LinkPresence; nil on a single server.
type RevocationRelay interface {
	AgentRevoked(agentID string)
	CertRevoked(projectID string, serial int64, agentID string)
}

// Track records the credential of a live link and the closer that
// ends it (the link's connection), until the returned func runs.
func (s *AgentLinkService) Track(cred LinkCredential, closer io.Closer) (untrack func()) {
	s.mu.Lock()
	if s.tracked == nil {
		s.tracked = map[uint64]*trackedLink{}
	}
	s.trackedID++
	id := s.trackedID
	s.tracked[id] = &trackedLink{cred: cred, closer: closer}
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		delete(s.tracked, id)
		s.mu.Unlock()
	}
}

// Tracked lists the credentials of this replica's tracked links.
func (s *AgentLinkService) Tracked() []LinkCredential {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]LinkCredential, 0, len(s.tracked))
	for _, t := range s.tracked {
		out = append(out, t.cred)
	}
	return out
}

// relay returns the cluster's revocation relay, if any.
func (s *AgentLinkService) relay() RevocationRelay {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, _ := s.presence.(RevocationRelay)
	return r
}

// RevokeAgent closes agentID's links here and on every other replica.
func (s *AgentLinkService) RevokeAgent(agentID string) {
	if agentID == "" {
		return
	}
	s.CloseAgentLocal(agentID)
	if r := s.relay(); r != nil {
		r.AgentRevoked(agentID)
	}
}

// RevokeCert closes the links that proved certificate serial of
// projectID, here and on every other replica. agentID, the agent the
// certificate was issued to, also has its link closed when that link's
// certificate is unknown (it was not tracked).
func (s *AgentLinkService) RevokeCert(projectID string, serial int64, agentID string) {
	s.CloseCertLocal(projectID, serial, agentID)
	if r := s.relay(); r != nil {
		r.CertRevoked(projectID, serial, agentID)
	}
}

// CloseAgentLocal closes every link of agentID this replica holds and
// returns how many it closed.
func (s *AgentLinkService) CloseAgentLocal(agentID string) int {
	return s.closeLocal(agentID, func(c LinkCredential) bool { return c.AgentID == agentID })
}

// CloseCertLocal closes the links this replica holds that proved
// certificate serial of projectID, and agentID's link if its
// certificate is unknown. It returns how many it closed.
func (s *AgentLinkService) CloseCertLocal(projectID string, serial int64, agentID string) int {
	return s.closeLocal(agentID, func(c LinkCredential) bool {
		return c.ProjectID == projectID && c.Serial == serial
	})
}

// closeLocal closes the tracked links match selects, and the
// registered link of agentID when no tracked link of that agent is
// known (a link registered without Track).
func (s *AgentLinkService) closeLocal(agentID string, match func(LinkCredential) bool) int {
	var closers []io.Closer
	agentTracked := false
	s.mu.RLock()
	for _, t := range s.tracked {
		if t.cred.AgentID == agentID {
			agentTracked = true
		}
		if match(t.cred) {
			closers = append(closers, t.closer)
		}
	}
	if rec, ok := s.links[agentID]; ok && !agentTracked && agentID != "" {
		closers = append(closers, rec.sess)
	}
	s.mu.RUnlock()
	for _, c := range closers {
		_ = c.Close()
	}
	return len(closers)
}
