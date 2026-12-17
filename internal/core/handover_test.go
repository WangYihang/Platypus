package core

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// pipeLink registers a link for agentID whose agent side echoes every
// stream and reports drain notices on drained.
func pipeLink(t *testing.T, svc *AgentLinkService, agentID string, drained chan<- string) *link.Session {
	t.Helper()
	a, b := net.Pipe()
	srvCh := make(chan *link.Session, 1)
	go func() { s, _ := link.NewServerSession(a); srvCh <- s }()
	agent, err := link.NewClientSession(b)
	if err != nil {
		t.Fatal(err)
	}
	srv := <-srvCh
	t.Cleanup(func() { _ = agent.Close(); _ = srv.Close() })
	go func() {
		for {
			hdr, st, err := agent.Accept()
			if err != nil {
				return
			}
			if hdr.GetType() == v2pb.StreamType_STREAM_TYPE_LINK_DRAIN {
				drained <- agentID
				_ = st.Close()
				continue
			}
			go func() { _, _ = io.Copy(st, st); _ = st.Close() }()
		}
	}()
	svc.Register(agentID, srv)
	return srv
}

func TestHandoverWaitsForOpenStreams(t *testing.T) {
	svc := NewAgentLinkService()
	drained := make(chan string, 4)
	busy := pipeLink(t, svc, "busy", drained)
	pipeLink(t, svc, "idle", drained)

	st, err := busy.Open(v2pb.StreamType_STREAM_TYPE_RPC, nil, "in-flight")
	if err != nil {
		t.Fatal(err)
	}
	var moving []string
	done := make(chan struct{})
	go func() {
		svc.Handover(t.Context(), HandoverOptions{
			IdleBy: time.Now().Add(5 * time.Second), ReconnectWithin: time.Second,
			Moving: func(ids []string) { moving = ids },
		})
		close(done)
	}()

	if got := <-drained; got != "idle" {
		t.Fatalf("first drained %q; want the idle link", got)
	}
	// The busy link refuses new streams but its open one still works.
	time.Sleep(50 * time.Millisecond)
	if _, err := busy.Open(v2pb.StreamType_STREAM_TYPE_RPC, nil, "late"); !errors.Is(err, link.ErrLinkMoving) {
		t.Fatalf("open on a moving link: %v; want ErrLinkMoving", err)
	}
	if !svc.Moving("busy") {
		t.Fatal("Moving(busy) = false during the hand-over")
	}
	if _, err := st.Write([]byte("ping")); err != nil {
		t.Fatalf("in-flight stream broken by the hand-over: %v", err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(st, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("echo %q %v", buf, err)
	}
	select {
	case <-done:
		t.Fatal("hand-over finished while a stream was open")
	case <-time.After(100 * time.Millisecond):
	}
	_ = st.Close()
	if got := <-drained; got != "busy" {
		t.Fatalf("drained %q", got)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("hand-over did not finish once the stream closed")
	}
	if len(moving) != 2 {
		t.Fatalf("Moving heard %v", moving)
	}
}

func TestHandoverIdleDeadline(t *testing.T) {
	svc := NewAgentLinkService()
	drained := make(chan string, 1)
	sess := pipeLink(t, svc, "stuck", drained)
	if _, err := sess.Open(v2pb.StreamType_STREAM_TYPE_RPC, nil, "never-closed"); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	svc.Handover(ctx, HandoverOptions{IdleBy: time.Now().Add(200 * time.Millisecond)})
	if d := time.Since(start); d < 200*time.Millisecond || d > 3*time.Second {
		t.Fatalf("hand-over took %s; want about the idle deadline", d)
	}
	<-drained
}
