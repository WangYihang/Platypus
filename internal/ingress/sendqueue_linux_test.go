package ingress

import (
	"io"
	"net"
	"testing"
	"time"
)

// A client that does not read must not let the server write megabytes
// ahead: the progress of a download is counted as it is written.
func TestListen_SlowClientHoldsTheWriter(t *testing.T) {
	ln, err := Listen(t.Context(), "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()

	client, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()
	if err := client.(*net.TCPConn).SetReadBuffer(64 * 1024); err != nil {
		t.Fatal(err)
	}
	served, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = served.Close() }()

	// Reading some first lets the send buffer grow, as in a real download.
	go func() { _, _ = io.CopyN(io.Discard, client, 16<<20) }()
	total, chunk := 0, make([]byte, 16*1024)
	for {
		_ = served.SetWriteDeadline(time.Now().Add(time.Second))
		n, err := served.Write(chunk)
		total += n
		if err != nil {
			break
		}
	}
	if ahead := total - 16<<20; ahead > 1<<20 {
		t.Errorf("the server wrote %d bytes ahead of the client", ahead)
	}
}
