package link

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// endsWithin fails the test when fn has not returned after 5 seconds.
func endsWithin(t *testing.T, fn func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- fn() }()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting 5 s later")
		return nil
	}
}

// acceptStreams runs serve on every stream the session accepts.
func acceptStreams(s *Session, serve func(io.ReadWriteCloser)) {
	go func() {
		for {
			_, stream, err := s.Accept()
			if err != nil {
				return
			}
			go serve(stream)
		}
	}()
}

// A call ends with its context, also when the agent stays silent or
// does not read the request.
func TestCallRPCEndsWithItsContext(t *testing.T) {
	for name, tc := range map[string]struct {
		serve   func(io.ReadWriteCloser)
		command string
	}{
		"no answer": {func(s io.ReadWriteCloser) { _, _ = io.Copy(io.Discard, s) }, "id"},
		"not read":  {func(io.ReadWriteCloser) {}, strings.Repeat("x", FrameMaxBytes-100)},
	} {
		t.Run(name, func(t *testing.T) {
			client, server := pairedSessions(t)
			acceptStreams(server, tc.serve)
			ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
			defer cancel()
			err := endsWithin(t, func() error {
				_, err := CallRPC(ctx, client, &v2pb.RpcRequest{Payload: &v2pb.RpcRequest_Exec{Exec: &v2pb.ExecRequest{Command: tc.command}}}, "")
				return err
			})
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

// The same for a read of a stream opened with a context.
func TestOpenContext_ReadEndsWithContext(t *testing.T) {
	client, server := pairedSessions(t)
	acceptStreams(server, func(s io.ReadWriteCloser) { _, _ = io.Copy(io.Discard, s) })
	ctx, cancel := context.WithCancel(context.Background())
	stream, err := client.OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_FILE_READ, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(100*time.Millisecond, cancel)
	if err := endsWithin(t, func() error { _, err := stream.Read(make([]byte, 1)); return err }); err == nil {
		t.Fatal("read succeeded")
	}
}

// A stream closed before its context ends is not touched by it: the
// peer gets everything written, then the end.
func TestOpenContext_ClosedBeforeContext(t *testing.T) {
	client, server := pairedSessions(t)
	want := bytes.Repeat([]byte("0123456789"), 300_000)
	got := make(chan []byte, 1)
	acceptStreams(server, func(s io.ReadWriteCloser) {
		time.Sleep(200 * time.Millisecond)
		b, err := io.ReadAll(s)
		if err != nil {
			t.Errorf("peer's read: %v", err)
		}
		got <- b
		_ = s.Close()
	})
	ctx, cancel := context.WithCancel(context.Background())
	stream, err := client.OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_FILE_WRITE, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stream.Write(want); err != nil {
		t.Fatal(err)
	}
	_ = stream.Close()
	cancel()
	if b := <-got; !bytes.Equal(b, want) {
		t.Fatalf("peer got %d bytes of %d", len(b), len(want))
	}
}

// A deadline for one direction leaves the other one usable.
func TestOpenContext_DeadlinePerDirection(t *testing.T) {
	client, server := pairedSessions(t)
	stream, err := client.OpenContext(context.Background(), v2pb.StreamType_STREAM_TYPE_FILE_READ, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()
	_, peer, err := server.Accept()
	if err != nil {
		t.Fatal(err)
	}
	d := stream.(interface {
		SetReadDeadline(time.Time) error
		SetWriteDeadline(time.Time) error
	})
	if err := d.SetReadDeadline(time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := stream.Read(make([]byte, 1)); err == nil {
		t.Error("the read did not end")
	}
	if _, err := stream.Write([]byte("a")); err != nil {
		t.Error(err)
	}
	if _, err := io.ReadFull(peer, make([]byte, 1)); err != nil {
		t.Error(err)
	}
	if err := d.SetWriteDeadline(time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := stream.Write(make([]byte, 1<<20)); err == nil {
		t.Error("the write did not end")
	}
}
