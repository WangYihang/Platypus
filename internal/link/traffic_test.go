package link

import (
	"io"
	"testing"
	"time"
)

func TestSession_Traffic(t *testing.T) {
	server, agent, atAgent := budgetPair(t)
	near, far := openBoth(t, server, atAgent)
	const size = 1 << 20
	_, before := server.Traffic()
	go func() { _, _ = near.Write(make([]byte, size)) }()
	if _, err := io.CopyN(io.Discard, far, size); err != nil {
		t.Fatal(err)
	}
	// The multiplexer adds a little to each frame.
	var out int64
	for end := time.Now().Add(5 * time.Second); out-before < size && time.Now().Before(end); time.Sleep(time.Millisecond) {
		_, out = server.Traffic() // a write counts once it has returned
	}
	if sent := out - before; sent < size || sent > size*11/10 {
		t.Errorf("counted %d bytes as sent; want about %d", sent, size)
	}
	if in, _ := agent.Traffic(); in < size || in > size*11/10 {
		t.Errorf("the agent counted %d bytes as received; want about %d", in, size)
	}
	if in, out := NewRemoteSession(nil, "x").Traffic(); in != 0 || out != 0 {
		t.Errorf("a remote session counted %d and %d", in, out)
	}
}
