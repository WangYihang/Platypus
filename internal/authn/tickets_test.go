package authn

import "testing"

func TestWSTicket_IssueAndConsume(t *testing.T) {
	s := NewMemoryTickets()
	tk := s.IssueFor(session)
	if len(tk) < 32 {
		t.Fatalf("issued ticket too short: %q", tk)
	}
	if p, ok := s.ConsumePrincipal(tk); !ok || p != session {
		t.Fatalf("Consume(%q) → false on first use; want true", tk)
	}
	if _, ok := s.ConsumePrincipal(tk); ok {
		t.Fatalf("Consume(%q) → true on second use; want false (one-shot)", tk)
	}
}

func TestWSTicket_Expiry(t *testing.T) {
	s := NewMemoryTickets()
	tk := s.IssueFor(session)
	s.ExpireForTest(tk)
	if _, ok := s.ConsumePrincipal(tk); ok {
		t.Fatalf("Consume(%q) succeeded on expired ticket; want false", tk)
	}
}

func TestWSTicket_InvalidRejected(t *testing.T) {
	s := NewMemoryTickets()
	if _, ok := s.ConsumePrincipal("bogus"); ok {
		t.Fatalf("Consume(bogus) → true; want false")
	}
	if _, ok := s.ConsumePrincipal(""); ok {
		t.Fatalf("Consume(\"\") → true; want false")
	}
}
