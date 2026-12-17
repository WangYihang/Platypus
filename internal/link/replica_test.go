package link

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func replicaPair(t *testing.T, clientSecret, serverSecret string) (net.Conn, []byte, net.Conn, []byte, error, error) {
	t.Helper()
	c, s := net.Pipe()
	t.Cleanup(func() { _ = c.Close(); _ = s.Close() })
	type res struct {
		conn  net.Conn
		hello []byte
		err   error
	}
	done := make(chan res, 1)
	go func() {
		conn, hello, err := ReplicaServerHandshake(s, ReplicaPSK([]byte(serverSecret)), func(peer []byte) ([]byte, error) {
			return append([]byte("server-of-"), peer...), nil
		})
		if err != nil {
			_ = s.Close()
		}
		done <- res{conn, hello, err}
	}()
	cc, chello, cerr := ReplicaClientHandshake(c, ReplicaPSK([]byte(clientSecret)), []byte("a"))
	if cerr != nil {
		_ = c.Close()
	}
	r := <-done
	return cc, chello, r.conn, r.hello, cerr, r.err
}

func TestReplicaHandshake_SharedSecret(t *testing.T) {
	cc, chello, sc, shello, cerr, serr := replicaPair(t, "s3cret", "s3cret")
	if cerr != nil || serr != nil {
		t.Fatalf("handshake: %v / %v", cerr, serr)
	}
	if string(shello) != "a" || string(chello) != "server-of-a" {
		t.Fatalf("hellos %q %q", shello, chello)
	}
	go func() { _, _ = cc.Write([]byte("ping")) }()
	buf := make([]byte, 4)
	if _, err := io.ReadFull(sc, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("transport: %q %v", buf, err)
	}
}

func TestReplicaHandshake_WrongSecretRejected(t *testing.T) {
	_, _, _, _, cerr, serr := replicaPair(t, "one", "two")
	if serr == nil || !errors.Is(serr, ErrHandshake) {
		t.Fatalf("server accepted a wrong secret: %v", serr)
	}
	if cerr == nil {
		t.Fatal("client completed against a wrong secret")
	}
}

func TestRemoteSession_OpensThroughOpener(t *testing.T) {
	a, b := net.Pipe()
	defer func() { _ = a.Close(); _ = b.Close() }()
	sess := NewRemoteSession(func(context.Context) (io.ReadWriteCloser, error) { return a, nil }, "lsid")
	if !sess.Remote() {
		t.Fatal("not remote")
	}
	got := make(chan *v2pb.StreamHeader, 1)
	go func() {
		var hdr v2pb.StreamHeader
		if err := ReadFrame(b, &hdr); err == nil {
			got <- &hdr
		}
		close(got)
	}()
	if _, err := sess.OpenContext(context.Background(), v2pb.StreamType_STREAM_TYPE_RPC, nil, "c1"); err != nil {
		t.Fatal(err)
	}
	hdr := <-got
	if hdr == nil || hdr.GetLinkSessionId() != "lsid" || hdr.GetCorrelationId() != "c1" {
		t.Fatalf("header %+v", hdr)
	}
	if _, _, err := sess.Accept(); err == nil {
		t.Fatal("Accept on a remote session")
	}
	if err := sess.Close(); err != nil {
		t.Fatal(err)
	}
}
