package authn

import "testing"

func TestWSTicket_IssueAndConsume(t *testing.T) {
	s := NewMemoryTickets()
	tk := s.Issue()
	if len(tk) < 32 {
		t.Fatalf("issued ticket too short: %q", tk)
	}
	if !s.Consume(tk) {
		t.Fatalf("Consume(%q) → false on first use; want true", tk)
	}
	if s.Consume(tk) {
		t.Fatalf("Consume(%q) → true on second use; want false (one-shot)", tk)
	}
}

func TestWSTicket_Expiry(t *testing.T) {
	s := NewMemoryTickets()
	tk := s.Issue()
	s.ExpireForTest(tk)
	if s.Consume(tk) {
		t.Fatalf("Consume(%q) succeeded on expired ticket; want false", tk)
	}
}

func TestWSTicket_InvalidRejected(t *testing.T) {
	s := NewMemoryTickets()
	if s.Consume("bogus") {
		t.Fatalf("Consume(bogus) → true; want false")
	}
	if s.Consume("") {
		t.Fatalf("Consume(\"\") → true; want false")
	}
}
