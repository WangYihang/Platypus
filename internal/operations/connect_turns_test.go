package operations

import (
	"context"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
)

// When all agents come at once, what they need of the database must leave
// connections to everybody else.
func TestConnectingAgentsLeaveConnections(t *testing.T) {
	s := New(Deps{})
	if n := cap(s.accepting.most) + cap(s.recording.most); n > storage.DefaultMaxConns*2/3 {
		t.Errorf("connecting agents may use %d of %d connections", n, storage.DefaultMaxConns)
	}
	ctx, cancel := context.WithCancel(t.Context())
	for range cap(s.accepting.most) {
		s.accepting.most <- struct{}{}
	}
	cancel()
	if s.AcceptTurn(ctx, func() { t.Error("ran beyond the limit") }) {
		t.Error("an agent that left had a turn")
	}
}
