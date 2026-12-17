package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// wsTicketBackend issues and redeems WebSocket tickets: in memory on a
// single server (wsTicketStore), in the database with several replicas
// (dbTicketStore).
type wsTicketBackend interface {
	Issue() string
	IssueFor(p *Principal) string
	Consume(t string) bool
	ConsumePrincipal(t string) (*Principal, bool)
	ForgetToken(tokenID string)
	ForgetUser(userID string)
}

// wsTicketTTL is how long a freshly-issued ticket remains valid. Short enough
// that a leaked ticket is useless minutes later; long enough that normal
// "click Terminal → WS opens" flows never time out.
const wsTicketTTL = 60 * time.Second

// wsTicketStore is a one-shot, short-lived ticket issuer for WebSocket auth.
// Browsers cannot set arbitrary headers on WebSocket upgrade requests, so we
// offer a ticket-in-query-string alternative to Bearer headers. Tickets are:
//
//   - random 32-byte hex strings (64 chars)
//   - valid for wsTicketTTL
//   - one-shot (Consume deletes on success)
//   - stored in memory on a single server; dbTicketStore shares them
//     between replicas (#425)
//
// The zero value is NOT usable — use newWSTicketStore.
type wsTicketStore struct {
	mu      sync.Mutex
	tickets map[string]wsTicket
}

// wsTicket is one issued ticket: when it expires and whom it was
// issued to (nil for the legacy single-secret token, which names no
// user). The /notify socket scopes per-project events by it.
type wsTicket struct {
	exp       time.Time
	principal *Principal
}

func newWSTicketStore() *wsTicketStore {
	return &wsTicketStore{tickets: map[string]wsTicket{}}
}

// Issue mints a new ticket and records its expiry. Expired entries are
// opportunistically swept on each Issue call, which is cheap enough for the
// single-operator C2 workload (ticket store rarely exceeds single digits).
func (s *wsTicketStore) Issue() string {
	return s.IssueFor(nil)
}

// IssueFor is Issue for a ticket that carries the principal it was
// issued to.
func (s *wsTicketStore) IssueFor(p *Principal) string {
	t := generateRandomHex(32)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tickets[t] = wsTicket{exp: time.Now().Add(wsTicketTTL), principal: p}
	now := time.Now()
	for k, tk := range s.tickets {
		if now.After(tk.exp) {
			delete(s.tickets, k)
		}
	}
	return t
}

// Consume validates a ticket, deletes it, and reports whether it was valid
// and unexpired. Returns false for unknown, empty, expired, or already-used
// tickets — i.e. the caller can treat false as "reject with 401" without
// discriminating further.
func (s *wsTicketStore) Consume(t string) bool {
	_, ok := s.ConsumePrincipal(t)
	return ok
}

// ConsumePrincipal is Consume that also returns the principal the
// ticket was issued to (nil for a legacy-token ticket).
func (s *wsTicketStore) ConsumePrincipal(t string) (*Principal, bool) {
	if t == "" {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tk, ok := s.tickets[t]
	if !ok {
		return nil, false
	}
	delete(s.tickets, t)
	if !time.Now().Before(tk.exp) {
		return nil, false
	}
	return tk.principal, true
}

// forget drops every outstanding ticket whose principal match selects,
// so a ticket minted before a revocation cannot open a socket after
// it. Legacy-token tickets (nil principal) are never matched.
func (s *wsTicketStore) forget(match func(*Principal) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, tk := range s.tickets {
		if tk.principal != nil && match(tk.principal) {
			delete(s.tickets, k)
		}
	}
}

// ForgetToken drops the tickets minted with tokenID.
func (s *wsTicketStore) ForgetToken(tokenID string) {
	s.forget(func(p *Principal) bool { return p.TokenID == tokenID })
}

// ForgetUser drops the tickets minted for userID.
func (s *wsTicketStore) ForgetUser(userID string) {
	s.forget(func(p *Principal) bool { return p.UserID == userID })
}

// expireTicket is a test hook that rewinds a ticket's expiry to the past.
// Production code never calls this.
func (s *wsTicketStore) expireTicket(t string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if tk, ok := s.tickets[t]; ok {
		tk.exp = time.Now().Add(-time.Hour)
		s.tickets[t] = tk
	}
}

// dbTicketStore keeps tickets in the ws_tickets table, by SHA-256, so
// every replica can redeem them (#425). Same rules as wsTicketStore.
type dbTicketStore struct {
	db  *storage.DB
	now func() time.Time
}

func newDBTicketStore(db *storage.DB) *dbTicketStore {
	return &dbTicketStore{db: db, now: time.Now}
}

func ticketHash(t string) string {
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:])
}

func (s *dbTicketStore) Issue() string { return s.IssueFor(nil) }

func (s *dbTicketStore) IssueFor(p *Principal) string {
	t := generateRandomHex(32)
	var tokenID, userID, principal string
	if p != nil {
		tokenID, userID = p.TokenID, p.UserID
		if b, err := json.Marshal(p); err == nil {
			principal = string(b)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.db.WSTickets().Insert(ctx, ticketHash(t), tokenID, userID, principal, s.now().Add(wsTicketTTL)); err != nil {
		log.L.Error("ws ticket: store", "error", err.Error())
		return generateRandomHex(32) // a ticket that redeems nowhere
	}
	return t
}

func (s *dbTicketStore) Consume(t string) bool {
	_, ok := s.ConsumePrincipal(t)
	return ok
}

func (s *dbTicketStore) ConsumePrincipal(t string) (*Principal, bool) {
	if t == "" {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	raw, ok, err := s.db.WSTickets().Consume(ctx, ticketHash(t), s.now())
	if err != nil || !ok {
		return nil, false
	}
	if raw == "" {
		return nil, true
	}
	var p Principal
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return nil, false
	}
	return &p, true
}

func (s *dbTicketStore) ForgetToken(tokenID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.db.WSTickets().DeleteByToken(ctx, tokenID)
}

func (s *dbTicketStore) ForgetUser(userID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.db.WSTickets().DeleteByUser(ctx, userID)
}
