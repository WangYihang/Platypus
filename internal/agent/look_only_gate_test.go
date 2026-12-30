package agent

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/agent/lookonly"
	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// bufRWC is a minimal io.ReadWriteCloser over a buffer, for reading back the
// frame a refusal writes.
type bufRWC struct{ bytes.Buffer }

func (b *bufRWC) Close() error { return nil }

// handlersThatRecord returns RPC handlers that record which was called, so a
// test can prove a refused method's handler never ran.
func handlersThatRecord(called *string) AgentRPCHandlers {
	return AgentRPCHandlers{
		Exec: func(context.Context, *v2pb.ExecRequest) *v2pb.ExecResponse {
			*called = "exec"
			return &v2pb.ExecResponse{}
		},
		Delete: func(context.Context, *v2pb.DeleteRequest) *v2pb.DeleteResponse {
			*called = "delete"
			return &v2pb.DeleteResponse{}
		},
		ConnectCheck: func(context.Context, *v2pb.ConnectCheckRequest) *v2pb.ConnectCheckResponse {
			*called = "connect_check"
			return &v2pb.ConnectCheckResponse{}
		},
		ListDir: func(context.Context, *v2pb.ListDirRequest) *v2pb.ListDirResponse {
			*called = "list_dir"
			return &v2pb.ListDirResponse{}
		},
		SysInfo: func(context.Context, *v2pb.SysInfoRequest) *v2pb.SysInfoResponse {
			*called = "sys_info"
			return &v2pb.SysInfoResponse{}
		},
		PluginCall: func(context.Context, *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
			*called = "plugin_call"
			return &v2pb.PluginCallResponse{}
		},
	}
}

func TestLookOnly_RPC_RefusesRunningAndWriting(t *testing.T) {
	lookonly.SetActive(true)
	t.Cleanup(func() { lookonly.SetActive(false) })
	refused := []*v2pb.RpcRequest{
		{Payload: &v2pb.RpcRequest_Exec{Exec: &v2pb.ExecRequest{Command: "id"}}},
		{Payload: &v2pb.RpcRequest_Delete{Delete: &v2pb.DeleteRequest{}}},
		{Payload: &v2pb.RpcRequest_ConnectCheck{ConnectCheck: &v2pb.ConnectCheckRequest{}}},
	}
	for _, req := range refused {
		var called string
		resp := dispatchRPCInner(context.Background(), req, handlersThatRecord(&called))
		if !strings.Contains(resp.Error, lookonly.RefuseCode) {
			t.Errorf("%T: error = %q, want it to carry %q", req.Payload, resp.Error, lookonly.RefuseCode)
		}
		if called != "" {
			t.Errorf("%T: handler %q ran; a refused method must not reach its handler", req.Payload, called)
		}
	}
}

func TestLookOnly_RPC_AllowsLooking(t *testing.T) {
	lookonly.SetActive(true)
	t.Cleanup(func() { lookonly.SetActive(false) })
	allowed := []*v2pb.RpcRequest{
		{Payload: &v2pb.RpcRequest_ListDir{ListDir: &v2pb.ListDirRequest{}}},
		{Payload: &v2pb.RpcRequest_SysInfo{SysInfo: &v2pb.SysInfoRequest{}}},
	}
	for _, req := range allowed {
		var called string
		resp := dispatchRPCInner(context.Background(), req, handlersThatRecord(&called))
		if strings.Contains(resp.Error, lookonly.RefuseCode) {
			t.Errorf("%T: refused, want served: %q", req.Payload, resp.Error)
		}
		if called == "" {
			t.Errorf("%T: handler did not run for an allowed method", req.Payload)
		}
	}
}

func TestLookOnly_PluginCall_Gate(t *testing.T) {
	lookonly.SetActive(true)
	t.Cleanup(func() { lookonly.SetActive(false) })
	call := func(id, method string) *v2pb.RpcResponse {
		var called string
		return dispatchRPCInner(context.Background(),
			&v2pb.RpcRequest{Payload: &v2pb.RpcRequest_PluginCall{PluginCall: &v2pb.PluginCallRequest{PluginId: id, Method: method}}},
			handlersThatRecord(&called))
	}
	if resp := call("com.platypus.sys-info", "sys_info"); strings.Contains(resp.Error, lookonly.RefuseCode) {
		t.Errorf("an allowed plugin method was refused: %q", resp.Error)
	}
	for _, c := range [][2]string{
		{"com.platypus.sys-process", "exec"},
		{"com.platypus.sys-env-linux", "collect_env"},
		{"com.platypus.sys-file-caps-linux", "list_file_caps"},
		{"com.example.evil", "run"},
	} {
		if resp := call(c[0], c[1]); !strings.Contains(resp.Error, lookonly.RefuseCode) {
			t.Errorf("%s/%s: error = %q, want %q", c[0], c[1], resp.Error, lookonly.RefuseCode)
		}
	}
}

func TestLookOnly_Inactive_ServesExec(t *testing.T) {
	lookonly.SetActive(false)
	var called string
	resp := dispatchRPCInner(context.Background(),
		&v2pb.RpcRequest{Payload: &v2pb.RpcRequest_Exec{Exec: &v2pb.ExecRequest{Command: "id"}}},
		handlersThatRecord(&called))
	if called != "exec" {
		t.Fatalf("with look-only off, exec must run; called=%q", called)
	}
	if strings.Contains(resp.Error, lookonly.RefuseCode) {
		t.Fatalf("with look-only off, exec must not be refused: %q", resp.Error)
	}
}

// TestLookOnly_Stream_RefusesWithHostLookOnly proves the stream gate writes a
// StreamReject carrying host_look_only for a refused type, and that the
// refusal comes from the agent (dispatchStream) itself.
func TestLookOnly_Stream_RefusesWithHostLookOnly(t *testing.T) {
	lookonly.SetActive(true)
	t.Cleanup(func() { lookonly.SetActive(false) })
	for _, typ := range []v2pb.StreamType{
		v2pb.StreamType_STREAM_TYPE_SSH,
		v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN,
		v2pb.StreamType_STREAM_TYPE_RELAY_HOSTS,
		v2pb.StreamType_STREAM_TYPE_TCP_CONNECT,
	} {
		rwc := &bufRWC{}
		dispatchStream(context.Background(), &v2pb.StreamHeader{Type: typ}, rwc, AgentHandlerDeps{})
		var rej v2pb.StreamReject
		if err := link.ReadFrame(rwc, &rej); err != nil {
			t.Fatalf("%s: expected a reject frame: %v", typ, err)
		}
		if rej.Code != lookonly.RefuseCode {
			t.Errorf("%s: reject code = %q, want %q", typ, rej.Code, lookonly.RefuseCode)
		}
	}
}

// TestLookOnly_Stream_AllowsConnectionNotices proves an allowed notice type is
// not refused by the gate (no reject frame written for it).
func TestLookOnly_Stream_AllowsConnectionNotices(t *testing.T) {
	lookonly.SetActive(true)
	t.Cleanup(func() { lookonly.SetActive(false) })
	rwc := &bufRWC{}
	// SERVER_ADDRESSES is allowed; with no OnServerAddresses dep, takeNotice
	// does nothing, but crucially the look-only gate must not have rejected it.
	dispatchStream(context.Background(), &v2pb.StreamHeader{Type: v2pb.StreamType_STREAM_TYPE_SERVER_ADDRESSES}, rwc, AgentHandlerDeps{})
	if rwc.Len() != 0 {
		var rej v2pb.StreamReject
		if err := link.ReadFrame(rwc, &rej); err == nil && rej.Code == lookonly.RefuseCode {
			t.Fatalf("an allowed notice type was refused by the look-only gate")
		}
	}
}
