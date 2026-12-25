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

// serveAsUser serves the stream inside hdr as a user of the host: terminals,
// commands and files. All else is refused, as it would be done by the agent. The
// second barrier is in the plugin runtime, which refuses such a call every host
// function that works with the agent's rights (plugin.asUser). It also refuses
// the file requests where the agent cannot use files as another user.
func serveAsUser(ctx context.Context, hdr *v2pb.StreamHeader, stream io.ReadWriteCloser, deps AgentHandlerDeps) {
	var req v2pb.AsUserRequest
	if err := proto.Unmarshal(hdr.GetMetadata(), &req); err != nil {
		rejectStream(stream, "malformed_metadata", "parse AsUserRequest: "+err.Error())
		return
	}
	only := AgentHandlerDeps{}
	switch t := req.GetType(); {
	case t == v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN, isFileStream(t):
		only.PluginStream = deps.PluginStream
	case t == v2pb.StreamType_STREAM_TYPE_SSH:
		only.SSH, only.Terminals = deps.SSH, deps.Terminals
	case t == v2pb.StreamType_STREAM_TYPE_RPC:
		h := deps.RPC
		only.RPC = AgentRPCHandlers{Exec: h.Exec, ListDir: h.ListDir, Stat: h.Stat, Delete: h.Delete, Rename: h.Rename, Mkdir: h.Mkdir, Chmod: h.Chmod}
	default:
		rejectStream(stream, "unsupported_type", req.GetType().String()+" is not done as a user of the host")
		return
	}
	find := runas.Lookup
	if req.GetSignedIn() {
		if req.GetType() != v2pb.StreamType_STREAM_TYPE_FILE_UPLOAD {
			rejectStream(stream, "unsupported_type", req.GetType().String()+" is not done as who is signed in")
			return
		}
		find = runas.SignedIn
	}
	u, err := find(ctx, req.GetUser())
	if err == nil && isFileStream(req.GetType()) {
		err = u.Do(func() {}) // whether it can
	}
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

func isFileStream(t v2pb.StreamType) bool {
	switch t {
	case v2pb.StreamType_STREAM_TYPE_FILE_READ, v2pb.StreamType_STREAM_TYPE_FILE_SCAN, v2pb.StreamType_STREAM_TYPE_FILE_ARCHIVE,
		v2pb.StreamType_STREAM_TYPE_FILE_WRITE, v2pb.StreamType_STREAM_TYPE_FILE_UPLOAD:
		return true
	}
	return false
}
