package agent

import (
	"context"
	"errors"
	"io"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/agent/runas"
	"github.com/WangYihang/Platypus/internal/log"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// serveAsUser serves the stream inside hdr as a user of the host: terminals
// and commands. All else is refused, as it would be done by the agent. The
// second barrier is in the plugin runtime, which refuses such a call every host
// function that works with the agent's rights (plugin.asUser).
func serveAsUser(ctx context.Context, hdr *v2pb.StreamHeader, stream io.ReadWriteCloser, deps AgentHandlerDeps) {
	var req v2pb.AsUserRequest
	if err := proto.Unmarshal(hdr.GetMetadata(), &req); err != nil {
		rejectStream(stream, "malformed_metadata", "parse AsUserRequest: "+err.Error())
		return
	}
	only := AgentHandlerDeps{}
	switch req.GetType() {
	case v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN:
		only.PluginStream = deps.PluginStream
	case v2pb.StreamType_STREAM_TYPE_RPC:
		only.RPC.Exec = deps.RPC.Exec
	default:
		rejectStream(stream, "unsupported_type", req.GetType().String()+" is not done as a user of the host")
		return
	}
	u, err := runas.Lookup(ctx, req.GetUser())
	if err != nil {
		code := runas.CodeLookupFailed
		if e, ok := errors.AsType[*runas.Error](err); ok {
			code = e.Code
		}
		log.Warn("agent: %s for %s as a user: %v", req.GetType(), hdr.GetCorrelationId(), err)
		rejectStream(stream, code, err.Error())
		return
	}
	inner := proto.CloneOf(hdr)
	inner.Type, inner.Metadata = req.GetType(), req.GetMetadata()
	dispatchAgentStream(runas.With(ctx, u), inner, stream, only)
}
