package agent

import (
	"context"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/agent/lookonly"
	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The "lying server" property (docs/design/look-only.md): a look-only agent
// refuses everything that runs, writes, connects or installs ITSELF, on the
// real link, no matter what the server asks — so a compromised or malicious
// server that skips its own checks gains nothing. These tests drive the
// agent's accept path (dispatchStream / ServeLink) directly over an in-memory
// link with NO server in the loop, so a rejection is unambiguously the
// agent's own decision, not the server's API refusing earlier. Each refusal
// carries the host_look_only code and reaches the peer before any handler runs.

// mgmtInstall is the on-wire PluginMgmtRequest a server sends to install a
// plugin, marshaled as a stream's metadata.
func mgmtInstall(t *testing.T, pluginID string) []byte {
	t.Helper()
	b, err := proto.Marshal(&v2pb.PluginMgmtRequest{
		Op: &v2pb.PluginMgmtRequest_Install{Install: &v2pb.PluginInstallRequest{PluginId: pluginID}},
	})
	if err != nil {
		t.Fatalf("marshal install request: %v", err)
	}
	return b
}

func mgmtUninstall(t *testing.T) []byte {
	t.Helper()
	b, err := proto.Marshal(&v2pb.PluginMgmtRequest{
		Op: &v2pb.PluginMgmtRequest_Uninstall{Uninstall: &v2pb.PluginUninstallRequest{}},
	})
	if err != nil {
		t.Fatalf("marshal uninstall request: %v", err)
	}
	return b
}

// lookOnlyStreamReject opens one stream of the given header straight into the
// agent's dispatchStream over a net.Pipe and returns the StreamReject the
// agent wrote back.
func lookOnlyStreamReject(t *testing.T, deps AgentHandlerDeps, hdr *v2pb.StreamHeader) *v2pb.StreamReject {
	t.Helper()
	serverEnd, agentEnd := net.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		dispatchStream(context.Background(), hdr, agentEnd, deps)
	}()
	var rej v2pb.StreamReject
	err := link.ReadFrame(serverEnd, &rej)
	_ = serverEnd.Close()
	<-done
	if err != nil {
		t.Fatalf("%s: read reject: %v", hdr.GetType(), err)
	}
	return &rej
}

func TestLookOnly_LyingServer_RefusesDangerousStreams(t *testing.T) {
	lookonly.SetActive(true)
	t.Cleanup(func() { lookonly.SetActive(false) })

	// Handlers that must never run on a look-only host. If the gate let any of
	// these stream types through, the matching handler would fire and fail the
	// test, proving the refusal happens before anything acts.
	mustNotRun := AgentHandlerDeps{
		TCPConnect: func(context.Context, io.ReadWriteCloser, []byte) error {
			t.Error("TCPConnect (tunnel) ran on a look-only host")
			return nil
		},
		SSH: func(context.Context, io.ReadWriteCloser) error {
			t.Error("SSH ran on a look-only host")
			return nil
		},
		PluginMgmt: func(context.Context, io.ReadWriteCloser, *v2pb.PluginMgmtRequest) error {
			t.Error("PluginMgmt (install) ran on a look-only host")
			return nil
		},
		End: func(context.Context, io.ReadWriteCloser, *v2pb.AgentEndRequest) error {
			t.Error("agent-end ran on a look-only host")
			return nil
		},
		Direct:    "server:9443", // so STREAM_TYPE_DIRECT would reach its handler if not refused
		Terminals: func() bool { return true },
	}

	cases := []struct {
		name string
		hdr  *v2pb.StreamHeader
	}{
		{"terminal / container shell", &v2pb.StreamHeader{Type: v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN}},
		{"ssh (shell, commands, files)", &v2pb.StreamHeader{Type: v2pb.StreamType_STREAM_TYPE_SSH}},
		{"as another user", &v2pb.StreamHeader{Type: v2pb.StreamType_STREAM_TYPE_AS_USER}},
		{"drop place (for a shell)", &v2pb.StreamHeader{Type: v2pb.StreamType_STREAM_TYPE_DROP_PLACE}},
		{"file write", &v2pb.StreamHeader{Type: v2pb.StreamType_STREAM_TYPE_FILE_WRITE}},
		{"file upload", &v2pb.StreamHeader{Type: v2pb.StreamType_STREAM_TYPE_FILE_UPLOAD}},
		{"file read", &v2pb.StreamHeader{Type: v2pb.StreamType_STREAM_TYPE_FILE_READ}},
		{"direct copy", &v2pb.StreamHeader{Type: v2pb.StreamType_STREAM_TYPE_DIRECT}},
		{"tunnel (forwarded TCP)", &v2pb.StreamHeader{Type: v2pb.StreamType_STREAM_TYPE_TCP_CONNECT}},
		{"open a port for other hosts", &v2pb.StreamHeader{Type: v2pb.StreamType_STREAM_TYPE_RELAY_HOSTS}},
		{"end the agent", &v2pb.StreamHeader{Type: v2pb.StreamType_STREAM_TYPE_AGENT_END}},
		{"a plugin's own stream", &v2pb.StreamHeader{Type: v2pb.StreamType_STREAM_TYPE_PLUGIN_STREAM}},
		{"install a plugin not on the list", &v2pb.StreamHeader{
			Type: v2pb.StreamType_STREAM_TYPE_PLUGIN_MGMT, Metadata: mgmtInstall(t, "com.platypus.sys-process")}},
		{"uninstall a plugin", &v2pb.StreamHeader{
			Type: v2pb.StreamType_STREAM_TYPE_PLUGIN_MGMT, Metadata: mgmtUninstall(t)}},
	}
	for _, c := range cases {
		rej := lookOnlyStreamReject(t, mustNotRun, c.hdr)
		if rej.GetCode() != lookonly.RefuseCode {
			t.Errorf("%s: reject code = %q, want %q (message %q)",
				c.name, rej.GetCode(), lookonly.RefuseCode, rej.GetMessage())
		}
	}

	// A plugin the look-only host DOES answer may still be (re)installed: the
	// server reconciles the read-only plugins to the host. So an install of an
	// allowed plugin is NOT refused by the mark — it falls through to the
	// handler (which here records that it ran, the opposite of the refusals
	// above).
	ran := make(chan struct{}, 1)
	allowInstall := AgentHandlerDeps{PluginMgmt: func(context.Context, io.ReadWriteCloser, *v2pb.PluginMgmtRequest) error {
		select {
		case ran <- struct{}{}:
		default:
		}
		return nil
	}}
	allowed := lookonly.AllowedPluginIDs()
	if len(allowed) == 0 {
		t.Fatal("no allowed plugins to check an install against")
	}
	serverEnd, agentEnd := net.Pipe()
	go dispatchStream(context.Background(), &v2pb.StreamHeader{
		Type: v2pb.StreamType_STREAM_TYPE_PLUGIN_MGMT, Metadata: mgmtInstall(t, allowed[0]),
	}, agentEnd, allowInstall)
	select {
	case <-ran:
	case <-time.After(2 * time.Second):
		t.Errorf("install of the allowed plugin %s was refused; it should be let through", allowed[0])
	}
	_ = serverEnd.Close()

	if !lookonly.Active() {
		t.Fatal("look-only mark lifted; nothing on the link may clear it")
	}
}

func TestLookOnly_LyingServer_RefusesDangerousRPCs(t *testing.T) {
	lookonly.SetActive(true)
	t.Cleanup(func() { lookonly.SetActive(false) })

	deps := AgentHandlerDeps{RPC: AgentRPCHandlers{
		Exec: func(context.Context, *v2pb.ExecRequest) *v2pb.ExecResponse {
			t.Error("exec handler ran on a look-only host")
			return &v2pb.ExecResponse{}
		},
		// Non-nil so dispatch reaches the look-only check for plugin_call
		// instead of answering "unsupported".
		PluginCall: func(context.Context, *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
			t.Error("plugin_call handler ran on a look-only host")
			return &v2pb.PluginCallResponse{}
		},
	}}

	clientSess, agentSess := pairedAgentSessions(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = ServeLink(ctx, agentSess, deps) }()

	cases := []struct {
		name string
		req  *v2pb.RpcRequest
	}{
		{"exec", &v2pb.RpcRequest{Payload: &v2pb.RpcRequest_Exec{Exec: &v2pb.ExecRequest{Command: "id"}}}},
		{"delete (write)", &v2pb.RpcRequest{Payload: &v2pb.RpcRequest_Delete{Delete: &v2pb.DeleteRequest{}}}},
		{"connect_check (makes the host dial out)", &v2pb.RpcRequest{Payload: &v2pb.RpcRequest_ConnectCheck{ConnectCheck: &v2pb.ConnectCheckRequest{}}}},
		{"config_audit (leaks secret heads/tails)", &v2pb.RpcRequest{Payload: &v2pb.RpcRequest_ConfigAudit{ConfigAudit: &v2pb.ConfigAuditRequest{}}}},
		{"unit_action via plugin_call", &v2pb.RpcRequest{Payload: &v2pb.RpcRequest_PluginCall{PluginCall: &v2pb.PluginCallRequest{
			PluginId: "com.platypus.sys-systemd-linux", Method: "unit_action"}}}},
	}
	for _, c := range cases {
		callCtx, callCancel := context.WithTimeout(context.Background(), 3*time.Second)
		resp, err := link.CallRPC(callCtx, clientSess, c.req, "lying-"+c.name)
		callCancel()
		if err != nil {
			t.Fatalf("%s: CallRPC transport error: %v", c.name, err)
		}
		if !strings.Contains(resp.GetError(), lookonly.RefuseCode) {
			t.Errorf("%s: error = %q, want it to contain %q", c.name, resp.GetError(), lookonly.RefuseCode)
		}
	}

	if !lookonly.Active() {
		t.Fatal("look-only mark lifted; no RPC may clear it")
	}
}
