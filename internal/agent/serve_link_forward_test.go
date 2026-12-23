package agent

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/forward"
	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Without the handler (--no-forwarding) the stream type is rejected.
func TestServeLink_NoForwarding(t *testing.T) {
	server, agentSess := pairedAgentSessions(t)
	go func() { _ = ServeLink(t.Context(), agentSess, AgentHandlerDeps{}) }()
	_, _, err := forward.Open(t.Context(), server, "10.0.0.1", 80, forward.Grant{Named: true}, "")
	var r *forward.Refusal
	if !errors.As(err, &r) || r.Code != forward.CodeUnsupported {
		t.Fatalf("got %v", err)
	}
}

// ServeLink waits for its handlers before the agent reconnects, so a
// connection attempt and a plugin's stream have to end with the link.
func TestServeLink_StreamsEndWithLink(t *testing.T) {
	started := make(chan struct{})
	untilEnd := func(ctx context.Context, stream io.ReadWriteCloser) error {
		started <- struct{}{}
		<-ctx.Done()
		return stream.Close()
	}
	for name, open := range map[string]func(*link.Session){
		"connection": func(server *link.Session) {
			_, _, _ = forward.Open(context.Background(), server, "10.0.0.1", 80, forward.Grant{Named: true}, "")
		},
		"plugin": func(server *link.Session) {
			_, _ = server.OpenContext(context.Background(), v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN, nil, "")
		},
	} {
		t.Run(name, func(t *testing.T) {
			server, agentSess := pairedAgentSessions(t)
			served := make(chan struct{})
			go func() {
				defer close(served)
				_ = ServeLink(context.Background(), agentSess, AgentHandlerDeps{
					TCPConnect: func(ctx context.Context, stream io.ReadWriteCloser, _ []byte) error {
						return untilEnd(ctx, stream)
					},
					PluginStream: func(ctx context.Context, _ v2pb.StreamType, stream io.ReadWriteCloser, _ []byte) (bool, error) {
						return true, untilEnd(ctx, stream)
					},
				})
			}()
			go open(server)
			<-started
			_ = server.Close()
			select {
			case <-served:
			case <-time.After(5 * time.Second):
				t.Fatal("ServeLink still waits for the stream")
			}
		})
	}
}
