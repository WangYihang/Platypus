package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/WangYihang/Platypus/internal/agent/lookonly"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// AgentRPCHandlers has a function for each kind of request. A nil one answers
// "unsupported", so that the server can tell it from a failure.
type AgentRPCHandlers struct {
	Exec               func(ctx context.Context, req *v2pb.ExecRequest) *v2pb.ExecResponse
	ListDir            func(ctx context.Context, req *v2pb.ListDirRequest) *v2pb.ListDirResponse
	Stat               func(ctx context.Context, req *v2pb.StatRequest) *v2pb.StatResponse
	Delete             func(ctx context.Context, req *v2pb.DeleteRequest) *v2pb.DeleteResponse
	Rename             func(ctx context.Context, req *v2pb.RenameRequest) *v2pb.RenameResponse
	Mkdir              func(ctx context.Context, req *v2pb.MkdirRequest) *v2pb.MkdirResponse
	Chmod              func(ctx context.Context, req *v2pb.ChmodRequest) *v2pb.ChmodResponse
	SysInfo            func(ctx context.Context, req *v2pb.SysInfoRequest) *v2pb.SysInfoResponse
	ProcessList        func(ctx context.Context, req *v2pb.ProcessListRequest) *v2pb.ProcessListResponse
	SecurityScan       func(ctx context.Context, req *v2pb.SecurityScanRequest) *v2pb.SecurityScanResponse
	ListSecurityChecks func(ctx context.Context, req *v2pb.ListSecurityChecksRequest) *v2pb.ListSecurityChecksResponse
	ConfigAudit        func(ctx context.Context, req *v2pb.ConfigAuditRequest) *v2pb.ConfigAuditResponse
	ListConfigAuditors func(ctx context.Context, req *v2pb.ListConfigAuditorsRequest) *v2pb.ListConfigAuditorsResponse
	Neighbours         func(ctx context.Context, req *v2pb.NeighboursRequest) *v2pb.NeighboursResponse
	ConnectCheck       func(ctx context.Context, req *v2pb.ConnectCheckRequest) *v2pb.ConnectCheckResponse

	// PluginCall is the single dispatch hook for the plugin system:
	// the registry routes by plugin_id+method, so adding a plugin
	// never requires another field here. nil means the agent was
	// built without the plugin runtime wired in.
	PluginCall func(ctx context.Context, req *v2pb.PluginCallRequest) *v2pb.PluginCallResponse
}

// streamCtxKey carries per-stream identifiers (correlation_id,
// link_session_id) so dispatchRPC can include them in log lines
// without widening any function signatures. All fields are unset /
// empty when the StreamHeader didn't carry the matching value.
type streamCtxKey struct{}

type streamCtx struct {
	correlationID string
	linkSessionID string
}

// ContextWithStreamIDs returns a copy of ctx tagged with the per-stream
// identifiers parsed off StreamHeader. dispatchAgentStream calls this
// once per accepted stream so RPC handlers and any logs they emit can
// echo the same values the server stamped on the wire.
func ContextWithStreamIDs(ctx context.Context, correlationID, linkSessionID string) context.Context {
	return context.WithValue(ctx, streamCtxKey{}, streamCtx{
		correlationID: correlationID,
		linkSessionID: linkSessionID,
	})
}

// streamIDsFromContext is the reader; both fields default to "" when
// the context wasn't seeded.
func streamIDsFromContext(ctx context.Context) (correlationID, linkSessionID string) {
	if v, ok := ctx.Value(streamCtxKey{}).(streamCtx); ok {
		return v.correlationID, v.linkSessionID
	}
	return "", ""
}

// CorrelationIDFromContext exposes just the correlation id for handlers
// that want to thread it into sub-spans (e.g. process_list emitting
// its own enumerate / completion lines under the same id).
func CorrelationIDFromContext(ctx context.Context) string {
	c, _ := streamIDsFromContext(ctx)
	return c
}

// LinkSessionIDFromContext is the matching getter for the per-link id.
func LinkSessionIDFromContext(ctx context.Context) string {
	_, l := streamIDsFromContext(ctx)
	return l
}

// tooLarge is the answer in place of one that no frame can hold.
const tooLarge = "answer_too_large: the result is larger than 1 MiB, the most that an agent sends at once"

// ServeRPCStream reads one RpcRequest, calls the handler for it, writes one
// RpcResponse and closes the stream. It returns only errors of the wire; those
// of the handler are in RpcResponse.Error.
func ServeRPCStream(ctx context.Context, stream io.ReadWriteCloser, handlers AgentRPCHandlers) error {
	defer func() { _ = stream.Close() }()

	var req v2pb.RpcRequest
	if err := link.ReadFrame(stream, &req); err != nil {
		return fmt.Errorf("agent: ServeRPCStream read: %w", err)
	}
	resp := dispatchRPC(ctx, &req, handlers)
	err := link.WriteFrame(stream, resp)
	if errors.Is(err, link.ErrFrameTooLarge) { // nothing of it was sent
		log.L.WarnContext(ctx, "rpc.serve.too_large", "rpc_method", log.RPCMethodName(req.GetPayload()), "error", err.Error())
		err = link.WriteFrame(stream, &v2pb.RpcResponse{Error: tooLarge})
	}
	if err != nil {
		return fmt.Errorf("agent: ServeRPCStream write: %w", err)
	}
	return nil
}

// dispatchRPC logs the start and the end of dispatchRPCInner: rpc.serve.start,
// then .ok, .app_error (the answer has an Error) or .empty_response.
// correlation_id and link_session_id are those of the StreamHeader, so one
// search finds the lines of both sides.
func dispatchRPC(ctx context.Context, req *v2pb.RpcRequest, h AgentRPCHandlers) *v2pb.RpcResponse {
	start := time.Now()
	method := log.RPCMethodName(req.GetPayload())
	correlationID, linkSessionID := streamIDsFromContext(ctx)
	requestAttr := log.RPCRequestAttr(req.GetPayload())

	baseFields := []any{
		"link_session_id", linkSessionID,
		"correlation_id", correlationID,
		"rpc_method", method,
		requestAttr,
	}

	ctx, span := startServeSpan(ctx, method, correlationID)
	defer span.End()
	log.L.InfoContext(ctx, "rpc.serve.start", baseFields...)
	resp := dispatchRPCInner(ctx, req, h)
	endServeSpan(span, resp)
	elapsed := time.Since(start).Milliseconds()
	switch {
	case resp == nil:
		log.L.WarnContext(ctx, "rpc.serve.empty_response", append(baseFields, "elapsed_ms", elapsed)...)
	case resp.GetError() != "":
		log.L.WarnContext(ctx, "rpc.serve.app_error", append(baseFields,
			"elapsed_ms", elapsed,
			"error", resp.GetError(),
		)...)
	default:
		log.L.InfoContext(ctx, "rpc.serve.ok", append(baseFields,
			"elapsed_ms", elapsed,
			log.RPCResponseAttr(resp.GetPayload()),
		)...)
	}
	return resp
}

// dispatchRPCInner is the pure routing logic: pick the handler for
// the request's payload type, invoke it, wrap the result into an
// RpcResponse. Separated so unit tests can exercise the dispatch
// logic without a real io.ReadWriteCloser.
func dispatchRPCInner(ctx context.Context, req *v2pb.RpcRequest, h AgentRPCHandlers) *v2pb.RpcResponse {
	// On a look-only host, an RPC that runs, writes or connects is refused by
	// its method before any handler sees it (docs/design/look-only.md). The
	// methods that only look are served; plugin_call is looked at by its plugin
	// and method in its own case below.
	if resp := lookOnlyRPCRefusal(req); resp != nil {
		return resp
	}
	switch p := req.Payload.(type) {
	case *v2pb.RpcRequest_Exec:
		if h.Exec == nil {
			return unsupported("exec")
		}
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Exec{Exec: h.Exec(ctx, p.Exec)}}
	case *v2pb.RpcRequest_ListDir:
		if h.ListDir == nil {
			return unsupported("list_dir")
		}
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ListDir{ListDir: h.ListDir(ctx, p.ListDir)}}
	case *v2pb.RpcRequest_Stat:
		if h.Stat == nil {
			return unsupported("stat")
		}
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Stat{Stat: h.Stat(ctx, p.Stat)}}
	case *v2pb.RpcRequest_Delete:
		if h.Delete == nil {
			return unsupported("delete")
		}
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Delete{Delete: h.Delete(ctx, p.Delete)}}
	case *v2pb.RpcRequest_Rename:
		if h.Rename == nil {
			return unsupported("rename")
		}
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Rename{Rename: h.Rename(ctx, p.Rename)}}
	case *v2pb.RpcRequest_Mkdir:
		if h.Mkdir == nil {
			return unsupported("mkdir")
		}
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Mkdir{Mkdir: h.Mkdir(ctx, p.Mkdir)}}
	case *v2pb.RpcRequest_Chmod:
		if h.Chmod == nil {
			return unsupported("chmod")
		}
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Chmod{Chmod: h.Chmod(ctx, p.Chmod)}}
	case *v2pb.RpcRequest_SysInfo:
		if h.SysInfo == nil {
			return unsupported("sys_info")
		}
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_SysInfo{SysInfo: h.SysInfo(ctx, p.SysInfo)}}
	case *v2pb.RpcRequest_ProcessList:
		if h.ProcessList == nil {
			return unsupported("process_list")
		}
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ProcessList{ProcessList: h.ProcessList(ctx, p.ProcessList)}}
	case *v2pb.RpcRequest_SecurityScan:
		if h.SecurityScan == nil {
			return unsupported("security_scan")
		}
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_SecurityScan{SecurityScan: h.SecurityScan(ctx, p.SecurityScan)}}
	case *v2pb.RpcRequest_ListSecurityChecks:
		if h.ListSecurityChecks == nil {
			return unsupported("list_security_checks")
		}
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ListSecurityChecks{ListSecurityChecks: h.ListSecurityChecks(ctx, p.ListSecurityChecks)}}
	case *v2pb.RpcRequest_ConfigAudit:
		if h.ConfigAudit == nil {
			return unsupported("config_audit")
		}
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ConfigAudit{ConfigAudit: h.ConfigAudit(ctx, p.ConfigAudit)}}
	case *v2pb.RpcRequest_ListConfigAuditors:
		if h.ListConfigAuditors == nil {
			return unsupported("list_config_auditors")
		}
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ListConfigAuditors{ListConfigAuditors: h.ListConfigAuditors(ctx, p.ListConfigAuditors)}}
	case *v2pb.RpcRequest_Neighbours:
		return serveNeighbours(ctx, p.Neighbours, h)
	case *v2pb.RpcRequest_ConnectCheck:
		return serveConnectCheck(ctx, p.ConnectCheck, h)
	case *v2pb.RpcRequest_PluginCall:
		return servePluginCall(ctx, p.PluginCall, h)
	default:
		return &v2pb.RpcResponse{Error: "agent: unknown RPC payload type"}
	}
}

// lookOnlyRPCRefusal refuses, on a look-only host, an RPC whose method runs,
// writes or connects, before any handler sees it. It returns nil when the host
// is not look-only or the method is served. plugin_call is handled per plugin
// and method in servePluginCall, not here.
func lookOnlyRPCRefusal(req *v2pb.RpcRequest) *v2pb.RpcResponse {
	if !lookonly.Active() {
		return nil
	}
	if v, _ := lookonly.RPCMethodVerdict(rpcMethodName(req)); v == lookonly.Refuse {
		return &v2pb.RpcResponse{Error: lookonly.RefuseMessage()}
	}
	return nil
}

// servePluginCall dispatches plugin_call, refusing it on a look-only host when
// the plugin and method are not among those a look-only host serves.
func servePluginCall(ctx context.Context, req *v2pb.PluginCallRequest, h AgentRPCHandlers) *v2pb.RpcResponse {
	if h.PluginCall == nil {
		return unsupported("plugin_call")
	}
	if lookonly.Active() && !lookonly.PluginCallAllowed(req.GetPluginId(), req.GetMethod()) {
		return &v2pb.RpcResponse{Error: lookonly.RefuseMessage()}
	}
	return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_PluginCall{PluginCall: h.PluginCall(ctx, req)}}
}

func serveNeighbours(ctx context.Context, req *v2pb.NeighboursRequest, h AgentRPCHandlers) *v2pb.RpcResponse {
	if h.Neighbours == nil {
		return unsupported("neighbours")
	}
	return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Neighbours{Neighbours: h.Neighbours(ctx, req)}}
}

func serveConnectCheck(ctx context.Context, req *v2pb.ConnectCheckRequest, h AgentRPCHandlers) *v2pb.RpcResponse {
	if h.ConnectCheck == nil {
		return unsupported("connect_check")
	}
	return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ConnectCheck{ConnectCheck: h.ConnectCheck(ctx, req)}}
}

func unsupported(name string) *v2pb.RpcResponse {
	return &v2pb.RpcResponse{Error: "agent: RPC not supported by this agent: " + name}
}

// rpcMethodName is the look-only name of an RPC request's method: the proto
// field name of the payload oneof member that is set, which is exactly the
// method name RPCMethodVerdict and the dispatch switch use. An unset payload
// returns "", which RPCMethodVerdict refuses. Reading it from the descriptor
// keeps it in step with the proto without a parallel switch to maintain.
func rpcMethodName(req *v2pb.RpcRequest) string {
	m := req.ProtoReflect()
	fd := m.WhichOneof(m.Descriptor().Oneofs().ByName("payload"))
	if fd == nil {
		return ""
	}
	return string(fd.Name())
}
