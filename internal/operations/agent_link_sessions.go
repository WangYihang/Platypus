package operations

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// liveSessions are the rows this server still has to close, with the end of
// their link; zero while it is up.
type liveSessions struct {
	mu   sync.Mutex
	ends map[string]time.Time
}

func (s *liveSessions) begin(id string) { s.end(id, time.Time{}) }

func (s *liveSessions) end(id string, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ends == nil {
		s.ends = map[string]time.Time{}
	}
	s.ends[id] = at
}

func (s *liveSessions) closed(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.ends, id)
}

// take returns the rows by the time of their end, those of links that are
// still up with now, and forgets them.
func (s *liveSessions) take(now time.Time) []storage.SessionEnd {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]storage.SessionEnd, 0, len(s.ends))
	for id, at := range s.ends {
		if at.IsZero() {
			at = now
		}
		out = append(out, storage.SessionEnd{ID: id, At: at})
	}
	s.ends = nil
	slices.SortFunc(out, func(a, b storage.SessionEnd) int { return cmp.Or(a.At.Compare(b.At), cmp.Compare(a.ID, b.ID)) })
	return out
}

// EndSessions closes the sessions of this server that are still open in the
// database, all together. It is for the end of a drain.
func (s *Service) EndSessions(ctx context.Context) error {
	ends := s.sessions.take(time.Now().UTC())
	if len(ends) == 0 {
		return nil
	}
	n, err := s.db.Sessions().End(ctx, ends)
	log.L.Info("link.session_records.closed", "count", n, "of", len(ends))
	return err
}

// startLiveSession records the link as a session of the host, for its tabs and
// the sessions list, and the address it came from. It returns "" when the host
// has no row yet or the insert failed; the heartbeat tries again.
func (l *AgentLink) startLiveSession(parent context.Context, peer AgentLinkPeer) string {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	host, err := l.s.db.Hosts().GetByAgentID(ctx, l.agent.AgentID)
	if err != nil {
		if !errors.Is(err, storage.ErrNotFound) && parent.Err() == nil {
			log.Warn("agent link: lookup host for session insert (agent=%s): %v", l.agent.AgentID, err)
		}
		return ""
	}
	sess := &storage.Session{
		ID: uuid.NewString(), ProjectID: l.agent.ProjectID, IngressAddr: peer.IngressAddr,
		HostID: host.ID, RemoteAddr: peer.RemoteAddr, Version: "v2", ConnectedAt: time.Now().UTC(),
	}
	l.s.sessions.begin(sess.ID)
	if err := l.s.db.Sessions().Insert(ctx, sess); err != nil {
		if storage.NotStored(err) {
			l.s.sessions.closed(sess.ID)
		} else { // the end of the drain closes it, if it is there
			l.s.sessions.end(sess.ID, time.Now().UTC())
		}
		if parent.Err() != nil {
			return "" // the link ended, or the server stops
		}
		log.Warn("agent link: insert session (agent=%s host=%s): %v", l.agent.AgentID, host.ID, err)
		return ""
	}
	if egress := stripRemotePort(peer.RemoteAddr); egress != "" {
		if err := l.s.db.Hosts().SetEgressIP(ctx, host.ID, egress); err != nil && !errors.Is(err, storage.ErrNotFound) {
			log.Debug("agent link: set egress ip (host=%s): %v", host.ID, err)
		}
	}
	l.recordAgentEvent(ctx, activity.Input{
		ActorIP: peer.ClientIP, ActorUA: peer.UserAgent, Action: "session.start",
		TargetLabel: host.ID, SessionID: sess.ID, At: sess.ConnectedAt,
	})
	return sess.ID
}

// endLiveSession stamps the session's disconnect, also when ctx has ended. In a
// drain, when all links end, EndSessions does it for all: one by one they
// wait too long for the database.
func (l *AgentLink) endLiveSession(ctx context.Context, sessionID string) {
	closedAt := time.Now().UTC()
	l.s.sessions.end(sessionID, closedAt)
	if drain.FromContext(ctx).Draining() {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := l.s.db.Sessions().MarkDisconnected(ctx, sessionID); err != nil {
		log.L.Warn("link.session_record.close_failed", "session_record_id", sessionID, "error", err.Error())
		return
	}
	l.s.sessions.closed(sessionID)
	log.L.Info("link.session_record.closed", "session_record_id", sessionID)
	l.recordAgentEvent(ctx, activity.Input{Action: "session.end", SessionID: sessionID, At: closedAt})
}
