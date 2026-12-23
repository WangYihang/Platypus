package forward

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"slices"
	"testing"
	"time"
)

func head(kind uint32, n int) []byte { return binary.BigEndian.AppendUint32(nil, kind|uint32(n)) }

// What a peer may not send ends the connection as an error.
func TestConn_RefusesWrongPieces(t *testing.T) {
	full := slices.Repeat(append(head(kindData, maxPiece), make([]byte, maxPiece)...), streamWindow/(maxPiece+overhead)+1)
	for name, sent := range map[string][]byte{
		"unknown kind":         head(3<<30, 1),
		"too large":            head(kindData, maxPiece+1),
		"more than the window": full,
		"data after the end":   append(head(kindData, 0), append(head(kindData, 1), 'x')...),
		"taken more than fits": head(kindTaken, streamWindow+1),
	} {
		a, b := net.Pipe()
		go func() { _, _ = io.Copy(io.Discard, b) }()
		c := newConn(a)
		go func() { _, _ = b.Write(sent) }()
		select {
		case <-c.done:
			if !errors.Is(c.err, errProtocol) {
				t.Errorf("%s: %v", name, c.err)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("%s: accepted", name)
		}
		_ = c.Close()
		_ = b.Close()
	}
}

// Both directions at full speed with the smallest pieces, which cause the
// most confirmations: neither side may wait for the other forever.
func TestConn_BothDirectionsTinyPieces(t *testing.T) {
	port := target(t, func(c *net.TCPConn) {
		_, _ = io.Copy(c, c)
		_ = c.CloseWrite()
	})
	server, _ := newLink(t, NewConnector())
	conn, _, err := Open(t.Context(), server, "127.0.0.1", port, hostGrant, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(conn.Abort)
	const n = 50_000
	go func() {
		for range n {
			if _, err := conn.Write([]byte{'x'}); err != nil {
				return
			}
		}
		_ = conn.CloseWrite()
	}()
	if got, err := io.Copy(io.Discard, conn); got != n || err != nil {
		t.Fatalf("%d bytes, %v", got, err)
	}
}
