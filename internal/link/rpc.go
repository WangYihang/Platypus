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

// CallRPC is the caller-side RPC primitive. It opens a new
// STREAM_TYPE_RPC stream on sess, writes exactly one RpcRequest
// frame, reads exactly one RpcResponse frame, and closes the
// stream. Context cancellation / deadline aborts the call cleanly
// — the underlying stream is closed, releasing any server-side
// reader blocked on it.
//
// correlationID identifies a single request/response pair and is
// echoed in StreamHeader.correlation_id so both peers can grep one
// round-trip out of the log stream. The link-session id (stable for
// the lifetime of the agent connection) is read off sess itself —
// callers no longer need to thread it explicitly.
//
// Errors mean "the RPC did not complete"; callers must not
// interpret a nil err + populated RpcResponse.Error as anything
// other than a service-level failure reported by the peer. An error
// wrapping *NotSentError means the request never left.
func CallRPC(ctx context.Context, sess *Session, req *v2pb.RpcRequest, correlationID string) (*v2pb.RpcResponse, error) {
	if req == nil {
		return nil, errors.New("link: CallRPC: nil request")
	}

	payload, err := encodeFrame(req)
	if err != nil {
		return nil, &NotSentError{Err: fmt.Errorf("link: CallRPC write: %w", err)}
	}
	stream, err := sess.OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_RPC, nil, correlationID)
	if err != nil {
		return nil, &NotSentError{Err: fmt.Errorf("link: CallRPC open: %w", err)}
	}
	// Closing on every path; a done-channel pattern lets us close
	// the stream from the ctx watcher so a blocked ReadFrame
	// returns promptly.
	closed := make(chan struct{})
	defer func() {
		_ = stream.Close()
		close(closed)
	}()
	go func() {
		select {
		case <-ctx.Done():
			_ = stream.Close()
		case <-closed:
		}
	}()

	if err := writeFramePayload(stream, payload); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("link: CallRPC write: %w", err)
	}

	var resp v2pb.RpcResponse
	if err := ReadFrame(stream, &resp); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return &resp, nil
}
