package plugin

import (
	"testing"
	"time"
)

// Setting, reading and clearing the active stream, without wasm. The tests of
// the dispatchers cover the host functions.

func TestActiveStream_SetAndClear(t *testing.T) {
	pctx := &pluginCtx{}
	if pctx.activeStream() != nil {
		t.Fatalf("default activeStream != nil")
	}

	s := &streamCtx{
		id:       1,
		inbound:  make(chan []byte, 1),
		outbound: make(chan []byte, 1),
	}
	pctx.setActiveStream(s)
	if got := pctx.activeStream(); got != s {
		t.Errorf("activeStream() != set value: %v vs %v", got, s)
	}

	pctx.clearActiveStream()
	if pctx.activeStream() != nil {
		t.Errorf("activeStream still set after clear")
	}
}

func TestActiveStream_Concurrent_LastWriteWins(t *testing.T) {
	// activeStream is set under loaded.mu by the dispatcher in
	// production. The atomic load/store guarantees a reader sees a
	// consistent pointer. Test that race with -race finds nothing.
	pctx := &pluginCtx{}
	done := make(chan struct{})
	a := &streamCtx{id: 1}
	b := &streamCtx{id: 2}

	go func() {
		for i := 0; i < 100; i++ {
			if i%2 == 0 {
				pctx.setActiveStream(a)
			} else {
				pctx.setActiveStream(b)
			}
		}
		close(done)
	}()
	for i := 0; i < 100; i++ {
		_ = pctx.activeStream() // value irrelevant; race detector checks
		time.Sleep(time.Microsecond)
	}
	<-done
	pctx.clearActiveStream()
}
