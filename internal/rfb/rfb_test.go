package rfb

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"slices"
	"strings"
	"testing"
	"time"
)

func be16(n ...int) (out []byte) {
	for _, v := range n {
		out = binary.BigEndian.AppendUint16(out, uint16(v))
	}
	return out
}

func be32(n int32) []byte { return binary.BigEndian.AppendUint32(nil, uint32(n)) }

func text(s string) []byte { return append(be32(int32(len(s))), s...) }

func rectangle(x, y, w, h int, enc int32, body ...byte) []byte {
	return slices.Concat(be16(x, y, w, h), be32(enc), body)
}

func updateOf(rects ...[]byte) []byte {
	return slices.Concat([]byte{fromUpdate, 0}, be16(len(rects)), slices.Concat(rects...))
}

// step is what one side sends, or what it must get.
type step struct {
	send, want []byte
}

// play runs one side of a conversation.
func play(t *testing.T, side string, c net.Conn, steps []step) {
	t.Helper()
	defer func() { _ = c.Close() }()
	for i, st := range steps {
		if st.send != nil {
			if _, err := c.Write(st.send); err != nil {
				t.Errorf("%s, step %d: %v", side, i, err)
				return
			}
		}
		got := make([]byte, len(st.want))
		if _, err := io.ReadFull(c, got); err != nil || !bytes.Equal(got, st.want) {
			t.Errorf("%s, step %d: got %q (%v), want %q", side, i, got, err, st.want)
			return
		}
	}
}

// shakeHands plays both sides, and returns what the session makes of it.
func shakeHands(t *testing.T, desktop, browser []step) (Screen, error) {
	t.Helper()
	d, dHere := net.Pipe()
	b, bHere := net.Pipe()
	done := make(chan struct{}, 2)
	go func() { play(t, "desktop", d, desktop); done <- struct{}{} }()
	go func() { play(t, "browser", b, browser); done <- struct{}{} }()
	screen, err := NewSession(bHere, dHere, false).Handshake()
	_, _ = dHere.Close(), bHere.Close()
	<-done
	<-done
	return screen, err
}

func TestHandshake(t *testing.T) {
	v38, v33 := []byte("RFB 003.008\n"), []byte("RFB 003.003\n")
	challenge, answer := bytes.Repeat([]byte{1}, 16), bytes.Repeat([]byte{2}, 16)
	otherFormat := make([]byte, 16)
	sizeAndName := slices.Concat(be16(800, 600), otherFormat, text("desk"))
	told := slices.Concat(be16(800, 600), pixelFormat[:], text("desk"))
	hello := []step{{want: v38}, {send: v38}}
	refusal := func(s string) []step { return append(slices.Clone(hello), step{want: append([]byte{0}, text(s)...)}) }

	for name, c := range map[string]struct {
		desktop, browser []step
		fails            string
	}{
		"password": {
			desktop: []step{
				{send: v38, want: v38},
				{send: []byte{3, 19, 2, 5}, want: []byte{2}}, // types that encrypt are left out
				{send: challenge, want: answer},
				{send: signedIn, want: []byte{1}}, // shared, whatever the browser says
				{send: sizeAndName},
			},
			browser: append(slices.Clone(hello), step{want: []byte{1, 2}}, step{send: []byte{2}, want: challenge},
				step{send: answer, want: signedIn}, step{send: []byte{0}, want: told}),
		},
		"old desktop without a password": {
			desktop: []step{{send: v33, want: v33}, {send: be32(1), want: []byte{1}}, {send: sizeAndName}},
			browser: append(slices.Clone(hello), step{want: []byte{1, 1}}, step{send: []byte{1}, want: signedIn}, step{send: []byte{1}, want: told}),
		},
		"wrong password": {
			desktop: []step{
				{send: v38, want: v38}, {send: []byte{1, 2}, want: []byte{2}}, {send: challenge, want: answer},
				{send: append(slices.Clone(notSignedIn), text("no such password")...)},
			},
			browser: append(slices.Clone(hello), step{want: []byte{1, 2}}, step{send: []byte{2}, want: challenge},
				step{send: answer, want: append(slices.Clone(notSignedIn), text("no such password")...)}),
			fails: "refused the sign-in: no such password",
		},
		"only encrypted sign-ins": {
			desktop: []step{{send: v38, want: v38}, {send: []byte{3, 19, 19, 5}}},
			browser: refusal("the desktop has no sign-in that is supported, only type 19 (VeNCrypt), 5"),
			fails:   "only type 19 (VeNCrypt), 5",
		},
		"turned away": {
			desktop: []step{{send: v38, want: v38}, {send: append([]byte{0}, text("too many")...)}},
			browser: refusal("the desktop refused the connection: too many"),
			fails:   "too many",
		},
		"not VNC": {desktop: []step{{send: []byte("SSH-2.0-OpenSSH\r\n")[:12]}}, fails: "not a VNC server"},
		"a sign-in not offered": {
			desktop: []step{{send: v38, want: v38}, {send: []byte{2, 2, 5}}},
			browser: append(slices.Clone(hello), step{want: []byte{1, 2}}, step{send: []byte{5}}),
			fails:   "not offered",
		},
		"a screen too large": {
			desktop: []step{{send: v38, want: v38}, {send: []byte{1, 1}, want: []byte{1}}, {send: signedIn, want: []byte{1}},
				{send: slices.Concat(be16(65535, 65535), otherFormat, text(""))}},
			browser: append(slices.Clone(hello), step{want: []byte{1, 1}}, step{send: []byte{1}, want: signedIn}, step{send: []byte{1}}),
			fails:   "size that is not supported",
		},
	} {
		t.Run(name, func(t *testing.T) {
			screen, err := shakeHands(t, c.desktop, c.browser)
			if c.fails != "" {
				if err == nil || !strings.Contains(err.Error(), c.fails) {
					t.Fatalf("got %v, want %q", err, c.fails)
				}
				return
			}
			if err != nil || screen != (Screen{800, 600}) {
				t.Fatalf("got %v, %v", screen, err)
			}
		})
	}
}

// Nobody types the password: that ends too, also once the desktop has hung up.
func TestHandshakeEndsWithoutAnswer(t *testing.T) {
	wait := signInWait
	signInWait = 50 * time.Millisecond
	t.Cleanup(func() { signInWait = wait })
	v38 := []byte("RFB 003.008\n")
	d, dHere := net.Pipe()
	b, bHere := net.Pipe()
	t.Cleanup(func() { _, _, _, _ = d.Close(), dHere.Close(), b.Close(), bHere.Close() })
	go play(t, "desktop", d, []step{{send: v38, want: v38}, {send: []byte{1, 2}, want: []byte{2}}, {send: make([]byte, 16)}})
	go func() {
		_, _ = b.Write(append(slices.Clone(v38), 2))
	}()
	go func() { _, _ = io.Copy(io.Discard, b) }()
	done := make(chan error, 1)
	go func() {
		_, err := NewSession(bHere, dHere, false).Handshake()
		done <- err
	}()
	select {
	case err := <-done:
		var bad *Error
		if !errors.As(err, &bad) || !strings.Contains(err.Error(), "nobody signed in") {
			t.Error(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("it waits for the browser")
	}
}

// buffers is a side that sends in and keeps what it gets.
type buffers struct {
	in  io.Reader
	out bytes.Buffer
}

func (b *buffers) Read(p []byte) (int, error)  { return b.in.Read(p) }
func (b *buffers) Write(p []byte) (int, error) { return b.out.Write(p) }
func (b *buffers) Close() error                { return nil }

// toBrowser is what of the desktop's bytes the browser gets.
func toBrowser(clipboard bool, in []byte) ([]byte, error) {
	b := &buffers{}
	s := NewSession(b, nil, clipboard)
	s.screen = Screen{64, 64}
	err := s.fromDesktop(bytes.NewReader(in))
	return b.out.Bytes(), err
}

// toDesktop is what of the browser's bytes the desktop gets.
func toDesktop(clipboard bool, in []byte) ([]byte, error) {
	d := &buffers{}
	err := NewSession(nil, d, clipboard).fromBrowser(bufio.NewReader(bytes.NewReader(in)))
	return d.out.Bytes(), err
}

// pictures has a rectangle of every kind that is known.
var pictures = updateOf(
	rectangle(0, 0, 2, 1, encRaw, make([]byte, 8)...),
	rectangle(0, 0, 9, 9, encCopyRect, 0, 1, 0, 1),
	rectangle(0, 0, 8, 8, encTight, 0x80, 1, 2, 3),
	rectangle(0, 0, 8, 8, encTight, 0x90, 2, 9, 9),
	rectangle(0, 0, 8, 8, encTight, append([]byte{0x00, 0x82, 0x01}, make([]byte, 130)...)...),
	rectangle(0, 0, 8, 8, encTight, 0x40, 1, 1, 1, 2, 3, 4, 5, 6, 1, 2, 3, 4, 5, 6, 7, 8),
	rectangle(0, 0, 8, 8, encTight, 0x40, 1, 2, 1, 2, 3, 4, 5, 6, 7, 8, 9, 1, 7),
	rectangle(0, 0, 8, 8, encZRLE, 0, 0, 0, 2, 5, 5),
	rectangle(1, 1, 9, 1, encCursor, make([]byte, 38)...),
	rectangle(0, 0, 1, 1, encVMwareCursor, make([]byte, 10)...),
	rectangle(0, 0, 0, 0, encDesktopName, text("a")...),
	rectangle(0, 0, 0, 0, encQEMULed, 1),
	rectangle(0, 0, 0, 0, encQEMUKey),
	rectangle(0, 0, 0, 0, encExtendedMouse),
	rectangle(0, 0, 128, 128, encExtendedDesktopSize, append([]byte{1, 0, 0, 0}, make([]byte, 16)...)...),
	rectangle(100, 100, 1, 1, encRaw, 1, 2, 3, 4),
	rectangle(0, 0, 0, 0, encLastRect),
)

func TestDesktopMessagesPass(t *testing.T) {
	cut := append([]byte{fromCutText, 0, 0, 0}, text("secret")...)
	extended := append([]byte{fromCutText, 0, 0, 0}, append(be32(-4), 1, 2, 3, 4)...)
	fence := append([]byte{fromFence, 0, 0, 0, 0, 0, 0, 0}, 2, 8, 8)
	shown := slices.Concat(pictures, fence, []byte{fromBell, fromEndOfContinuous})
	all := slices.Concat(cut, extended, shown)
	for clipboard, want := range map[bool][]byte{false: shown, true: all} {
		got, err := toBrowser(clipboard, all)
		if !errors.Is(err, io.EOF) || !bytes.Equal(got, want) {
			t.Errorf("clipboard %v: %d bytes of %d, %v", clipboard, len(got), len(want), err)
		}
	}
}

func TestDesktopMessagesRefused(t *testing.T) {
	for name, in := range map[string][]byte{
		"unknown message":  {99},
		"unknown encoding": updateOf(rectangle(0, 0, 1, 1, 5)),
		"outside":          updateOf(rectangle(60, 0, 5, 1, encRaw)),
		"huge ZRLE":        updateOf(rectangle(0, 0, 1, 1, encZRLE, 0x7f, 0xff, 0xff, 0xff)),
		"huge pointer":     updateOf(rectangle(0, 0, 2000, 1, encCursor)),
		"huge screen":      updateOf(rectangle(0, 0, 65535, 65535, encDesktopSize)),
		"huge name":        updateOf(rectangle(0, 0, 0, 0, encDesktopName, 0xff, 0xff, 0xff, 0xff)),
		"huge clipboard":   append([]byte{fromCutText, 0, 0, 0}, be32(MaxClipboard+1)...),
		"huge packed text": append([]byte{fromCutText, 0, 0, 0}, 0x80, 0, 0, 0),
		"unknown Tight":    updateOf(rectangle(0, 0, 8, 8, encTight, 0xa0)),
		"unknown filter":   updateOf(rectangle(0, 0, 8, 8, encTight, 0x40, 3)),
	} {
		var bad *Error
		if _, err := toBrowser(true, in); !errors.As(err, &bad) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := toBrowser(true, pictures[:40]); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("cut off: %v", err)
	}
}

func encodings(enc ...int32) []byte {
	out := append([]byte{msgEncodings, 0}, be16(len(enc))...)
	for _, e := range enc {
		out = append(out, be32(e)...)
	}
	return out
}

func TestBrowserMessages(t *testing.T) {
	format := append([]byte{msgPixelFormat, 0, 0, 0}, pixelFormat[:]...)
	key := []byte{msgKey, 1, 0, 0, 0, 0, 0, 'a'}
	pointer := []byte{msgPointer, 1, 0, 5, 0, 6}
	request := append([]byte{msgRequest, 1}, be16(0, 0, 64, 64)...)
	size := slices.Concat([]byte{msgSetSize, 0}, be16(64, 64), []byte{1, 0}, make([]byte, 16))
	cut := append([]byte{msgCutText, 0, 0, 0}, text("secret")...)
	same := slices.Concat(format, key, pointer, request, size)

	in := slices.Concat(same, cut, encodings(encTight, 21, 50, encExtendedClipboard, encQuality0))
	got, err := toDesktop(false, in)
	if want := slices.Concat(same, encodings(encTight, encQuality0)); !errors.Is(err, io.EOF) || !bytes.Equal(got, want) {
		t.Errorf("without a clipboard: %q, %v", got, err)
	}
	got, err = toDesktop(true, in)
	if want := slices.Concat(same, cut, encodings(encTight, encExtendedClipboard, encQuality0)); !errors.Is(err, io.EOF) || !bytes.Equal(got, want) {
		t.Errorf("with the clipboard: %q, %v", got, err)
	}

	otherFormat := slices.Clone(format)
	otherFormat[4] = 16
	for name, in := range map[string][]byte{
		"unknown message":   {252},
		"other pixels":      otherFormat,
		"huge clipboard":    append([]byte{msgCutText, 0, 0, 0}, be32(MaxClipboard+1)...),
		"HTML to paste":     slices.Concat([]byte{msgCutText, 0, 0, 0}, be32(-4), be32(cutProvide|cutText|4)),
		"many encodings":    {msgEncodings, 0, 0xff, 0xff},
		"QEMU not offered":  append([]byte{msgQEMU, 0}, make([]byte, 10)...),
		"mouse not offered": {msgPointer, 0x81, 0, 0, 0, 0, 0},
	} {
		var bad *Error
		if got, err := toDesktop(true, in); !errors.As(err, &bad) || len(got) > 0 {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

// TestRunEnds: either side that goes away ends the session.
func TestRunEnds(t *testing.T) {
	for _, side := range []string{"browser", "desktop"} {
		d, dHere := net.Pipe()
		b, bHere := net.Pipe()
		map[string]net.Conn{"browser": b, "desktop": d}[side].Close()
		if err := NewSession(bHere, dHere, false).Run(); !errors.Is(err, io.EOF) {
			t.Errorf("%s: %v", side, err)
		}
		_, _, _, _ = d.Close(), dHere.Close(), b.Close(), bHere.Close()
	}
}

// FuzzFromDesktop: whatever a host sends, the browser gets it unchanged up to
// where it ends.
func FuzzFromDesktop(f *testing.F) {
	f.Add(pictures)
	f.Add(append([]byte{fromCutText, 0, 0, 0}, text("secret")...))
	f.Fuzz(func(t *testing.T, in []byte) {
		got, err := toBrowser(true, in)
		if err == nil || !bytes.HasPrefix(in, got) {
			t.Fatalf("%v, %d bytes of %d", err, len(got), len(in))
		}
		if _, err := recorded(t, &kept{}, Screen{64, 64}, in); err == nil {
			t.Fatal("it has no end")
		}
	})
}

func FuzzFromBrowser(f *testing.F) {
	f.Add(encodings(encTight, 5))
	f.Add([]byte{msgKey, 1, 0, 0, 0, 0, 0, 'a'})
	f.Fuzz(func(t *testing.T, in []byte) {
		got, err := toDesktop(false, in)
		if err == nil || len(got) > len(in) {
			t.Fatalf("%v, %d bytes of %d", err, len(got), len(in))
		}
	})
}
