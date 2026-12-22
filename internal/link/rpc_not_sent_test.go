package link

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// CallRPC says for certain when the request never left, and only then.
func TestCallRPC_NotSent(t *testing.T) {
	exec := func(command string) *v2pb.RpcRequest {
		return &v2pb.RpcRequest{Payload: &v2pb.RpcRequest_Exec{Exec: &v2pb.ExecRequest{Command: command}}}
	}
	var notSent *NotSentError

	client, server := pairedSessions(t)
	accepted := make(chan struct{})
	go func() {
		defer close(accepted)
		_, stream, err := server.Accept()
		if err != nil {
			t.Errorf("accept: %v", err)
			return
		}
		var req v2pb.RpcRequest
		_ = ReadFrame(stream, &req)
		_ = stream.Close() // no answer
	}()
	_, err := CallRPC(context.Background(), client, exec(strings.Repeat("x", FrameMaxBytes)), "")
	if !errors.As(err, &notSent) || !errors.Is(err, ErrFrameTooLarge) {
		t.Errorf("oversized request: %v, want NotSentError", err)
	}
	if _, err = CallRPC(context.Background(), client, exec("\xff"), ""); !errors.As(err, &notSent) {
		t.Errorf("request that does not encode: %v, want NotSentError", err)
	}
	if _, err = CallRPC(context.Background(), client, exec("id"), ""); err == nil || errors.As(err, &notSent) {
		t.Errorf("no answer: %v, want an error that is not NotSentError", err)
	}
	<-accepted

	_ = client.Close()
	if _, err = CallRPC(context.Background(), client, exec("id"), ""); !errors.As(err, &notSent) || !strings.HasPrefix(err.Error(), "link: CallRPC open: ") {
		t.Errorf("closed session: %v, want NotSentError", err)
	}
}

// So does opening a stream whose header carries the request.
func TestOpen_NotSent(t *testing.T) {
	var notSent *NotSentError
	client, _ := pairedSessions(t)
	if _, err := client.Open(v2pb.StreamType_STREAM_TYPE_AGENT_UPGRADE, make([]byte, FrameMaxBytes+1), ""); !errors.As(err, &notSent) || !errors.Is(err, ErrFrameTooLarge) {
		t.Errorf("oversized header: %v, want NotSentError", err)
	}
	_ = client.Close()
	if _, err := client.Open(v2pb.StreamType_STREAM_TYPE_AGENT_UPGRADE, nil, ""); !errors.As(err, &notSent) {
		t.Errorf("closed session: %v, want NotSentError", err)
	}
	broken := NewRemoteSession(func(context.Context) (io.ReadWriteCloser, error) { return brokenStream{}, nil }, "")
	if _, err := broken.Open(v2pb.StreamType_STREAM_TYPE_AGENT_UPGRADE, nil, ""); err == nil || errors.As(err, &notSent) {
		t.Errorf("header write failed: %v, want an error that is not NotSentError", err)
	}
}

// brokenStream fails every write, as a session does that shuts down with
// data on its way.
type brokenStream struct{ io.ReadWriteCloser }

func (brokenStream) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
func (brokenStream) Close() error              { return nil }
