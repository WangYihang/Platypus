package core

import (
	"context"
	"errors"
	"fmt"
	"io"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/hostuser"
	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Every stream to an agent is opened here, and whoever opens one says as whom:
// the agent itself, or a user of its host (docs/design/run-as-user.md).
// TestAgentsAreCalledThroughCore finds code that goes around it.

// AgentStreams opens streams to an agent as one user.
type AgentStreams struct {
	sess *link.Session
	as   authz.HostUser
}

// Streams opens streams on sess as the user as.
func Streams(sess *link.Session, as authz.HostUser) *AgentStreams { return &AgentStreams{sess, as} }

// OpenContext is link.Session.OpenContext. As a user of the host it opens only
// what the agent does as one, and ReadProcessOpen reads the answer.
func (a *AgentStreams) OpenContext(ctx context.Context, typ v2pb.StreamType, metadata []byte, correlationID string) (io.ReadWriteCloser, error) {
	typ, metadata, err := asUser(a.as, typ, metadata)
	if err != nil {
		return nil, &link.NotSentError{Err: err}
	}
	return a.sess.OpenContext(ctx, typ, metadata, correlationID)
}

// CallRPC is link.CallRPC. An agent that cannot do it as the user of the host
// did not do it at all, and the error is a *HostUserError.
func (a *AgentStreams) CallRPC(ctx context.Context, req *v2pb.RpcRequest, correlationID string) (*v2pb.RpcResponse, error) {
	if a.as.Name() != "" && req.GetExec() == nil {
		return nil, &link.NotSentError{Err: fmt.Errorf("core: only a command is run as a user of the host, not %T", req.GetPayload())}
	}
	typ, metadata, err := asUser(a.as, v2pb.StreamType_STREAM_TYPE_RPC, nil)
	if err != nil {
		return nil, &link.NotSentError{Err: err}
	}
	if typ == v2pb.StreamType_STREAM_TYPE_RPC {
		return link.CallRPC(ctx, a.sess, req, correlationID)
	}
	resp, err := link.CallRPCOn(ctx, a.sess, typ, metadata, req, correlationID)
	if err != nil {
		return nil, err
	}
	if refused := hostUserError(resp); refused != nil {
		return nil, refused
	}
	return resp, nil
}

// asUser wraps a stream for a user of the host. An agent that does not know the
// wrapping refuses it.
func asUser(as authz.HostUser, typ v2pb.StreamType, metadata []byte) (v2pb.StreamType, []byte, error) {
	switch {
	case !as.Decided():
		return 0, nil, errors.New("core: nobody said as whom to call the agent")
	case as.Name() == "":
		return typ, metadata, nil
	case typ != v2pb.StreamType_STREAM_TYPE_RPC && typ != v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN:
		return 0, nil, fmt.Errorf("core: %s is not done as a user of the host", typ)
	}
	wrapped, err := proto.Marshal(&v2pb.AsUserRequest{User: as.Name(), Type: typ, Metadata: metadata})
	return v2pb.StreamType_STREAM_TYPE_AS_USER, wrapped, err
}

// HostUserError is the answer of an agent that could not become the user of the
// host. It did nothing.
type HostUserError struct {
	// Code is one of package hostuser.
	Code    string
	Message string
}

func (e *HostUserError) Error() string {
	if e.Code == hostuser.CodeUnsupported {
		return "the agent of this host is too old to run something as a chosen user: upgrade the agent"
	}
	return e.Message
}

// ReadProcessOpen reads what the agent answers to PROCESS_OPEN, also as a user
// of the host: then the error may be a *HostUserError.
func ReadProcessOpen(stream io.Reader) (*v2pb.ProcessOpenResponse, error) {
	var ack v2pb.ProcessOpenResponse
	if err := link.ReadFrame(stream, &ack); err != nil {
		return nil, err
	}
	if refused := hostUserError(&ack); refused != nil {
		return nil, refused
	}
	return &ack, nil
}

// hostUserError finds a StreamReject that was read as answer. The fields that
// answer does not have are still in it.
func hostUserError(answer proto.Message) *HostUserError {
	raw, err := proto.Marshal(answer)
	var rej v2pb.StreamReject
	if err != nil || proto.Unmarshal(raw, &rej) != nil || !hostuser.IsCode(rej.GetCode()) {
		return nil
	}
	return &HostUserError{Code: rej.GetCode(), Message: rej.GetMessage()}
}
