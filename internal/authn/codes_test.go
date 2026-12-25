package authn

import (
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

func eachStore(t *testing.T, test func(t *testing.T, s Tickets, wait func(time.Duration))) {
	t.Run("memory", func(t *testing.T) {
		s := NewMemoryTickets()
		test(t, s, func(d time.Duration) {
			for k, tk := range s.tickets {
				tk.exp = tk.exp.Add(-d)
				s.tickets[k] = tk
			}
		})
	})
	t.Run("database", func(t *testing.T) {
		db, err := storage.Open(":memory:")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = db.Close() }()
		s := NewDBTickets(db).(*dbTickets)
		now := time.Now()
		s.now = func() time.Time { return now }
		test(t, s, func(d time.Duration) { now = now.Add(d) })
	})
}

var session = &Principal{UserID: "u1", TokenID: "s1"}

func issueCode(t *testing.T, s Tickets) string {
	t.Helper()
	code, err := s.IssueCode(session, "what for")
	if err != nil || len(code) < 26 {
		t.Fatalf("code = %q, %v", code, err)
	}
	return code
}

func TestCodes_WorkOnceForAMinute(t *testing.T) {
	eachStore(t, func(t *testing.T, s Tickets, wait func(time.Duration)) {
		code := issueCode(t, s)
		wait(TicketTTL - time.Second)
		p, data, ok := s.ConsumeCode(code)
		if !ok || p == nil || p.UserID != "u1" || p.TokenID != "s1" || data != "what for" {
			t.Fatalf("redeemed = %+v, %q, %v", p, data, ok)
		}
		if _, _, ok := s.ConsumeCode(code); ok {
			t.Error("works twice")
		}
		code = issueCode(t, s)
		wait(TicketTTL + time.Second)
		if _, _, ok := s.ConsumeCode(code); ok {
			t.Error("works after its time")
		}
		if _, _, ok := s.ConsumeCode(""); ok {
			t.Error("an empty code works")
		}
	})
}

// A ticket for a WebSocket must never become a token, nor a code open a socket.
func TestCodes_AreNoTickets(t *testing.T) {
	eachStore(t, func(t *testing.T, s Tickets, _ func(time.Duration)) {
		if _, _, ok := s.ConsumeCode(ticketOf(t, s)); ok {
			t.Error("a ticket is taken as a code")
		}
		code := issueCode(t, s)
		if _, ok := s.ConsumePrincipal(code); ok {
			t.Error("a code is taken as a ticket")
		}
		if _, _, ok := s.ConsumeCode(code); !ok {
			t.Error("the attempt used the code up")
		}
	})
}

func TestCodes_EndWithTheSession(t *testing.T) {
	eachStore(t, func(t *testing.T, s Tickets, _ func(time.Duration)) {
		for name, forget := range map[string]func(){
			"signed out": func() { s.ForgetToken("s1") }, "user changed": func() { s.ForgetUser("u1") },
		} {
			code := issueCode(t, s)
			forget()
			if _, _, ok := s.ConsumeCode(code); ok {
				t.Errorf("%s: the code still works", name)
			}
		}
	})
}

func ticketOf(t *testing.T, s Tickets) string {
	t.Helper()
	ticket, err := s.IssueFor(session)
	if err != nil {
		t.Fatal(err)
	}
	return ticket
}

func TestTicketForNobody(t *testing.T) {
	eachStore(t, func(t *testing.T, s Tickets, _ func(time.Duration)) {
		if ticket, err := s.IssueFor(nil); err == nil || ticket != "" {
			t.Errorf("ticket %q, %v", ticket, err)
		}
		if code, err := s.IssueCode(nil, "x"); err == nil || code != "" {
			t.Errorf("code %q, %v", code, err)
		}
	})
}
