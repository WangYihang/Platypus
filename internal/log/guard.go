package log

import (
	"fmt"
	"runtime/debug"
)

// Guard runs fn and returns its error. A panic in fn is logged with its
// stack and returned as an error. It is for background work done for one
// host: a panic there would end the server for all of them.
func Guard(what string, fn func() error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			L.Error("panic", "in", what, "panic", fmt.Sprint(p), "stack", string(debug.Stack()))
			err = fmt.Errorf("internal error in %s, see the server's log", what)
		}
	}()
	return fn()
}
