package rfb

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
)

// kept is a recorder that keeps all as text, and the pictures as they are.
type kept struct {
	events   []string
	pictures [][]byte
	full     []bool
	wants    bool
	fails    error
}

func (k *kept) Picture(full bool, parts ...[]byte) error {
	k.pictures, k.full = append(k.pictures, slices.Concat(parts...)), append(k.full, full)
	return k.fails
}
func (k *kept) WantsFull() bool { return k.wants }
func (k *kept) add(format string, v ...any) error {
	k.events = append(k.events, fmt.Sprintf(format, v...))
	return k.fails
}
func (k *kept) Key(down bool, keysym uint32, text string) error {
	return k.add("key %v %#x %q", down, keysym, text)
}
func (k *kept) Pointer(x, y, buttons int) error { return k.add("pointer %d %d %#b", x, y, buttons) }
func (k *kept) Paste(text []byte) error         { return k.add("paste %q", text) }

// stream packs as a desktop does: one zlib stream, flushed after each picture.
type stream struct {
	out bytes.Buffer
	z   *zlib.Writer
}

func (s *stream) pack(t *testing.T, p []byte) []byte {
	t.Helper()
	if s.z == nil {
		s.z = zlib.NewWriter(&s.out)
	}
	s.out.Reset()
	if _, err := s.z.Write(p); err != nil {
		t.Fatal(err)
	}
	if err := s.z.Flush(); err != nil {
		t.Fatal(err)
	}
	return bytes.Clone(s.out.Bytes())
}

func (s *stream) tight(t *testing.T, control byte, p []byte) []byte {
	packed := s.pack(t, p)
	return slices.Concat([]byte{control}, appendCompact(nil, len(packed)), packed)
}

func recorded(t *testing.T, k *kept, screen Screen, msgs ...[]byte) (toDesktop []byte, err error) {
	t.Helper()
	d := &desktopSide{Reader: bytes.NewReader(slices.Concat(msgs...))}
	s := NewSession(struct {
		io.Reader
		io.Writer
	}{nil, io.Discard}, d, true)
	s.screen = screen
	s.Record(k)
	err = s.fromDesktop(d)
	return d.sent.Bytes(), err
}

type desktopSide struct {
	io.Reader
	sent bytes.Buffer
}

func (d *desktopSide) Write(p []byte) (int, error) { return d.sent.Write(p) }
func (d *desktopSide) Close() error                { return nil }

// Each picture that is kept can be read without those before it.
func TestRecordedPicturesNeedNoHistory(t *testing.T) {
	const w, h = 300, 100
	screen := Screen{w, h}
	pixels := func(seed byte, n int) []byte {
		p := make([]byte, n)
		for i := range p {
			p[i] = byte(i/7) ^ seed
		}
		return p
	}
	var tight, zrle stream
	first, second, zFirst, zSecond := pixels(1, w*h*3), pixels(2, w*h*3), pixels(3, 100_000), pixels(4, 100_000)
	zBody := func(p []byte) []byte { packed := zrle.pack(t, p); return append(be32(int32(len(packed))), packed...) }
	k := &kept{}
	_, err := recorded(t, k, screen,
		updateOf(rectangle(0, 0, w, h, encTight, tight.tight(t, 0x10, first)...)), // stream 1
		[]byte{fromBell},
		slices.Concat([]byte{fromCutText, 0, 0, 0}, text("secret")),
		updateOf(rectangle(0, 0, w, h, encTight, tight.tight(t, 0x10, second)...)),
		updateOf(rectangle(0, 0, w, h, encZRLE, zBody(zFirst)...)),
		updateOf(rectangle(0, 0, w, 50, encZRLE, zBody(zSecond)...), rectangle(0, 50, w, 50, encCopyRect, 0, 0, 0, 0), rectangle(0, 0, 0, 0, encLastRect), nil),
	)
	if !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	if want := []bool{true, true, true, false}; !slices.Equal(k.full, want) {
		t.Fatalf("full pictures: %v, want %v", k.full, want)
	}
	size := sizeMessage(screen)
	unpack := func(p []byte) []byte {
		z, err := zlib.NewReader(bytes.NewReader(p))
		if err != nil {
			t.Fatal(err)
		}
		out, _ := io.ReadAll(z) // the stream has no end
		return out
	}
	for i, want := range [][]byte{first, second, zFirst, zSecond} {
		p := k.pictures[i]
		if k.full[i] {
			if !bytes.HasPrefix(p, size) {
				t.Errorf("picture %d does not begin with the size", i)
			}
			p = p[len(size):]
		}
		body := p[4+12:]
		if i < 2 {
			if body[0] != 0x12 { // starts stream 1 anew
				t.Errorf("picture %d has the control byte %#x", i, body[0])
			}
			body = body[4:]
		} else {
			n := binary.BigEndian.Uint32(body)
			body = append([]byte{0x78, 0x01}, body[4:4+n]...)
		}
		if !bytes.Equal(unpack(body), want) {
			t.Errorf("picture %d is another one", i)
		}
	}
	if n := binary.BigEndian.Uint16(k.pictures[3][2:]); n != 2 {
		t.Errorf("the last update says it has %d rectangles", n)
	}
}

func TestRecordingAsksForFullPictures(t *testing.T) {
	raw := updateOf(rectangle(0, 0, 1, 1, encRaw, 1, 2, 3, 4))
	if sent, _ := recorded(t, &kept{wants: true}, Screen{4, 2}, raw); !bytes.Equal(sent, append([]byte{msgRequest, 0}, be16(0, 0, 4, 2)...)) {
		t.Errorf("sent %v", sent)
	}
	full := errors.New("disk full")
	if _, err := recorded(t, &kept{fails: full}, Screen{4, 2}, raw, raw); !errors.Is(err, full) {
		t.Errorf("a failed recording ends with %v", err)
	}
}

// What a hostile desktop packs does not grow without a limit.
func TestRecordingRefuses(t *testing.T) {
	var bomb, endless stream
	bombed := bomb.pack(t, make([]byte, 1<<20))
	for name, c := range map[string]struct {
		body []byte
		enc  int32
	}{
		"more than the picture has": {append(be32(int32(len(bombed))), bombed...), encZRLE},
		"garbage":                   {append(be32(3), 1, 2, 3), encZRLE},
		"too little":                {endless.tight(t, 0, []byte("short")), encTight},
	} {
		_, err := recorded(t, &kept{}, Screen{64, 64}, updateOf(rectangle(0, 0, 64, 64, c.enc, c.body...)))
		if err == nil || !strings.Contains(err.Error(), "cannot be unpacked") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestRecordedInput(t *testing.T) {
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	_, _ = zw.Write(append(be32(7), "\u4f60\u597d\x00"...))
	_ = zw.Close()
	provide := append(be32(cutProvide|cutText), z.Bytes()...)
	k := &kept{}
	var sent desktopSide
	s := NewSession(nil, &sent, true)
	s.Record(k)
	s.qemuKeys.Store(true)
	s.extendedMouse.Store(true)
	msgs := slices.Concat(
		[]byte{msgKey, 1, 0, 0}, be32('A'),
		[]byte{msgKey, 0, 0, 0}, be32('A'),
		[]byte{msgQEMU, 0, 0, 1}, be32(0x01004f60), be32(0),
		[]byte{msgKey, 1, 0, 0}, be32(0xffe3), // Control
		[]byte{msgKey, 1, 0, 0}, be32(0xff0d),
		[]byte{msgPointer, 1}, be16(10, 20),
		[]byte{msgPointer, 0x80}, be16(10, 21), []byte{1},
		[]byte{msgCutText, 0, 0, 0}, be32(2), []byte{'a', 0xe9},
		[]byte{msgCutText, 0, 0, 0}, be32(-int32(len(provide))), provide,
		[]byte{msgCutText, 0, 0, 0}, be32(-4), be32(1<<27), // only says that there is a text
	)
	if err := s.fromBrowser(bufio.NewReader(bytes.NewReader(msgs))); !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	want := []string{
		`key true 0x41 "A"`, `key false 0x41 "A"`, `key true 0x1004f60 "你"`, `key true 0xffe3 ""`, `key true 0xff0d "\n"`,
		`pointer 10 20 0b1`, `pointer 10 21 0b10000000`, `paste "aé"`, `paste "你好"`,
	}
	if !slices.Equal(k.events, want) {
		t.Errorf("kept\n%s\nwant\n%s", strings.Join(k.events, "\n"), strings.Join(want, "\n"))
	}
	if !bytes.Equal(sent.sent.Bytes(), msgs) {
		t.Error("the desktop got something else")
	}
}
