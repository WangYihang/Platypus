package authn

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Tickets issues and redeems WebSocket tickets: in memory on a
// single server (MemoryTickets), in the database with several replicas
// (dbTickets).
type Tickets interface {
	Issue() string
	IssueFor(p *Principal) string
	Consume(t string) bool
	ConsumePrincipal(t string) (*Principal, bool)
	ForgetToken(tokenID string)
	ForgetUser(userID string)
	Codes
}

// Codes issues and redeems the codes that sign a command line in. They live as
// tickets do: one use, TicketTTL, and they end with the session they were
// issued to. A code is stored under another key than a ticket, so neither can
// be used as the other. data is what the code is for.
type Codes interface {
	IssueCode(p *Principal, data string) (string, error)
	ConsumeCode(code string) (p *Principal, data string, ok bool)
}

// codeKey is what a code is stored under. No ticket starts like this.
func codeKey(code string) string { return "code:" + code }

// TicketTTL is how long a freshly-issued ticket remains valid. Short enough
// that a leaked ticket is useless minutes later; long enough that normal
// "click Terminal → WS opens" flows never time out.
const TicketTTL = 60 * time.Second

// MemoryTickets issues tickets for WebSockets, as browsers cannot set a header
// there: 32 random bytes in hex, valid once and for TicketTTL, on this server
// only (dbTickets shares them between replicas). Use NewMemoryTickets, not the
// zero value.
type MemoryTickets struct {
	mu      sync.Mutex
	tickets map[string]wsTicket
}

// wsTicket is one issued ticket: when it expires and whom it was
// issued to (nil for the legacy single-secret token, which names no
// user). The /notify socket scopes per-project events by it.
type wsTicket struct {
	exp       time.Time
	principal *Principal
	data      string // of a code
}

func NewMemoryTickets() *MemoryTickets {
	return &MemoryTickets{tickets: map[string]wsTicket{}}
}

// Issue mints a new ticket and records its expiry. Expired entries are
// opportunistically swept on each Issue call, which is cheap enough for the
// single-operator C2 workload (ticket store rarely exceeds single digits).
func (s *MemoryTickets) Issue() string {
	return s.IssueFor(nil)
}

// IssueFor is Issue for a ticket that carries the principal it was
// issued to.
func (s *MemoryTickets) IssueFor(p *Principal) string {
	t := randomHex(32)
	s.put(t, wsTicket{principal: p})
	return t
}

// IssueCode implements Codes.
func (s *MemoryTickets) IssueCode(p *Principal, data string) (string, error) {
	code := rand.Text()
	s.put(codeKey(code), wsTicket{principal: p, data: data})
	return code, nil
}

func (s *MemoryTickets) put(key string, tk wsTicket) {
	now := time.Now()
	tk.exp = now.Add(TicketTTL)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tickets[key] = tk
	for k, tk := range s.tickets {
		if now.After(tk.exp) {
			delete(s.tickets, k)
		}
	}
}

// Consume validates a ticket, deletes it, and reports whether it was valid
// and unexpired. Returns false for unknown, empty, expired, or already-used
// tickets — i.e. the caller can treat false as "reject with 401" without
// discriminating further.
func (s *MemoryTickets) Consume(t string) bool {
	_, ok := s.ConsumePrincipal(t)
	return ok
}

// ConsumePrincipal is Consume that also returns the principal the
// ticket was issued to (nil for a legacy-token ticket).
func (s *MemoryTickets) ConsumePrincipal(t string) (*Principal, bool) {
	tk, ok := s.take(t)
	return tk.principal, ok
}

// ConsumeCode implements Codes.
func (s *MemoryTickets) ConsumeCode(code string) (*Principal, string, bool) {
	tk, ok := s.take(codeKey(code))
	return tk.principal, tk.data, ok
}

// take removes what is under key and returns it, if it has not expired.
func (s *MemoryTickets) take(key string) (wsTicket, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tk, ok := s.tickets[key]
	delete(s.tickets, key)
	if !ok || !time.Now().Before(tk.exp) {
		return wsTicket{}, false
	}
	return tk, true
}

// forget drops every outstanding ticket whose principal match selects,
// so a ticket minted before a revocation cannot open a socket after
// it. Legacy-token tickets (nil principal) are never matched.
func (s *MemoryTickets) forget(match func(*Principal) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, tk := range s.tickets {
		if tk.principal != nil && match(tk.principal) {
			delete(s.tickets, k)
		}
	}
}

// ForgetToken drops the tickets minted with tokenID.
func (s *MemoryTickets) ForgetToken(tokenID string) {
	s.forget(func(p *Principal) bool { return p.TokenID == tokenID })
}

// ForgetUser drops the tickets minted for userID.
func (s *MemoryTickets) ForgetUser(userID string) {
	s.forget(func(p *Principal) bool { return p.UserID == userID })
}

// ExpireForTest is a test hook that rewinds a ticket's expiry to the past.
// Production code never calls this.
func (s *MemoryTickets) ExpireForTest(t string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if tk, ok := s.tickets[t]; ok {
		tk.exp = time.Now().Add(-time.Hour)
		s.tickets[t] = tk
	}
}

// dbTickets keeps tickets in the ws_tickets table, by SHA-256, so that every
// replica can redeem them. The rules are those of MemoryTickets.
type dbTickets struct {
	db  *storage.DB
	now func() time.Time
}

func NewDBTickets(db *storage.DB) Tickets {
	return &dbTickets{db: db, now: time.Now}
}

func ticketHash(t string) string {
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:])
}

func (s *dbTickets) Issue() string { return s.IssueFor(nil) }

func (s *dbTickets) IssueFor(p *Principal) string {
	t := randomHex(32)
	var principal string
	if p != nil {
		if b, err := json.Marshal(p); err == nil { //nolint:gosec // G117: Secret is the ID of a secret
			if p.Kind == PrincipalPATKind {
				// A server that does not know the limits cannot read
				// this, instead of ignoring them.
				b = optoken.MarkFor(p.Projects.All, p.Addresses).Put(b)
			}
			principal = string(b)
		}
	}
	if err := s.insert(t, p, principal); err != nil {
		log.L.Error("ws ticket: store", "error", err.Error())
		return randomHex(32) // a ticket that redeems nowhere
	}
	return t
}

// storedCode is what the table has of a code in place of the principal.
type storedCode struct {
	Principal *Principal
	Data      string
}

// IssueCode implements Codes.
func (s *dbTickets) IssueCode(p *Principal, data string) (string, error) {
	code := rand.Text()
	raw, err := json.Marshal(storedCode{Principal: p, Data: data})
	if err != nil {
		return "", err
	}
	return code, s.insert(codeKey(code), p, string(raw))
}

func (s *dbTickets) insert(key string, p *Principal, content string) error {
	var tokenID, userID string
	if p != nil {
		tokenID, userID = p.TokenID, p.UserID
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return s.db.WSTickets().Insert(ctx, ticketHash(key), tokenID, userID, content, s.now().Add(TicketTTL))
}

func (s *dbTickets) Consume(t string) bool {
	_, ok := s.ConsumePrincipal(t)
	return ok
}

func (s *dbTickets) ConsumePrincipal(t string) (*Principal, bool) {
	raw, ok := s.take(t)
	if !ok {
		return nil, false
	}
	if raw == "" {
		return nil, true
	}
	var p Principal
	if err := json.Unmarshal(optoken.Unmark([]byte(raw)), &p); err != nil {
		return nil, false
	}
	return &p, true
}

// ConsumeCode implements Codes.
func (s *dbTickets) ConsumeCode(code string) (*Principal, string, bool) {
	raw, ok := s.take(codeKey(code))
	var c storedCode
	if !ok || json.Unmarshal([]byte(raw), &c) != nil {
		return nil, "", false
	}
	return c.Principal, c.Data, true
}

// take removes what is under key and returns it, if it has not expired.
func (s *dbTickets) take(key string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	raw, ok, err := s.db.WSTickets().Consume(ctx, ticketHash(key), s.now())
	return raw, ok && err == nil
}

func (s *dbTickets) ForgetToken(tokenID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.db.WSTickets().DeleteByToken(ctx, tokenID)
}

func (s *dbTickets) ForgetUser(userID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.db.WSTickets().DeleteByUser(ctx, userID)
}

// randomHex returns n random bytes, hex-encoded.
func randomHex(n int) string {
	b := make([]byte, n)
	// crypto/rand.Read only errors when the OS RNG is unavailable,
	// which is fatal anyway.
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
