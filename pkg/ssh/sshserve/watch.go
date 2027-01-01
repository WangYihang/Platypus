package sshserve

import (
	"errors"
	"fmt"
	"runtime/debug"
	"sync"
)

var (
	errPanic = errors.New("not allowed")
	errStays = errors.New("it could not be ended")
)

// call runs a function of the caller and says whether it came back. One that
// panics ends the connection: what it should have refused or recorded
// must not go on.
func (s *server) call(name string, f func()) (ok bool) {
	defer func() {
		if p := recover(); p != nil {
			s.mu.Lock()
			if s.fault == nil {
				s.fault = fmt.Errorf("sshserve: %s panicked: %v\n%s", name, p, debug.Stack())
			}
			s.mu.Unlock()
			_ = s.stream.Close()
		}
	}()
	f()
	return true
}

// allow asks the caller. Without an error, end of the answer has to be called.
func (s *server) allow(r Request) (*watch, error) {
	var w Watch
	err := s.ctx.Err()
	if err != nil {
		return nil, err
	}
	if !s.call("Options.Allow", func() { w, err = s.options.Allow(s.ctx, r) }) {
		return nil, errPanic
	}
	if err != nil {
		return nil, err
	}
	a := &watch{server: s, w: w}
	if err := s.ctx.Err(); err != nil { // a yes that came too late
		a.end(End{Code: -1, Err: err})
		return nil, err
	}
	return a, nil
}

// watch calls the functions of a Watch, one after the other and none after Ended.
type watch struct {
	server *server
	w      Watch

	mu    sync.Mutex
	ended bool
}

func (w *watch) tell(name string, f func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.ended {
		w.server.call("Watch."+name, f)
	}
}

func (w *watch) input(p []byte) {
	if w.w.Input != nil {
		w.tell("Input", func() { w.w.Input(p) })
	}
}

func (w *watch) output(p []byte) {
	if w.w.Output != nil {
		w.tell("Output", func() { w.w.Output(p) })
	}
}

func (w *watch) resize(cols, rows uint16) {
	if w.w.Resize != nil {
		w.tell("Resize", func() { w.w.Resize(cols, rows) })
	}
}

// end counts only the first time. It returns when Ended has.
func (w *watch) end(e End) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ended {
		return
	}
	w.ended = true
	if w.w.Ended != nil {
		w.server.call("Watch.Ended", func() { w.w.Ended(e) })
	}
}
