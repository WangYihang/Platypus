package operations

import (
	"net"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/utils/config"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// An agent that takes them is told the addresses that lead here from its host,
// once for each change; an older agent is told nothing.
func TestAgentIsToldTheAddresses(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	reg := settings.New(f.db, &config.Options{ExternalAddr: "localhost:9443"})
	if err := reg.Set(t.Context(), settings.KeyServerAddresses, `["a.test:443","127.0.0.1:9443","b.test:443"]`, "u-global-admin"); err != nil {
		t.Fatal(err)
	}
	f.svc = New(Deps{DB: f.db, Links: newLinks(), Settings: reg})
	agentConn, serverConn := net.Pipe()
	server, err := link.NewServerSession(serverConn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = server.Close() }()
	agent, err := link.NewClientSession(agentConn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close() }()
	told := make(chan []string, 10)
	go func() {
		for {
			hdr, stream, err := agent.Accept()
			if err != nil {
				return
			}
			var m v2pb.ServerAddresses
			if hdr.GetType() == v2pb.StreamType_STREAM_TYPE_SERVER_ADDRESSES && link.ReadFrame(stream, &m) == nil {
				told <- m.GetAddresses()
			}
			_ = stream.Close()
		}
	}()

	who := authz.Agent{AgentID: "ag-web-a", ProjectID: "A"}
	(&AgentLink{s: f.svc, agent: who}).tellAddresses(t.Context(), server)
	l := &AgentLink{s: f.svc, agent: who, addresses: true}
	l.tellAddresses(t.Context(), server)
	l.tellAddresses(t.Context(), server)
	select {
	case got := <-told:
		if !slices.Equal(got, []string{"a.test:443", "b.test:443"}) {
			t.Fatalf("told %q", got)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("told nothing")
	}
	if len(told) != 0 {
		t.Errorf("told again: %q", <-told)
	}
}
