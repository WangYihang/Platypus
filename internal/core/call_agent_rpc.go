package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/metrics"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// ErrAgentNotConnected is returned by CallAgentRPC when the
// supplied agent_id has no live Session registered in the
// AgentLinkService. REST handlers propagate this as a 404 / 503.
type ErrAgentNotConnected struct{ AgentID string }

func (e *ErrAgentNotConnected) Error() string {
	return fmt.Sprintf("core: no live v2 session for agent %q", e.AgentID)
}

// CallAgentRPC calls the agent over its link, with a typed error when it is
// not connected. as is who runs it on the host. It logs rpc.call.start and then one of rpc.call.ok, app_error
// (the agent reports a failure), transport_error or agent_offline.
func CallAgentRPC(ctx context.Context, svc *AgentLinkService, as authz.HostUser, agentID string, req *v2pb.RpcRequest) (*v2pb.RpcResponse, error) {
	if svc == nil {
		return nil, fmt.Errorf("core: CallAgentRPC: nil AgentLinkService")
	}
	method := log.RPCMethodName(req.GetPayload())
	ctx, span := startRPCSpan(ctx, agentID, method, req)
	defer span.End()
	correlationID := newCorrelationID()
	requestAttr := log.RPCRequestAttr(req.GetPayload())
	start := time.Now()

	sess, linkSessionID, ok := svc.GetWithSessionID(agentID)
	baseFields := []any{
		"agent_id", agentID,
		"link_session_id", linkSessionID,
		"correlation_id", correlationID,
		"rpc_method", method,
		requestAttr,
	}
	if as.Name() != "" {
		baseFields = append(baseFields, "host_user", as.Name())
	}
	log.L.InfoContext(ctx, "rpc.call.start", baseFields...)

	if !ok {
		metrics.ObserveAgentRPC(method, req.GetPluginCall(), metrics.RPCAgentOffline, 0)
		endRPCSpan(span, metrics.RPCAgentOffline, nil, errAgentOffline)
		log.L.WarnContext(ctx, "rpc.call.agent_offline", append(baseFields,
			"elapsed_ms", time.Since(start).Milliseconds(),
		)...)
		return nil, &ErrAgentNotConnected{AgentID: agentID}
	}

	resp, err := Streams(sess, as).CallRPC(ctx, req, correlationID)
	elapsedDur := time.Since(start)
	elapsed := elapsedDur.Milliseconds()
	result := rpcResult(resp, err)
	metrics.ObserveAgentRPC(method, req.GetPluginCall(), result, elapsedDur)
	endRPCSpan(span, result, resp, err)
	switch {
	case err != nil:
		log.L.WarnContext(ctx, "rpc.call.transport_error", append(baseFields,
			"elapsed_ms", elapsed,
			"error", err.Error(),
		)...)
	case resp != nil && resp.GetError() != "":
		log.L.WarnContext(ctx, "rpc.call.app_error", append(baseFields,
			"elapsed_ms", elapsed,
			"error", resp.GetError(),
		)...)
	default:
		log.L.InfoContext(ctx, "rpc.call.ok", append(baseFields,
			"elapsed_ms", elapsed,
			log.RPCResponseAttr(resp.GetPayload()),
		)...)
	}
	return resp, err
}

// rpcResult classifies an RPC outcome for metrics. A plugin call
// whose plugin reported an error is an app_error too.
func rpcResult(resp *v2pb.RpcResponse, err error) string {
	_, noUser := errors.AsType[*HostUserError](err)
	_, missing := errors.AsType[*PluginMissingError](err)
	switch {
	case noUser, missing:
		return metrics.RPCAppError
	case err != nil:
		return metrics.RPCTransportError
	case resp.GetError() != "", resp.GetPluginCall().GetError() != "":
		return metrics.RPCAppError
	}
	return metrics.RPCOK
}

// newCorrelationID returns 8 hex chars of crypto/rand for log
// correlation. Travels in StreamHeader.correlation_id so the agent
// echoes the same id and a single grep can pull both sides of one
// round-trip out of the log stream. Not a wire authentication value.
func newCorrelationID() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "00000000"
	}
	return hex.EncodeToString(b[:])
}
