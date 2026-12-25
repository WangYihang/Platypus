package rfb

import (
	"encoding/binary"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
)

// The ways to sign in that are offered to the browser. Others encrypt the
// whole session, so that nothing could be checked, or send the password as it is.
const (
	signInNone  = 1
	signInVNC   = 2
	signInApple = 30
)

// The result of a sign-in.
var (
	signedIn    = []byte{0, 0, 0, 0}
	notSignedIn = []byte{0, 0, 0, 1}
)

// Screen is the size of a desktop.
type Screen struct{ Width, Height int }

func (s Screen) check() error {
	if s.Width <= 0 || s.Height <= 0 || s.Width*s.Height > maxPixels {
		return broken("the desktop has a size that is not supported: %d x %d", s.Width, s.Height)
	}
	return nil
}

// Handshake signs the browser in at the desktop. To the browser it always
// speaks version 3.8; the desktop may be older. The password is typed in the browser:
// what passes here is the answer to a challenge.
//
// An error leaves the browser's side being read, as Run does.
func (s *Session) Handshake() (Screen, error) {
	done := make(chan struct{})
	var got Screen
	var gotErr error
	go func() {
		defer close(done)
		got, gotErr = s.handshake()
	}()
	select {
	case <-done:
		return got, gotErr
	case <-time.After(signInWait):
		_ = s.desktop.Close()
		return Screen{}, broken("nobody signed in within %s", signInWait)
	}
}

func (s *Session) handshake() (Screen, error) {
	d, b := &wire{ReadWriter: s.desktop}, &wire{ReadWriter: s.browser}
	silent := time.AfterFunc(helloWait, func() { _ = s.desktop.Close() })
	version, err := desktopVersion(d)
	silent.Stop()
	if err != nil {
		return Screen{}, err
	}
	b.write([]byte("RFB 003.008\n"))
	if v := b.read(12); b.err == nil && string(v) != "RFB 003.008\n" {
		return Screen{}, broken("the browser speaks another version of VNC")
	}
	types, err := signInTypes(d, version)
	if err != nil {
		return Screen{}, refuse(b, err)
	}
	b.write(append([]byte{byte(len(types))}, types...))
	chosen := b.u8()
	if b.err != nil {
		return Screen{}, b.err
	}
	if !slices.Contains(types, chosen) {
		return Screen{}, broken("the browser chose a sign-in that was not offered")
	}
	if version > 3 {
		d.write([]byte{chosen})
	}
	carrySignIn(b, d, chosen)
	if err := carryResult(b, d, chosen, version); err != nil {
		return Screen{}, err
	}
	b.read(1)
	d.write([]byte{1}) // shared: whoever else looks at the desktop stays
	return s.carryInit(b, d)
}

// desktopVersion agrees on a version, and returns its last digit: 3, 7 or 8.
func desktopVersion(d *wire) (int, error) {
	var major, minor int
	hello := d.read(12)
	if d.err != nil {
		return 0, fmt.Errorf("the desktop said nothing: %w", d.err)
	}
	if n, err := fmt.Sscanf(string(hello), "RFB %03d.%03d\n", &major, &minor); n != 2 || err != nil || major < 3 {
		return 0, broken("this is not a VNC server")
	}
	version := 8
	if major == 3 && minor < 7 {
		version = 3
	} else if major == 3 && minor == 7 {
		version = 7
	}
	d.write(fmt.Appendf(nil, "RFB 003.%03d\n", version))
	return version, d.err
}

// signInTypes are those of the desktop that are offered here too.
func signInTypes(d *wire, version int) ([]byte, error) {
	var types []byte
	if version == 3 { // the desktop decides
		if t := d.u32(); t > 0 && t < 256 {
			types = []byte{byte(t)}
		}
	} else {
		types = d.read(int(d.u8()))
	}
	if d.err == nil && len(types) == 0 {
		return nil, broken("the desktop refused the connection: %s", d.text(maxReason))
	}
	known := []byte{}
	for _, t := range []byte{signInApple, signInVNC, signInNone} {
		if slices.Contains(types, t) {
			known = append(known, t)
		}
	}
	if d.err == nil && len(known) == 0 {
		return nil, broken("the desktop has no sign-in that is supported, only type %s", listed(types))
	}
	return known, d.err
}

// Names of ways to sign in that are not offered, for whoever sets up the desktop.
var typeNames = map[byte]string{19: " (VeNCrypt)"}

// listed names each type once.
func listed(types []byte) string {
	var out []string
	for _, t := range types {
		if name := fmt.Sprint(t) + typeNames[t]; !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return strings.Join(out, ", ")
}

// refuse tells the browser about err the way a desktop does, so that it is
// shown like a wrong password.
func refuse(b *wire, err error) error {
	reason := err.Error()
	b.write([]byte{0})
	b.write(binary.BigEndian.AppendUint32(nil, uint32(len(reason)))) //nolint:gosec // G115: a short text
	b.write([]byte(reason))
	return err
}

func carrySignIn(b, d *wire, how byte) {
	switch how {
	case signInVNC:
		b.write(d.read(16))
		d.write(b.read(16))
	case signInApple: // Diffie-Hellman: its size, then as many bytes each for prime and key
		head := d.read(4)
		if d.err != nil {
			return
		}
		size := int(binary.BigEndian.Uint16(head[2:]))
		if size == 0 || size > 1024 {
			d.err = broken("the desktop's key has a size that is not supported")
			return
		}
		b.write(append(head, d.read(2*size)...))
		d.write(b.read(128 + size)) // the encrypted name and password, and the browser's key
	}
}

// carryResult tells the browser whether the desktop let it in, and why not.
// Older versions give no reason, nor a result if there is no password.
func carryResult(b, d *wire, how byte, version int) error {
	result := uint32(0)
	if version == 8 || how != signInNone {
		result = d.u32()
	}
	if err := firstOf(d.err, b.err); err != nil {
		return err
	}
	if result == 0 {
		b.write(signedIn)
		return b.err
	}
	reason := "Authentication failure"
	if version == 8 {
		if said := d.text(maxReason); d.err == nil && said != "" {
			reason = said
		}
	}
	b.write(notSignedIn)
	b.write(binary.BigEndian.AppendUint32(nil, uint32(len(reason)))) //nolint:gosec // G115: at most maxReason
	b.write([]byte(reason))
	return fmt.Errorf("%w: %s", ErrRefused, reason)
}

// carryInit passes on the desktop's size and name. The format of its pixels is
// of no interest: the browser asks for another one.
func (s *Session) carryInit(b, d *wire) (Screen, error) {
	size := d.read(4)
	d.read(16)
	name := d.text(maxName)
	if err := firstOf(d.err, b.err); err != nil {
		return Screen{}, err
	}
	s.screen = Screen{int(binary.BigEndian.Uint16(size)), int(binary.BigEndian.Uint16(size[2:]))}
	if err := s.screen.check(); err != nil {
		return s.screen, err
	}
	out := append(size, pixelFormat[:]...)
	out = binary.BigEndian.AppendUint32(out, uint32(len(name))) //nolint:gosec // G115: at most maxName
	b.write(append(out, name...))
	return s.screen, b.err
}

// wire reads and writes until the first error, which it keeps.
type wire struct {
	io.ReadWriter
	err error
}

func (w *wire) read(n int) []byte {
	p := make([]byte, n)
	if w.err == nil {
		_, w.err = io.ReadFull(w.ReadWriter, p)
	}
	return p
}

func (w *wire) u8() byte    { return w.read(1)[0] }
func (w *wire) u32() uint32 { return binary.BigEndian.Uint32(w.read(4)) }

// text reads a length and as many bytes, at most limit.
func (w *wire) text(limit uint32) string {
	n := w.u32()
	if w.err == nil && n > limit {
		w.err = broken("the desktop sent a text that is too long")
	}
	if w.err != nil {
		return ""
	}
	return strings.ToValidUTF8(string(w.read(int(n))), "?")
}

func (w *wire) write(p []byte) {
	if w.err == nil {
		_, w.err = w.Write(p)
	}
}

func firstOf(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}
