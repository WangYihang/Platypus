package sshserve

import (
	"context"
	"io"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// deafConn is a connection of which Close wakes nothing and a Write can hang.
type deafConn struct {
	in     io.Reader
	out    io.Writer
	hangs  atomic.Bool
	closed atomic.Bool
}

func (c *deafConn) Read(p []byte) (int, error) { return c.in.Read(p) }
func (c *deafConn) Write(p []byte) (int, error) {
	if c.hangs.Load() {
		select {}
	}
	return c.out.Write(p)
}
func (c *deafConn) Close() error { c.closed.Store(true); return nil }

// direct is a client without ssh, and Serve with ctx and o on a deafConn.
func direct(t *testing.T, ctx context.Context, o Options) (*ssh.Client, *deafConn, <-chan error) {
	t.Helper()
	in, toServer := io.Pipe()
	fromServer, out := io.Pipe()
	t.Cleanup(func() { _ = toServer.Close(); _ = fromServer.Close() })
	conn := &deafConn{in: in, out: out}
	done := make(chan error, 1)
	go func() {
		err := Serve(ctx, conn, o)
		_ = out.Close() // for the client
		done <- err
	}()
	c, channels, requests, err := ssh.NewClientConn(newStream(pair{fromServer, toServer}), "", &ssh.ClientConfig{HostKeyCallback: ssh.InsecureIgnoreHostKey()}) //nolint:gosec // G106: a test
	if err != nil {
		t.Fatal(err)
	}
	return ssh.NewClient(c, channels, requests), conn, done
}

type pair struct {
	io.Reader
	io.WriteCloser
}

func returned(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(15 * time.Second):
		buf := make([]byte, 1<<20)
		t.Fatalf("Serve does not return\n%s", buf[:runtime.Stack(buf, true)])
		return nil
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never: " + what)
		}
	}
}
