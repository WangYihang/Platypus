package storage

import (
	"bytes"
	"context"
	"runtime"
	"runtime/debug"
	"sync"
)

// RefuseNestedForTest ends the program with the stack of a goroutine that holds
// a write transaction and asks for another connection of the same database. All
// writers wait for that transaction, and it for the connection, of which a busy
// server may have none left. Only tests set it; without it nothing is looked at.
var RefuseNestedForTest bool

// holding is which goroutines hold a write transaction of a database, with its
// context. Nil knows of none.
type holding struct{ by sync.Map }

// begin is called by the goroutine that begins one with ctx, end by any.
func (h *holding) begin(ctx context.Context) (end func()) {
	if !RefuseNestedForTest || h == nil {
		return func() {}
	}
	g := goroutine()
	h.by.Store(g, ctx)
	return func() { h.by.Delete(g) }
}

// another is called before a connection is taken.
func (h *holding) another() {
	if RefuseNestedForTest && h.holds() {
		stack := string(debug.Stack())
		go func() { panic("storage: a write transaction asks for another connection:\n" + stack) }() // nobody recovers from it
		select {}
	}
}

func (h *holding) holds() bool {
	if h == nil {
		return false
	}
	ctx, found := h.by.Load(goroutine())
	return found && ctx.(context.Context).Err() == nil // else it is about to end by itself
}

// goroutine is the number of this goroutine, as in its stack.
func goroutine() string {
	head := make([]byte, 64)
	return string(bytes.Fields(head[:runtime.Stack(head, false)])[1])
}
