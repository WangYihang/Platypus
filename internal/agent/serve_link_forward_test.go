package agent

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/forward"
)

// Without the handler (--no-forwarding) the stream type is rejected.
func TestServeLink_NoForwarding(t *testing.T) {
	server, agentSess := pairedAgentSessions(t)
	go func() { _ = ServeLink(t.Context(), agentSess, AgentHandlerDeps{}) }()
	_, _, err := forward.NewAgent(server).Open(t.Context(), "10.0.0.1", 80, forward.Grant{Named: true}, "")
	var r *forward.Refusal
	if !errors.As(err, &r) || r.Code != forward.CodeUnsupported {
		t.Fatalf("got %v", err)
	}
}

// ServeLink waits for its handlers before the agent reconnects, so a
// connection attempt has to end with the link.
func TestServeLink_ConnectEndsWithLink(t *testing.T) {
	server, agentSess := pairedAgentSessions(t)
	started := make(chan struct{})
	served := make(chan struct{})
	go func() {
		defer close(served)
		_ = ServeLink(context.Background(), agentSess, AgentHandlerDeps{
			TCPConnect: func(ctx context.Context, stream io.ReadWriteCloser, _ []byte) error {
				close(started)
				<-ctx.Done()
				return stream.Close()
			},
		})
	}()
	go func() {
		_, _, _ = forward.NewAgent(server).Open(context.Background(), "10.0.0.1", 80, forward.Grant{Named: true}, "")
	}()
	<-started
	_ = server.Close()
	select {
	case <-served:
	case <-time.After(5 * time.Second):
		t.Fatal("ServeLink still waits for the connection attempt")
	}
}
