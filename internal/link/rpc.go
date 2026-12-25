package link

import (
	"context"
	"errors"
	"fmt"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// NotSentError is a CallRPC or OpenContext failure from before the
// request left: the peer never saw it, so the call certainly had no
// effect. After any other error the peer may have received the request
// and acted on it.
type NotSentError struct{ Err error }

func (e *NotSentError) Error() string { return e.Err.Error() }
func (e *NotSentError) Unwrap() error { return e.Err }

// CallRPC opens a stream on sess, writes req and reads one response. The end
// of ctx aborts it at once, also when the peer stays silent. correlationID
// goes into the logs of both sides.
//
// An error means that the call did not complete, and one wrapping
// *NotSentError that the request never left. A failure the peer reports is in
// RpcResponse.Error, with a nil error.
func CallRPC(ctx context.Context, sess *Session, req *v2pb.RpcRequest, correlationID string) (*v2pb.RpcResponse, error) {
	return CallRPCOn(ctx, sess, v2pb.StreamType_STREAM_TYPE_RPC, nil, req, correlationID)
}

// CallRPCOn is CallRPC on a stream of another type that carries one RPC. If the
// peer closed it without reading req, the answer says why.
func CallRPCOn(ctx context.Context, sess *Session, typ v2pb.StreamType, metadata []byte, req *v2pb.RpcRequest, correlationID string) (*v2pb.RpcResponse, error) {
	if req == nil {
		return nil, errors.New("link: CallRPC: nil request")
	}

	payload, err := encodeFrame(req)
	if err != nil {
		return nil, &NotSentError{Err: fmt.Errorf("link: CallRPC write: %w", err)}
	}
	stream, err := sess.OpenContext(ctx, typ, metadata, correlationID)
	if err != nil {
		return nil, &NotSentError{Err: fmt.Errorf("link: CallRPC open: %w", err)}
	}
	defer func() { _ = stream.Close() }()

	var resp v2pb.RpcResponse
	if err := writeFramePayload(stream, payload); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if ReadFrame(stream, &resp) == nil {
			return &resp, nil
		}
		return nil, fmt.Errorf("link: CallRPC write: %w", err)
	}
	if err := ReadFrame(stream, &resp); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return &resp, nil
}
