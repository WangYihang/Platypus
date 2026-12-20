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
	clientSess, err := link.NewClientSession(clientConn)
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
			_, stream, err := agentSess.Accept()
			if err != nil {
				return
			}
			go func(stream io.ReadWriteCloser) {
				defer stream.Close()
				var req v2pb.RpcRequest
				if err := link.ReadFrame(stream, &req); err != nil {
					return
				}
				_ = link.WriteFrame(stream, handle(&req))
			}(stream)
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
