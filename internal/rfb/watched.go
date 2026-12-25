package rfb

import (
	"encoding/binary"
	"io"
	"sync/atomic"
	"time"
)

// What keeps the pictures of a recording as new as its input, also if a changed
// browser asks for none, or does not take them.

const (
	// stillFor is how long input may come without a picture.
	stillFor = 5 * time.Second
	// takesWithin is how long input then waits for a browser that takes nothing.
	// After a laptop has slept, TCP may take two minutes to send again, and on a
	// slow line a full buffer takes as long.
	takesWithin = 5 * time.Minute
)

// Viewer is a browser that may stop taking what it is sent.
type Viewer struct {
	io.ReadWriter
	writing chan struct{}
	since   atomic.Int64 // when the write began that waits
}

// NewViewer is the browser's side of a session.
func NewViewer(browser io.ReadWriter) *Viewer {
	return &Viewer{ReadWriter: browser, writing: make(chan struct{}, 1)}
}

func (v *Viewer) Write(p []byte) (int, error) {
	v.writing <- struct{}{}
	v.since.Store(time.Now().UnixNano())
	defer func() { v.since.Store(0); <-v.writing }()
	return v.ReadWriter.Write(p)
}

// Takes returns when input may pass: at once, unless the browser has taken
// nothing for a while.
func (v *Viewer) Takes() error {
	if since := v.since.Load(); since == 0 || time.Since(time.Unix(0, since)) < stillFor {
		return nil
	}
	select {
	case v.writing <- struct{}{}:
		<-v.writing
		return nil
	case <-time.After(takesWithin):
		return broken("the browser takes no pictures")
	}
}

// watch is what the browser's side asked for, and when something came last.
type watch struct {
	size        atomic.Pointer[Screen]
	continuous  atomic.Bool
	input, seen atomic.Int64
}

func isInput(kind byte) bool {
	return kind == msgKey || kind == msgPointer || kind == msgCutText || kind == msgQEMU
}

// widen makes a request for pictures one for the whole screen, as the recording
// has what the browser asks for.
func (s *Session) widen(msg []byte) {
	size := s.watch.size.Load()
	if s.recorder == nil || size == nil {
		return
	}
	copy(msg[2:], appendSize(binary.BigEndian.AppendUint32(nil, 0), *size))
	if msg[0] == msgContinuous {
		s.watch.continuous.Store(msg[1] != 0)
	}
}

// askChanges asks the desktop for what changes from now on. One that has such a
// request already does nothing more.
func (s *Session) askChanges() error {
	msg := append([]byte{msgRequest, 1}, make([]byte, 8)...)
	if s.watch.continuous.Load() {
		msg[0] = msgContinuous
	}
	s.widen(msg)
	return s.send(msg)
}

// keepAsking asks when input had no picture after it, until done.
func (s *Session) keepAsking(done <-chan struct{}) {
	tick := time.NewTicker(stillFor / 5)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return
		case now := <-tick.C:
			seen := s.watch.seen.Load()
			if s.watch.input.Load() <= seen || now.Sub(time.Unix(0, seen)) < stillFor {
				continue
			}
			if s.askChanges() != nil {
				return // and the session ends too
			}
		}
	}
}
