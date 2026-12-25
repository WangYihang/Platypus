package link

import (
	"context"
	"errors"
	"net"
	"runtime"
	"sync/atomic"
	"testing"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// stoppedConn holds one of its writes until released.
type stoppedConn struct {
	net.Conn
	left             atomic.Int32 // writes up to that one
	reached, release chan struct{}
}

func (c *stoppedConn) Write(b []byte) (int, error) {
	if c.left.Add(-1) == 0 {
		close(c.reached)
		<-c.release
	}
	return c.Conn.Write(b)
}

// A context that ends while the header of its stream is written ends this
// stream only: the peer still accepts the next one.
func TestOpenContext_CancelledInHeader(t *testing.T) {
	for name, write := range map[string]int32{ // of yamux; its first one opens the stream
		"before the length": 2,
		"after the length":  3,
	} {
		t.Run(name, func(t *testing.T) {
			near, far := net.Pipe()
			conn := &stoppedConn{Conn: near, reached: make(chan struct{}), release: make(chan struct{})}
			client, err := NewClientSession(conn)
			if err != nil {
				t.Fatal(err)
			}
			server, err := NewServerSession(far)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = client.Close(); _ = server.Close() })

			conn.left.Store(write)
			ctx, cancel := context.WithCancel(context.Background())
			opened := make(chan error, 1)
			go func() {
				_, err := client.OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_RPC, nil, "cancelled")
				opened <- err
			}()
			<-conn.reached
			cancel()
			for client.active.Load() > 0 { // until it is closed
				runtime.Gosched()
			}
			close(conn.release)
			if err := <-opened; !errors.Is(err, context.Canceled) {
				t.Fatalf("OpenContext = %v", err)
			}

			go func() { _, _ = client.Open(v2pb.StreamType_STREAM_TYPE_RPC, nil, "next") }()
			err = endsWithin(t, func() error {
				hdr, _, err := server.Accept()
				if err == nil && hdr.GetCorrelationId() != "next" {
					err = errors.New("accepted " + hdr.GetCorrelationId())
				}
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := client.Ping(); err != nil {
				t.Error(err)
			}
		})
	}
}

// Accept goes on after streams without a whole header, and still ends with the
// session.
func TestAccept_EndsWithTheSessionOnly(t *testing.T) {
	client, server := pairedSessions(t)
	for _, sent := range [][]byte{nil, {0, 0}, {0, 0, 0, 9, 1}, {0xff, 0xff, 0xff, 0xff}, {0, 0, 0, 1, 0xff}} {
		stream, err := client.OpenRaw(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(sent) > 0 {
			if _, err := stream.Write(sent); err != nil {
				t.Fatal(err)
			}
		}
		_ = stream.Close()
	}
	accept := func() error { _, _, err := server.Accept(); return err }
	if _, err := client.Open(v2pb.StreamType_STREAM_TYPE_RPC, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := endsWithin(t, accept); err != nil {
		t.Fatal(err)
	}
	_ = client.Close()
	if err := endsWithin(t, accept); err == nil {
		t.Fatal("Accept succeeded on a closed session")
	}
}
