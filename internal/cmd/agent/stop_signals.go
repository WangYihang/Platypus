package agent

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"
)

// errStopping is why an agent does not start itself again.
var errStopping = errors.New("the agent is being stopped")

// stopSignals ends the agent on SIGINT and SIGTERM, like signal.NotifyContext,
// and can say for certain that none has come yet.
type stopSignals struct {
	ctx    context.Context
	cancel context.CancelFunc
	ch     chan os.Signal
	asked  chan struct{}
}

// stopping is that of this agent, nil before it runs.
var stopping *stopSignals

func newStopSignals(parent context.Context) *stopSignals {
	ctx, cancel := context.WithCancel(parent)
	s := &stopSignals{ctx: ctx, cancel: cancel, ch: make(chan os.Signal, 1), asked: make(chan struct{})}
	s.listen()
	go s.wait()
	return s
}

func (s *stopSignals) listen() { signal.Notify(s.ch, os.Interrupt, syscall.SIGTERM) }

func (s *stopSignals) wait() {
	for {
		select {
		case <-s.ctx.Done():
			return
		case sig := <-s.ch:
			if sig != nil {
				s.cancel()
				return
			}
			select {
			case s.asked <- struct{}{}:
			case <-s.ctx.Done():
				return
			}
		}
	}
}

// release gives the signals their default effect, which is to end the process,
// or returns errStopping if one came before. A program that replaces itself
// needs that: one which it has taken but not yet obeyed would be lost with it.
func (s *stopSignals) release() error {
	if s == nil {
		return nil
	}
	// After Stop, all that came are in ch or read from it. The nil goes behind
	// them, so when wait gets to it there was none.
	signal.Stop(s.ch)
	select {
	case s.ch <- nil:
	case <-s.ctx.Done():
		return errStopping
	}
	select {
	case <-s.asked:
		return nil
	case <-s.ctx.Done():
		return errStopping
	}
}
