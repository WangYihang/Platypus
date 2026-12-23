package core

import (
	"io"
	"net"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// linkedPair is the server's session of a link and what sends n bytes to
// the agent on it.
func linkedPair(t *testing.T) (*link.Session, func(n int64)) {
	t.Helper()
	near, far := net.Pipe()
	server, err := link.NewServerSession(near)
	if err != nil {
		t.Fatal(err)
	}
	agent, err := link.NewClientSession(far)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = agent.Close(); _ = server.Close() })
	return server, func(n int64) {
		t.Helper()
		go func() {
			st, err := server.Open(v2pb.StreamType_STREAM_TYPE_FILE_WRITE, nil, "")
			if err == nil {
				_, _ = st.Write(make([]byte, n))
			}
		}()
		_, st, err := agent.Accept()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.CopyN(io.Discard, st, n); err != nil {
			t.Fatal(err)
		}
		// Written bytes count once the write has returned.
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
			if _, out := server.Traffic(); out >= n {
				return
			}
		}
		t.Fatalf("%d bytes are never counted", n)
	}
}

type otherReplica struct{ ids []string }

func (otherReplica) Lookup(string) (*link.Session, string, bool) { return nil, "", false }
func (o otherReplica) RemoteIDs() []string                       { return o.ids }

func TestAgentLinkService_Rates(t *testing.T) {
	s := NewAgentLinkService()
	busy, send := linkedPair(t)
	quiet, _ := linkedPair(t)
	foreign, _ := linkedPair(t)
	s.RegisterPeer("busy", busy, LinkPeer{ProjectID: "p"})
	s.RegisterPeer("quiet", quiet, LinkPeer{ProjectID: "p"})
	s.RegisterPeer("foreign", foreign, LinkPeer{ProjectID: "q"})

	start := time.Now()
	ask := func(after time.Duration) (map[string]LinkRate, bool) { return s.Rates("p", start.Add(after)) }
	if _, known := ask(0); known {
		t.Error("the first question has an answer")
	}
	send(400_000)
	if _, known := ask(time.Second); known {
		t.Error("an answer over less than the window")
	}
	rates, known := ask(4 * time.Second)
	if got := rates["busy"].ToAgent; !known || got < 100_000 || got > 110_000 {
		t.Errorf("busy gets %d bytes/s (known %v); want about 100000", got, known)
	}
	if got := rates["quiet"]; len(rates) != 2 || got.ToAgent > 100 || got.FromAgent > 100 {
		t.Errorf("rates = %v; want a quiet link, and none of another project", rates)
	}
	// Who asks right after gets the same.
	if again, _ := ask(5 * time.Second); again["busy"] != rates["busy"] {
		t.Errorf("a second later: %v; want %v", again["busy"], rates["busy"])
	}
	if rates, _ = ask(7 * time.Second); rates["busy"].ToAgent > 100 {
		t.Errorf("after the transfer: %v", rates["busy"])
	}

	// After a reconnect the counts begin at zero, and the rate with the
	// next question.
	next, _ := linkedPair(t)
	s.RegisterPeer("busy", next, LinkPeer{ProjectID: "p"})
	if rates, known = ask(10 * time.Second); !known || len(rates) != 1 {
		t.Errorf("after a reconnect: %v, %v; want only the other host", rates, known)
	}
	if _, known = ask(time.Minute); known {
		t.Error("a rate over the time that nobody asked")
	}

	ask(63 * time.Second)
	s.SetCluster(nil, otherReplica{})
	if _, known = ask(66 * time.Second); !known {
		t.Error("no answer though this replica holds all links")
	}
	s.SetCluster(nil, otherReplica{ids: []string{"elsewhere"}})
	if _, known = ask(69 * time.Second); known {
		t.Error("an answer though another replica holds links")
	}
}
