package api

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"gopkg.in/olahol/melody.v1"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/optoken"
)

// Event is one /notify frame: {"type": ..., "data": ...}.
type Event struct {
	Type string `json:"type"`
	Data any    `json:"data"`
}

// NotifyScope says who may receive a /notify event. The zero value is
// invalid and is never delivered, so an event cannot reach everyone
// by omission: a producer picks ProjectScope or NoProjectDataScope.
type NotifyScope struct {
	projectID     string
	hostID        string // the one host that it is about, if any
	bulkTaskID    string // the bulk task whose hosts it is about, if any
	allHosts      bool   // which host or task is not known: not for a member who sees some of the hosts
	noProjectData bool
}

// ProjectScope delivers an event about project pid to the users who
// may see it there: who hold, in that project, the permission its
// event type declares in notifyEvents (authz decides; see
// NotifyVisibility).
//
// Its data says at most that something in the project changed. What tells more
// is HostScope or BulkTaskScope: a member may see only some of the hosts.
func ProjectScope(pid string) NotifyScope { return NotifyScope{projectID: pid} }

// HostScope is ProjectScope for an event about one host, for those who may see
// that host.
func HostScope(pid, hostID string) NotifyScope {
	return NotifyScope{projectID: pid, hostID: hostID, allHosts: hostID == ""}
}

// BulkTaskScope is ProjectScope for an event about a bulk task, for those who may
// see one of its hosts.
func BulkTaskScope(pid, taskID string) NotifyScope {
	return NotifyScope{projectID: pid, bulkTaskID: taskID, allHosts: taskID == ""}
}

// NoProjectDataScope delivers an event to every live /notify
// connection, legacy server-secret connections included. Only for
// payloads that carry no project data: Publish refuses one whose data
// has a "project_id" field.
func NoProjectDataScope() NotifyScope { return NotifyScope{noProjectData: true} }

func (s NotifyScope) valid() bool { return (s.projectID != "") != s.noProjectData }

// notifyEvents has every /notify event and the permission in the project that
// receiving it needs, that of the route it refreshes. "" is an event without
// data of a project. Publish drops an event that is not listed, or sent with
// the other kind of scope, so a new one must be declared here.
var notifyEvents = map[string]authz.Action{ // type -> permission
	HostListNotifyEvent:          authz.HostsRead,
	HostOnlineNotifyEvent:        authz.HostsRead,
	EventTypeFileTransferUpdated: authz.FilesRead,
	BulkTaskNotifyEvent:          authz.HostsRead,
	AlertsNotifyEvent:            authz.HostsRead,
	InspectionsNotifyEvent:       authz.HostsRead,
	HostActNotifyEvent:           authz.ActivityRead,
	HostActEndedNotifyEvent:      authz.ActivityRead,
}

// NotifyPublisher sends /notify events; *NotifyHub in production.
type NotifyPublisher interface {
	Publish(scope NotifyScope, eventType string, data any)
}

// PrincipalRefresher re-reads a principal's session from storage: ok is
// false once its token is revoked or expired or its user is gone, and
// the returned principal carries the user's current role.
// TokenVerifier.Refresh in production.
type PrincipalRefresher func(ctx context.Context, p *Principal) (*Principal, bool)

// notifyPrincipalKey is the melody session key holding the *Principal
// a /notify connection authenticated as. Absent for the legacy
// single-secret token, which names no user.
const notifyPrincipalKey = "platypus.notify.principal"

// notifyClientKey holds the address that the connection came from.
const notifyClientKey = "platypus.notify.client"

// Defaults for NotifyHub: how long a session check is reused, and how
// often every socket is re-checked when no event is flowing.
const (
	notifySessionCacheTTL = 5 * time.Second
	notifySweepInterval   = 15 * time.Second
)

// NotifyHub owns the /notify socket. Publish sends an event only to
// connections that may see it, and checks their session first (cached for a
// few seconds): one that was revoked or expired is closed. The role is the
// user's current one, not that of the connect.
type NotifyHub struct {
	ws      *melody.Melody
	canRead ProjectReadCheck
	refresh PrincipalRefresher
	ttl     time.Duration
	now     func() time.Time

	mu       sync.Mutex
	sessions map[*melody.Session]bool // value: closed by us
	checked  map[string]notifyCheck   // by token id and secret

	// onPublish hears every event Publish sends, so the cluster bus
	// can deliver it to browsers connected to the other replicas.
	onPublish []func(RelayedEvent)
}

// RelayedEvent is a /notify event as it travels between replicas.
type RelayedEvent struct {
	ProjectID     string          `json:"project_id,omitempty"`
	HostID        string          `json:"host_id,omitempty"`
	BulkTaskID    string          `json:"bulk_task_id,omitempty"`
	AllHosts      bool            `json:"all_hosts,omitempty"`
	NoProjectData bool            `json:"no_project_data,omitempty"`
	Type          string          `json:"type"`
	Data          json.RawMessage `json:"data"`
}

// OnPublish adds fn to the listeners of every Publish. Register at
// startup.
func (h *NotifyHub) OnPublish(fn func(RelayedEvent)) {
	h.onPublish = append(h.onPublish, fn)
}

// PublishRelayed delivers an event another replica published to this
// replica's connections, under the same scope rules, without relaying
// it further.
func (h *NotifyHub) PublishRelayed(ev RelayedEvent) {
	scope := NotifyScope{projectID: ev.ProjectID, hostID: ev.HostID, bulkTaskID: ev.BulkTaskID, allHosts: ev.AllHosts}
	if ev.NoProjectData {
		scope = NoProjectDataScope()
	}
	h.PublishLocal(scope, ev.Type, ev.Data)
}

type notifyCheck struct {
	p  *Principal // current principal; nil when !ok
	ok bool
	at time.Time
}

// NewNotifyHub builds the /notify hub. canRead decides project events
// (NotifyVisibility); refresh re-validates sessions
// (TokenVerifier.Refresh).
func NewNotifyHub(canRead ProjectReadCheck, refresh PrincipalRefresher) *NotifyHub {
	h := &NotifyHub{
		ws: melody.New(), canRead: canRead, refresh: refresh,
		ttl: notifySessionCacheTTL, now: time.Now,
		sessions: map[*melody.Session]bool{},
		checked:  map[string]notifyCheck{},
	}
	// Events are small JSON blobs, but pin the cap explicitly so we
	// don't silently sit on melody's 512-byte default. Ping/pong
	// defaults (54 s / 60 s) are kept so dead connections behind
	// firewalls get reaped.
	h.ws.Config.MaxMessageSize = 64 * 1024
	h.ws.HandleConnect(func(s *melody.Session) {
		h.mu.Lock()
		h.sessions[s] = false
		h.mu.Unlock()
		log.Info("Notify client connected from: %s", s.Request.RemoteAddr)
	})
	h.ws.HandleMessage(func(s *melody.Session, msg []byte) {
		// no-op: notify is one-way (server → client)
	})
	h.ws.HandleDisconnect(func(s *melody.Session) {
		h.mu.Lock()
		delete(h.sessions, s)
		h.mu.Unlock()
		log.Info("Notify client disconnected from: %s", s.Request.RemoteAddr)
	})
	return h
}

// Len is the number of open /notify connections.
func (h *NotifyHub) Len() int { return h.ws.Len() }

// handle upgrades an authenticated request (wsAuthMiddleware ran)
// and remembers its principal, if any.
func (h *NotifyHub) handle(c *gin.Context) {
	var keys map[string]any
	if p, ok := PrincipalFromContext(c); ok && p != nil {
		// Its ticket may be older than what ended the access.
		if _, ok := h.current(c.Request.Context(), p); !ok {
			writeCode(c, apierror.CodeUnauthenticated, "sign in again")
			return
		}
		keys = map[string]any{notifyPrincipalKey: p, notifyClientKey: c.ClientIP()}
	}
	_ = h.ws.HandleRequestWithKeys(c.Writer, c.Request, keys)
}

// CloseMoved closes every /notify socket with the drain close reason
// when the server stops; the Web UI reconnects through the load
// balancer to another replica.
func (h *NotifyHub) CloseMoved() {
	_ = h.ws.CloseWithMsg(melody.FormatCloseMessage(drain.CloseCode, drain.CloseReason))
}

// notifySessionPrincipal returns the principal a /notify session
// authenticated as, or nil.
func notifySessionPrincipal(s *melody.Session) *Principal {
	if s == nil {
		return nil
	}
	v, ok := s.Get(notifyPrincipalKey)
	if !ok {
		return nil
	}
	p, _ := v.(*Principal)
	return p
}

// Publish sends one event to the connections scope allows. A
// malformed scope, an undeclared event type, or project data under
// NoProjectDataScope is logged and dropped.
func (h *NotifyHub) Publish(scope NotifyScope, eventType string, data any) {
	if !h.PublishLocal(scope, eventType, data) || len(h.onPublish) == 0 {
		return
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return
	}
	ev := RelayedEvent{ProjectID: scope.projectID, HostID: scope.hostID, BulkTaskID: scope.bulkTaskID, AllHosts: scope.allHosts, NoProjectData: scope.noProjectData, Type: eventType, Data: raw}
	for _, fn := range h.onPublish {
		fn(ev)
	}
}

// PublishLocal is Publish limited to this replica's connections: for
// events every replica produces on its own (the host-list notifier
// polls the shared database on each replica). It reports whether the
// event was valid.
func (h *NotifyHub) PublishLocal(scope NotifyScope, eventType string, data any) bool {
	msg, ok := h.encode(scope, eventType, data)
	if !ok {
		return false
	}
	ctx := context.Background()
	need := notifyEvents[eventType]
	decided := map[*Principal]bool{} // one lookup per user per event
	for _, s := range h.openSessions() {
		if !h.allowed(ctx, s, scope, need, decided) {
			continue
		}
		_ = s.Write(msg)
	}
	return true
}

// encode validates scope against the event registry and marshals the
// frame.
func (h *NotifyHub) encode(scope NotifyScope, eventType string, data any) ([]byte, bool) {
	need, known := notifyEvents[eventType]
	if !known || !scope.valid() || (need != "") != (scope.projectID != "") {
		log.L.Error("notify: dropped event with missing or wrong scope", "type", eventType)
		return nil, false
	}
	msg, err := json.Marshal(Event{Type: eventType, Data: data})
	if err != nil {
		log.L.Error("notify: marshal event", "type", eventType, "error", err.Error())
		return nil, false
	}
	if scope.noProjectData && carriesProjectID(msg) {
		log.L.Error("notify: dropped unscoped event carrying project data", "type", eventType)
		return nil, false
	}
	return msg, true
}

// carriesProjectID reports whether an encoded Event's data object has
// a project_id field.
func carriesProjectID(msg []byte) bool {
	var ev struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	if json.Unmarshal(msg, &ev) != nil {
		return false
	}
	_, ok := ev.Data["project_id"]
	return ok
}

// allowed decides one delivery. A legacy (user-less) connection gets
// only NoProjectDataScope events; a user's connection must still hold
// a live session (else it is closed) and, for a project event, the
// event's permission need in the project.
func (h *NotifyHub) allowed(ctx context.Context, s *melody.Session, scope NotifyScope, need authz.Action, decided map[*Principal]bool) bool {
	p := notifySessionPrincipal(s)
	if p == nil {
		return scope.noProjectData
	}
	cur := h.stillOpen(ctx, s, p)
	if cur == nil {
		return false
	}
	if scope.noProjectData {
		return true
	}
	can, seen := decided[cur]
	if !seen {
		can = h.canRead != nil && h.canRead(ctx, cur, scope, need)
		decided[cur] = can
	}
	return can
}

// stillOpen returns the live principal of s, which connected as p. It closes s
// and returns nil if the session is over, or if the token may no longer be used
// from where s came from: two connections with one token may differ in that.
func (h *NotifyHub) stillOpen(ctx context.Context, s *melody.Session, p *Principal) *Principal {
	cur, ok := h.current(ctx, p)
	if ok {
		client, _ := s.Get(notifyClientKey)
		from, _ := client.(string)
		ok = optoken.AllowsFrom(cur.Addresses, from)
	}
	if !ok {
		h.closeSession(s)
		return nil
	}
	return cur
}

// current returns p's live principal, re-reading the session when the
// cached check is older than the TTL.
func (h *NotifyHub) current(ctx context.Context, p *Principal) (*Principal, bool) {
	now, key := h.now(), p.TokenID+" "+p.Secret
	h.mu.Lock()
	c, hit := h.checked[key]
	h.mu.Unlock()
	if hit && now.Sub(c.at) < h.ttl {
		return c.p, c.ok
	}
	var cur *Principal
	ok := false
	if h.refresh != nil && p.TokenID != "" {
		cur, ok = h.refresh(ctx, p)
		ok = ok && !cur.MustSetUp // like every other way in, see admit
	}
	if !ok {
		cur = nil
	}
	if ctx.Err() != nil {
		return cur, ok // who asked has left, which says nothing about the session
	}
	h.mu.Lock()
	h.checked[key] = notifyCheck{p: cur, ok: ok, at: now}
	h.mu.Unlock()
	return cur, ok
}

// openSessions snapshots the connections not yet closed by the hub.
func (h *NotifyHub) openSessions() []*melody.Session {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]*melody.Session, 0, len(h.sessions))
	for s, closed := range h.sessions {
		if !closed {
			out = append(out, s)
		}
	}
	return out
}

// closeSession sends a close frame and stops all further delivery to
// s, even if the client never completes the close handshake.
func (h *NotifyHub) closeSession(s *melody.Session) {
	h.mu.Lock()
	if _, open := h.sessions[s]; open {
		h.sessions[s] = true
	}
	h.mu.Unlock()
	_ = s.Close()
}

// recheck re-validates the user connections match selects, bypassing
// the cache, and closes those whose session is no longer valid.
func (h *NotifyHub) recheck(match func(*Principal) bool) {
	ctx := context.Background()
	h.mu.Lock()
	for id, c := range h.checked {
		if c.p == nil || match(c.p) {
			delete(h.checked, id)
		}
	}
	h.mu.Unlock()
	for _, s := range h.openSessions() {
		p := notifySessionPrincipal(s)
		if p == nil || !match(p) {
			continue
		}
		h.stillOpen(ctx, s, p)
	}
}

// ForgetToken drops the cached check for one token and closes its
// sockets if it is no longer valid. Wired to TokenVerifier.Invalidate
// (logout, session and PAT revocation, password change).
func (h *NotifyHub) ForgetToken(tokenID string) {
	h.recheck(func(p *Principal) bool { return p.TokenID == tokenID })
}

// ForgetUser drops the cached checks for one user's tokens and closes
// the sockets that are no longer valid; the rest pick up the user's
// new role on their next event. Wired to TokenVerifier.InvalidateUser
// (admin user update and delete).
func (h *NotifyHub) ForgetUser(userID string) {
	h.recheck(func(p *Principal) bool { return p.UserID == userID })
}

// Run re-checks every connection's session each sweep interval, so a
// socket whose session lapsed (expiry, a revocation this node was not
// told about) is closed even when no event is flowing.
func (h *NotifyHub) Run(ctx context.Context) {
	t := time.NewTicker(notifySweepInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			h.sweep(ctx)
		}
	}
}

func (h *NotifyHub) sweep(ctx context.Context) {
	for _, s := range h.openSessions() {
		if p := notifySessionPrincipal(s); p != nil {
			h.stillOpen(ctx, s, p)
		}
	}
}
