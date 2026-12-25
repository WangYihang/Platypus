package rfb

import (
	"bufio"
	"io"
	"sync"
	"sync/atomic"
	"time"
)

// helloWait is how long a desktop may take to say that it is one.
const helloWait = 10 * time.Second

// signInWait is how long a user may take to type the password. A variable for tests.
var signInWait = 3 * time.Minute

// Session is one browser at one desktop. Call Handshake, then Run.
type Session struct {
	browser *Viewer
	desktop io.ReadWriteCloser
	screen  Screen // written by the side of the desktop only

	clipboard atomic.Bool
	// extendedMouse and qemuKeys: the desktop said that it understands them.
	extendedMouse, qemuKeys atomic.Bool
	// unicode: it knows the extended form of the clipboard.
	unicode atomic.Bool
	// guestCut is what a guest pasted, until the owner announces another text.
	guestCut  atomic.Pointer[[]byte]
	providing atomic.Bool

	toDesktop sync.Mutex
	recorder  Recorder // may be nil
	watch     watch
	turns     Turns
	guest     Input // under the lock of turns

	// One for each, so that keys of a guest which are dropped do not hold up the owner.
	ownerTypes, guestTypes Typing
}

// NewSession is a session that carries the clipboard if it may.
func NewSession(browser io.ReadWriter, desktop io.ReadWriteCloser, clipboard bool) *Session {
	s := &Session{browser: NewViewer(browser), desktop: desktop, ownerTypes: NewTyping(), guestTypes: NewTyping()}
	s.clipboard.Store(clipboard)
	return s
}

// StopClipboard drops what comes for the clipboard from now on.
func (s *Session) StopClipboard() { s.clipboard.Store(false) }

// Run carries messages until one side ends, and returns why: io.EOF if a side
// went away, an *Error if it sent what it must not. Close both sides then; the
// other direction ends with them.
func (s *Session) Run() error {
	size := s.screen
	s.watch.size.Store(&size)
	done := make(chan error, 2)
	if s.recorder != nil {
		over := make(chan struct{})
		defer close(over)
		go s.keepAsking(over)
	}
	go func() { done <- s.fromBrowser(bufio.NewReader(s.browser)) }()
	go func() { done <- s.fromDesktop(s.desktop) }()
	return <-done
}

// send writes one whole message to the desktop.
func (s *Session) send(msg []byte) error {
	s.toDesktop.Lock()
	defer s.toDesktop.Unlock()
	_, err := s.desktop.Write(msg)
	return err
}
