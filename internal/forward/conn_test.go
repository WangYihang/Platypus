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
		"unknown kind":          head(3<<30, 1),
		"too large":             head(kindData, maxPiece+1),
		"more than the window":  full,
		"data after the end":    append(head(kindData, 0), append(head(kindData, 1), 'x')...),
		"nothing had been sent": head(kindArrived, 1),
		"taken more than fits":  head(kindTaken, streamWindow+1),
	} {
		a, b := net.Pipe()
		go func() { _, _ = io.Copy(io.Discard, b) }()
		c := newConn(a, newBudget())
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

// A connection whose reader has stopped keeps its own window, but nothing
// of the budget that it shares with the others.
func TestConn_StuckReaderDoesNotHoldTheBudget(t *testing.T) {
	stuck := make(chan struct{})
	t.Cleanup(func() { close(stuck) })
	port := target(t, func(c *net.TCPConn) {
		_ = c.SetReadBuffer(4 << 10)
		<-stuck
		_ = c.Close()
	})
	server, _ := newLink(t, NewConnector())
	agent := NewAgent(server)
	for range 5 {
		conn, _, err := agent.Open(t.Context(), "127.0.0.1", port, hostGrant, "")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(conn.Abort)
		go func() { _, _ = conn.Write(make([]byte, 64<<20)) }()
	}
	deadline := time.Now().Add(5 * time.Second)
	for calm := 0; calm < 20; {
		time.Sleep(20 * time.Millisecond)
		agent.budget.mu.Lock()
		used := agent.budget.used
		agent.budget.mu.Unlock()
		if calm++; used > 0 {
			calm = 0
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d bytes of the budget are held", used)
		}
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
	conn, _, err := NewAgent(server).Open(t.Context(), "127.0.0.1", port, hostGrant, "")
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

// A connection that ends gives back what it had under way.
func TestConn_CloseGivesBack(t *testing.T) {
	a, b := net.Pipe()
	go func() { _, _ = io.Copy(io.Discard, b) }() // confirms nothing
	defer func() { _ = b.Close() }()
	shared := newBudget()
	c := newConn(a, shared)
	if _, err := c.Write(make([]byte, 3*maxPiece)); err != nil {
		t.Fatal(err)
	}
	if shared.used != 3*(maxPiece+overhead) {
		t.Errorf("%d bytes under way", shared.used)
	}
	_ = c.Close()
	if shared.used != 0 {
		t.Errorf("%d bytes are never given back", shared.used)
	}
	if _, err := c.Write([]byte("x")); err == nil || shared.used != 0 {
		t.Errorf("a write after the end: %v, %d bytes", err, shared.used)
	}
}
