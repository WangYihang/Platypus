package rdp

import (
	"bufio"
	"context"
	"crypto/x509"
	"io"
	"net"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/rfb"
)

// handshakeWait bounds the sign-in. The user has typed the password before it. A
// variable for tests.
var handshakeWait = time.Minute

// recordEvery is how often the recording gets what changed on the screen.
const recordEvery = 200 * time.Millisecond

// Session is one browser at one desktop. Call Handshake, then Run.
type Session struct {
	browser   *rfb.Viewer
	fromB     *bufio.Reader
	desktop   io.ReadWriteCloser
	inside    net.Conn // what is inside TLS with the desktop, which ends here
	fromD     *bufio.Reader
	checkCert func(context.Context, *x509.Certificate) error
	client    string // the name that the desktop gets for the computer of the browser

	connect  []byte // the first message after the sign-in, for the desktop
	size     rfb.Screen
	recorder rfb.Recorder // may be nil
	updates  updates

	sending      sync.Mutex // of a message to the desktop
	turns        rfb.Turns
	owner, guest hands // under the lock of turns

	// One for each, so that keys of a guest which are dropped do not hold up the owner.
	ownerTypes, guestTypes rfb.Typing
}

// NewSession is a session with a desktop whose certificate check accepts. Its
// error ends the session as it is. The desktop gets client as the name of the
// computer that is connected.
func NewSession(browser io.ReadWriter, desktop io.ReadWriteCloser, client string, check func(context.Context, *x509.Certificate) error) *Session {
	return &Session{
		browser: rfb.NewViewer(browser), fromB: bufio.NewReader(browser), desktop: desktop, checkCert: check, client: client,
		owner: hands{keys: keyboard{numLock: true}}, ownerTypes: rfb.NewTyping(), guestTypes: rfb.NewTyping(),
	}
}

// streamConn is a stream for package tls, which asks for no more than this if it
// is given no deadline.
type streamConn struct{ io.ReadWriteCloser }

func (streamConn) LocalAddr() net.Addr              { return nil }
func (streamConn) RemoteAddr() net.Addr             { return nil }
func (streamConn) SetDeadline(time.Time) error      { return nil }
func (streamConn) SetReadDeadline(time.Time) error  { return nil }
func (streamConn) SetWriteDeadline(time.Time) error { return nil }

// StopClipboard does nothing: this desktop has no clipboard.
func (s *Session) StopClipboard() {}

// Unicode is false, as there is no clipboard.
func (s *Session) Unicode() bool { return false }

// Record keeps the session with r. Call it before Run.
func (s *Session) Record(r rfb.Recorder) {
	s.recorder, s.owner.r = r, r
	s.updates.screen = &screen{to: r}
}

// Handshake signs the browser in at the desktop, and returns the size that the
// browser asks for. An error leaves the browser's side being read, as Run does.
func (s *Session) Handshake() (rfb.Screen, error) {
	ctx, cancel := context.WithTimeout(context.Background(), handshakeWait)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.handshake(ctx) }()
	select {
	case err := <-done:
		return s.size, err
	case <-ctx.Done():
		_ = s.desktop.Close()
		return rfb.Screen{}, broken("the sign-in took longer than %s", handshakeWait)
	}
}

// Run carries messages until one side ends, and returns why: io.EOF if a side
// went away, an *rfb.Error if it sent what it must not. Close both sides then;
// the other direction ends with them.
func (s *Session) Run() error {
	if _, err := s.inside.Write(s.connect); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.updates.pace = newPace(ctx)
	done := make(chan error, 2)
	go func() { done <- s.fromBrowser() }()
	go func() { done <- s.fromDesktop() }()
	if s.recorder == nil {
		return <-done
	}
	tick := time.NewTicker(recordEvery)
	defer tick.Stop()
	for {
		select {
		case err := <-done:
			s.updates.screen.record()
			return err
		case <-tick.C:
			s.updates.screen.record()
		}
	}
}
