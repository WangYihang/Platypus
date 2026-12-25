package operations

import (
	"encoding/json"
	"io"
	"net"
	"testing"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// fakeAgents registers a live link for each agent id on one link
// service and answers every RPC stream with handle(agentID, req).
func fakeAgents(t *testing.T, handle func(agentID string, req *v2pb.RpcRequest) *v2pb.RpcResponse, agentIDs ...string) *core.AgentLinkService {
	t.Helper()
	svc := core.NewAgentLinkService()
	for _, id := range agentIDs {
		svc.Register(id, fakeAgentSession(t, func(req *v2pb.RpcRequest) *v2pb.RpcResponse { return handle(id, req) }))
	}
	return svc
}

// fakeAgentSession is the agent end of a link whose RPC streams are
// answered by handle; the returned session is the server's end.
func fakeAgentSession(t *testing.T, handle func(req *v2pb.RpcRequest) *v2pb.RpcResponse) *link.Session {
	t.Helper()
	return fakeStreamSession(t, func(_ *v2pb.StreamHeader, stream io.ReadWriteCloser) { answerRPC(stream, handle) })
}

func answerRPC(stream io.ReadWriter, handle func(req *v2pb.RpcRequest) *v2pb.RpcResponse) {
	var req v2pb.RpcRequest
	if link.ReadFrame(stream, &req) == nil {
		_ = link.WriteFrame(stream, handle(&req))
	}
}

// fakeStreamSession is the agent end of a link whose streams are served
// by serve; the returned session is the server's end.
func fakeStreamSession(t *testing.T, serve func(*v2pb.StreamHeader, io.ReadWriteCloser)) *link.Session {
	t.Helper()
	return fakeStreamSessionOver(t, func(c net.Conn) net.Conn { return c }, serve)
}

// fakeStreamSessionOver is fakeStreamSession with a connection of the server
// that over changed.
func fakeStreamSessionOver(t *testing.T, over func(net.Conn) net.Conn, serve func(*v2pb.StreamHeader, io.ReadWriteCloser)) *link.Session {
	t.Helper()
	clientConn, serverConn := net.Pipe()
	serverCh := make(chan *link.Session, 1)
	go func() {
		s, err := link.NewServerSession(serverConn)
		if err != nil {
			t.Errorf("server session: %v", err)
			return
		}
		serverCh <- s
	}()
	clientSess, err := link.NewClientSession(over(clientConn))
	if err != nil {
		t.Fatalf("client session: %v", err)
	}
	agentSess := <-serverCh
	t.Cleanup(func() {
		_ = clientSess.Close()
		_ = agentSess.Close()
	})
	go func() {
		for {
			hdr, stream, err := agentSess.Accept()
			if err != nil {
				return
			}
			go func() {
				defer stream.Close()
				serve(hdr, stream)
			}()
		}
	}()
	return clientSess
}

// pluginReply is a plugin call reply carrying body as JSON.
func pluginReply(body any) *v2pb.RpcResponse {
	payload, _ := json.Marshal(body)
	return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_PluginCall{PluginCall: &v2pb.PluginCallResponse{Payload: payload}}}
}

// pluginError is a plugin call reply carrying an application error.
func pluginError(msg string) *v2pb.RpcResponse {
	return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_PluginCall{PluginCall: &v2pb.PluginCallResponse{Error: msg}}}
}

func newLinks() *core.AgentLinkService { return core.NewAgentLinkService() }
