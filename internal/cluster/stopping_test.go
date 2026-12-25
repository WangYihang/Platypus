package cluster

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The replica that holds the agent of a terminal opened through another one ends
// it at once when it stops. Work in several streams goes on until it is done.
func TestAStoppingReplicaEndsATerminalOfAnother(t *testing.T) {
	db := openDB(t)
	a := startReplica(t, db, "a", nil)
	b := startReplica(t, db, "b", nil)
	held := fakeAgent(t, a.links, "agent-1")
	sess, ok := b.links.Get("agent-1")
	if !ok || !sess.Remote() {
		t.Fatal("b does not see agent-1 on a")
	}
	open := func(ctx context.Context, name string) io.ReadWriteCloser {
		st, err := sess.OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN, nil, name)
		if err != nil {
			t.Fatal(err)
		}
		expect(t, st, name+":")
		return st
	}
	terminal := open(link.EndlessStream(t.Context()), "terminal")
	first := open(t.Context(), "first")

	handed := make(chan struct{})
	go func() {
		defer close(handed)
		a.links.Handover(t.Context(), core.HandoverOptions{IdleBy: time.Now().Add(time.Hour)})
	}()
	_ = terminal.(interface{ SetReadDeadline(time.Time) error }).SetReadDeadline(time.Now().Add(10 * time.Second))
	if n, err := terminal.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("the terminal read %d, %v", n, err)
	}
	second := open(link.ContinuingStream(t.Context()), "second")
	_ = first.Close()
	if _, err := second.Write([]byte("on")); err != nil {
		t.Fatal(err)
	}
	expect(t, second, "on")
	select {
	case <-handed:
		t.Fatal("the link was given away under work that went on")
	default:
	}
	_ = second.Close()
	select {
	case <-handed:
	case <-time.After(10 * time.Second):
		t.Fatal("the link was not given away")
	}
	if !held.Closed() {
		t.Error("the link is still open")
	}
}
