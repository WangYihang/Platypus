package plugin_test

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// serveRegistry answers the server's plugin calls to agentID from reg,
// over a real link session.
func serveRegistry(t *testing.T, reg *plugin.Registry, agentID string) *core.AgentLinkService {
	t.Helper()
	serverConn, agentConn := net.Pipe()
	agents := make(chan *link.Session, 1)
	go func() {
		s, err := link.NewServerSession(agentConn)
		if err != nil {
			t.Errorf("agent session: %v", err)
		}
		agents <- s
	}()
	server, err := link.NewClientSession(serverConn)
	if err != nil {
		t.Fatal(err)
	}
	agent := <-agents
	if agent == nil {
		t.FailNow()
	}
	t.Cleanup(func() {
		_ = server.Close()
		_ = agent.Close()
	})
	go func() {
		for {
			_, stream, err := agent.Accept()
			if err != nil {
				return
			}
			var req v2pb.RpcRequest
			if link.ReadFrame(stream, &req) == nil {
				_ = link.WriteFrame(stream, &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_PluginCall{
					PluginCall: reg.Invoke(context.Background(), req.GetPluginCall()),
				}})
			}
			_ = stream.Close()
		}
	}()
	links := core.NewAgentLinkService()
	links.Register(agentID, server)
	return links
}

// serverWithHost is a server's database with one host, whose agent is
// agentID.
func serverWithHost(t *testing.T, agentID string) (*storage.DB, *storage.Host) {
	t.Helper()
	ctx := context.Background()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	now := time.Now().UTC()
	if err := db.Users().Create(ctx, &user.User{ID: "u1", Username: "u1", PasswordHash: "x", Role: user.RoleAdmin, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := db.Projects().Create(ctx, &storage.Project{ID: "p1", Name: "p1", Slug: "p1", CreatedAt: now, CreatedBy: "u1"}); err != nil {
		t.Fatal(err)
	}
	host, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: "p1", MachineID: "m1", Fingerprint: "f1", Hostname: "alpha", OS: "linux", SeenAt: now, AgentID: agentID,
	})
	if err != nil {
		t.Fatal(err)
	}
	return db, host
}
