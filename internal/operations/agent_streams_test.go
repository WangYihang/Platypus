package operations

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// servedLink runs an agent link without a database and returns the
// agent's end of it, and a channel closed when the server ended it.
func servedLink(t *testing.T) (*link.Session, <-chan struct{}) {
	t.Helper()
	agentConn, serverConn := net.Pipe()
	l := &AgentLink{s: New(Deps{Links: newLinks()}), agent: authz.Agent{AgentID: "ag-1", ProjectID: "A"}}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		l.Serve(context.Background(), serverConn, AgentLinkPeer{Start: time.Now()})
	}()
	agent, err := link.NewClientSession(agentConn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = agent.Close(); <-ended })
	return agent, ended
}

// rejected opens a stream of a type the server does not serve and waits
// for its answer.
func rejected(t *testing.T, agent *link.Session) io.ReadWriteCloser {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	stream, err := agent.OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_EVENT, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	var rej v2pb.StreamReject
	if err := link.ReadFrame(stream, &rej); err != nil || rej.GetCode() != "unsupported_type" {
		t.Fatalf("reject = %v, %v", &rej, err)
	}
	return stream
}

// A stream whose header does not come keeps neither the others nor the
// link from working.
func TestAgentStreams_HeaderMissing(t *testing.T) {
	agent, _ := servedLink(t)
	if _, err := agent.OpenRaw(context.Background()); err != nil {
		t.Fatal(err)
	}
	_ = rejected(t, agent).Close()
}

// A header must come within its time; the stream is then closed and the
// link stays.
func TestAgentStreams_HeaderTimeout(t *testing.T) {
	agentConn, serverConn := net.Pipe()
	type session struct {
		s   *link.Session
		err error
	}
	ch := make(chan session, 1)
	go func() {
		s, err := link.NewServerSession(serverConn)
		ch <- session{s, err}
	}()
	agent, err := link.NewClientSession(agentConn)
	if err != nil {
		t.Fatal(err)
	}
	server := <-ch
	if server.err != nil {
		t.Fatal(server.err)
	}
	t.Cleanup(func() { _ = agent.Close(); _ = server.s.Close() })
	late, err := agent.OpenRaw(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	stream, err := server.s.AcceptRaw()
	if err != nil {
		t.Fatal(err)
	}
	l := &AgentLink{s: New(Deps{}), agent: authz.Agent{AgentID: "ag-1", ProjectID: "A"}}
	done := make(chan struct{})
	go func() {
		defer close(done)
		l.serveStream(context.Background(), server.s, stream, "", 100*time.Millisecond)
	}()
	// The agent sees the end of the stream and closes its side.
	if _, err := late.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("read = %v, want EOF", err)
	}
	_ = late.Close()
	waitClosed(t, "the stream to be given up", done)
}

// Streams an agent closed no longer count; one that keeps more than the
// limit open loses its link.
func TestAgentStreams_Limit(t *testing.T) {
	agent, ended := servedLink(t)
	for range 3 * maxAgentStreams {
		_ = rejected(t, agent).Close()
	}
	for range maxAgentStreams - 1 {
		_ = rejected(t, agent)
	}
	select {
	case <-ended:
		t.Fatal("the link ended below the limit")
	case <-time.After(100 * time.Millisecond):
	}
	for range 2 {
		if _, err := agent.OpenRaw(context.Background()); err != nil {
			break
		}
	}
	waitClosed(t, "the link to end", ended)
}
