package authn

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Tickets issues and redeems WebSocket tickets: in memory on a
// single server (MemoryTickets), in the database with several replicas
// (dbTickets).
type Tickets interface {
	// IssueFor and IssueCode refuse a nil principal.
	IssueFor(p *Principal) (string, error)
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

var errNoPrincipal = errors.New("a ticket has to stand for somebody")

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
// issued to. The /notify socket scopes per-project events by it.
type wsTicket struct {
	exp       time.Time
	principal *Principal
	data      string // of a code
}

func NewMemoryTickets() *MemoryTickets {
	return &MemoryTickets{tickets: map[string]wsTicket{}}
}

// IssueFor mints a ticket that stands for p and records its expiry. Each call
// sweeps the expired entries, of which there are few.
func (s *MemoryTickets) IssueFor(p *Principal) (string, error) {
	if p == nil {
		return "", errNoPrincipal
	}
	t := randomHex(32)
	s.put(t, wsTicket{principal: p})
	return t, nil
}

// IssueCode implements Codes.
func (s *MemoryTickets) IssueCode(p *Principal, data string) (string, error) {
	if p == nil {
		return "", errNoPrincipal
	}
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

// ConsumePrincipal validates a ticket, deletes it, and returns the principal
// it was issued to. Returns false for unknown, empty, expired, or already-used
// tickets — i.e. the caller can treat false as "reject with 401" without
// discriminating further.
func (s *MemoryTickets) ConsumePrincipal(t string) (*Principal, bool) {
	tk, ok := s.take(t)
	return tk.principal, ok && tk.principal != nil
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
// it.
func (s *MemoryTickets) forget(match func(*Principal) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, tk := range s.tickets {
		if match(tk.principal) {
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

func (s *dbTickets) IssueFor(p *Principal) (string, error) {
	if p == nil {
		return "", errNoPrincipal
	}
	b, err := json.Marshal(p) //nolint:gosec // G117: Secret is the ID of a secret
	if err != nil {
		return "", err
	}
	if p.Kind == PrincipalPATKind {
		// A server that does not know the limits cannot read
		// this, instead of ignoring them.
		b = optoken.MarkFor(p.Projects.All, p.Addresses).Put(b)
	}
	t := randomHex(32)
	if err := s.insert(t, p, string(b)); err != nil {
		return "", err
	}
	return t, nil
}

// storedCode is what the table has of a code in place of the principal.
type storedCode struct {
	Principal *Principal
	Data      string
}

// IssueCode implements Codes.
func (s *dbTickets) IssueCode(p *Principal, data string) (string, error) {
	if p == nil {
		return "", errNoPrincipal
	}
	code := rand.Text()
	raw, err := json.Marshal(storedCode{Principal: p, Data: data})
	if err != nil {
		return "", err
	}
	return code, s.insert(codeKey(code), p, string(raw))
}

func (s *dbTickets) insert(key string, p *Principal, content string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return s.db.WSTickets().Insert(ctx, ticketHash(key), p.TokenID, p.UserID, content, s.now().Add(TicketTTL))
}

func (s *dbTickets) ConsumePrincipal(t string) (*Principal, bool) {
	raw, ok := s.take(t)
	if !ok {
		return nil, false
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
