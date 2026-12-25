package rfb

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
)

// kept is a recorder that keeps all as text, and the pictures as they are.
type kept struct {
	events   []string
	sizes    [][]byte   // of each update
	pictures [][][]byte // of each update
	full     []bool
	wants    bool
}

func (k *kept) BeginUpdate(size []byte) {
	k.sizes, k.pictures = append(k.sizes, size), append(k.pictures, nil)
}
func (k *kept) Picture(msg []byte) {
	last := len(k.pictures) - 1
	k.pictures[last] = append(k.pictures[last], bytes.Clone(msg))
}
func (k *kept) EndUpdate(full bool) { k.full = append(k.full, full) }
func (k *kept) WantsFull() bool     { return k.wants }
func (k *kept) add(format string, v ...any) {
	k.events = append(k.events, fmt.Sprintf(format, v...))
}
func (k *kept) Key(down bool, keysym, scancode uint32, text string) {
	k.add("key %v %#x %#x %q", down, keysym, scancode, text)
}
func (k *kept) Pointer(x, y, buttons int) { k.add("pointer %d %d %#b", x, y, buttons) }
func (k *kept) Paste(text []byte)         { k.add("paste %q", text) }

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
	first, second, zFirst, zSecond := pixels(1, w*h*3), pixels(2, w*h*3), rawTiles(w, h, 3), rawTiles(w, 50, 4)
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
	unpack := func(p []byte) []byte {
		z, err := zlib.NewReader(bytes.NewReader(p))
		if err != nil {
			t.Fatal(err)
		}
		out, _ := io.ReadAll(z) // the stream has no end
		return out
	}
	for i, want := range [][]byte{first, second, zFirst, zSecond} {
		if !bytes.Equal(k.sizes[i], sizeMessage(screen)) {
			t.Errorf("update %d says that the size is %v", i, k.sizes[i])
		}
		body := k.pictures[i][0][4+rectHead:]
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
	if n := binary.BigEndian.Uint16(k.pictures[3][0][2:]); n != 2 {
		t.Errorf("the last update says it has %d rectangles", n)
	}
}

func TestRecordingAsksForFullPictures(t *testing.T) {
	raw := updateOf(rectangle(0, 0, 1, 1, encRaw, 1, 2, 3, 4))
	if sent, _ := recorded(t, &kept{wants: true}, Screen{4, 2}, raw); !bytes.Equal(sent, append([]byte{msgRequest, 0}, be16(0, 0, 4, 2)...)) {
		t.Errorf("sent %v", sent)
	}
}

// The recorder gets a large update in pieces, which together are the same.
func TestLargeUpdateIsRecordedInPieces(t *testing.T) {
	const w, h = 1000, 700
	pixels := make([]byte, w*h*bytesPerPixel)
	for i := range pixels {
		pixels[i] = byte(i / 5)
	}
	k := &kept{}
	if _, err := recorded(t, k, Screen{w, h}, updateOf(rectangle(0, 0, w, h, encRaw, pixels...))); !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	var got []byte
	y := 0
	for _, msg := range k.pictures[0] {
		r := parseRect(msg[4:])
		if len(msg) > 2*messageSize || binary.BigEndian.Uint16(msg[2:]) != 1 || r.x != 0 || r.y != y || r.w != w {
			t.Fatalf("%d bytes with %+v at row %d", len(msg), r, y)
		}
		got, y = append(got, msg[4+rectHead:]...), y+r.h
	}
	if y != h || !bytes.Equal(got, pixels) || !slices.Equal(k.full, []bool{true}) {
		t.Errorf("%d rows, full %v", y, k.full)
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
		"an unknown tile":           {packedZRLE(t, 17), encZRLE},
		"a run past the end":        {packedZRLE(t, slices.Concat([]byte{128, 1, 2, 3}, bytes.Repeat([]byte{255}, 17), []byte{0})...), encZRLE},
		"a tile without its end":    {packedZRLE(t, 0, 1, 2, 3), encZRLE},
		"too little":                {endless.tight(t, 0, []byte("short")), encTight},
	} {
		_, err := recorded(t, &kept{}, Screen{64, 64}, updateOf(rectangle(0, 0, 64, 64, c.enc, c.body...)))
		if err == nil || !strings.Contains(err.Error(), "cannot be unpacked") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func packedZRLE(t *testing.T, plain ...byte) []byte {
	packed := new(stream).pack(t, plain)
	return append(be32(int32(len(packed))), packed...)
}

func rawTiles(w, h int, seed byte) (plain []byte) {
	for y := 0; y < h; y += tileSide {
		for x := 0; x < w; x += tileSide {
			plain = append(plain, 0)
			for i := range min(tileSide, w-x) * min(tileSide, h-y) * tilePixel {
				plain = append(plain, byte(i/7)^seed)
			}
		}
	}
	return plain
}

// anyTiles has all kinds of tiles, with random colors.
func anyTiles(rnd *rand.ChaCha8, w, h int) (plain []byte) {
	random := func(n int) []byte { p := make([]byte, n); _, _ = rnd.Read(p); return p }
	kinds := []int{0, 1, 2, 3, 4, 5, 16, 128, 130, 255}
	for y := 0; y < h; y += tileSide {
		for x := 0; x < w; x += tileSide {
			tw, th := min(tileSide, w-x), min(tileSide, h-y)
			kind := kinds[0]
			kinds = append(kinds[1:], kind)
			plain = append(plain, byte(kind))
			switch {
			case kind == 0:
				plain = append(plain, random(tw*th*3)...)
			case kind == 1:
				plain = append(plain, random(3)...)
			case kind <= 16:
				bits := map[int]int{2: 1, 3: 2, 4: 2, 5: 4, 16: 4}[kind]
				plain = append(plain, random(kind*3+(tw*bits+7)/8*th)...)
			case kind == 128: // one of 1, one of the rest
				plain = append(append(plain, random(3)...), 0)
				plain = append(plain, random(3)...)
				plain = appendRun(plain, tw*th-1)
			default:
				plain = append(append(plain, random((kind-128)*3)...), 1) // one of 1
				plain = appendRun(append(plain, 0x80), tw*th-1)
			}
		}
	}
	return plain
}

func appendRun(to []byte, n int) []byte {
	for n--; n >= 255; n -= 255 {
		to = append(to, 255)
	}
	return append(to, byte(n))
}

// ZRLE is recorded in pieces of whole rows of tiles, however slowly it comes.
func TestLargeZRLEIsRecordedInPieces(t *testing.T) {
	const w, h = 1000, 1100
	rnd := rand.NewChaCha8([32]byte{})
	var z stream
	k := &kept{}
	var want [][]byte
	var updates []byte
	for range 3 {
		plain := anyTiles(rnd, w, h)
		packed := z.pack(t, plain)
		want = append(want, plain)
		updates = append(updates, updateOf(rectangle(0, 0, w, h, encZRLE, append(be32(int32(len(packed))), packed...)...))...)
	}
	browser := &bytes.Buffer{}
	d := &desktopSide{Reader: iotest.HalfReader(bytes.NewReader(updates))}
	s := NewSession(struct {
		io.Reader
		io.Writer
	}{nil, browser}, d, true)
	s.screen = Screen{w, h}
	s.Record(k)
	if err := s.fromDesktop(d); !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	if !bytes.Equal(browser.Bytes(), updates) {
		t.Error("the browser got something else")
	}
	for i, msgs := range k.pictures {
		body, y := []byte{0x78, 0x01}, 0
		for _, msg := range msgs {
			r := parseRect(msg[4:])
			if len(msg) > 2*messageSize || r.y != y || r.w != w || y%tileSide != 0 {
				t.Fatalf("%d bytes with %+v at row %d", len(msg), r, y)
			}
			body, y = append(body, msg[4+rectHead+4:]...), y+r.h
		}
		unpacked, err := zlib.NewReader(bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := io.ReadAll(unpacked); y != h || len(msgs) < 2 || !k.full[i] || !bytes.Equal(got, want[i]) {
			t.Errorf("picture %d: %d rows in %d pieces, full %v", i, y, len(msgs), k.full[i])
		}
	}
}

// The pictures are 32 kB together, the window of zlib: it has given all of the
// last one before it comes to the mark of the flush.
func TestZRLEAtTheEndOfTheWindow(t *testing.T) {
	var z stream
	var msgs [][]byte
	total := 0
	for _, c := range []struct {
		w, h  int
		plain []byte
	}{{64, 64, nil}, {64, 64, nil}, {64, 42, nil}, {40, 1, nil}, {1, 1, []byte{1, 2, 3, 4}}, {1, 1, []byte{1, 2, 3, 4}}} {
		if c.plain == nil {
			c.plain = rawTiles(c.w, c.h, 1)
		}
		if total != 32<<10 {
			total += len(c.plain)
		}
		packed := z.pack(t, c.plain)
		msgs = append(msgs, updateOf(rectangle(0, 0, c.w, c.h, encZRLE, append(be32(int32(len(packed))), packed...)...)))
	}
	k := &kept{}
	if _, err := recorded(t, k, Screen{64, 64}, msgs...); total != 32<<10 || !errors.Is(err, io.EOF) || len(k.full) != len(msgs) {
		t.Errorf("%d bytes, %d pictures, %v", total, len(k.full), err)
	}
}

// A picture in pieces counts once.
func TestPartOfTheScreenIsNotFull(t *testing.T) {
	const w, h = 1000, 1000
	k := &kept{}
	_, err := recorded(t, k, Screen{w, h}, updateOf(rectangle(0, 0, w, 600, encRaw, make([]byte, w*600*bytesPerPixel)...)))
	if !errors.Is(err, io.EOF) || !slices.Equal(k.full, []bool{false}) {
		t.Errorf("full %v, %v", k.full, err)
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
		[]byte{msgQEMU, 0, 0, 1}, be32(0x01004f60), be32(0x30),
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
		`key true 0x41 0x0 "A"`, `key false 0x41 0x0 "A"`, `key true 0x1004f60 0x30 "你"`, `key true 0xffe3 0x0 ""`, `key true 0xff0d 0x0 "\n"`,
		`pointer 10 20 0b1`, `pointer 10 21 0b10000000`, `paste "aé"`, `paste "你好"`,
	}
	if !slices.Equal(k.events, want) {
		t.Errorf("kept\n%s\nwant\n%s", strings.Join(k.events, "\n"), strings.Join(want, "\n"))
	}
	if !bytes.Equal(sent.sent.Bytes(), msgs) {
		t.Error("the desktop got something else")
	}
}

// Whatever the tiles say, the recording gets pieces of a bounded size that hold
// just what the desktop packed.
func FuzzZRLE(f *testing.F) {
	const w, h = 130, 70
	f.Add(anyTiles(rand.NewChaCha8([32]byte{}), w, h))
	f.Add(rawTiles(w, h, 1))
	f.Add([]byte{128, 1, 2, 3, 255, 255})
	f.Add([]byte{130, 1, 2, 3, 4, 5, 6, 0x81, 255})
	f.Fuzz(func(t *testing.T, plain []byte) {
		k := &kept{}
		_, err := recorded(t, k, Screen{w, h}, updateOf(rectangle(0, 0, w, h, encZRLE, packedZRLE(t, plain...)...)))
		if !errors.Is(err, io.EOF) {
			if !errors.Is(err, errPacked) && !strings.Contains(err.Error(), "too large") {
				t.Fatal(err)
			}
			return
		}
		body := k.pictures[0][0][4+rectHead+4:]
		unpacked, err := zlib.NewReader(bytes.NewReader(append([]byte{0x78, 0x01}, body...)))
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := io.ReadAll(unpacked); len(k.pictures[0]) != 1 || !bytes.Equal(got, plain) {
			t.Errorf("%d bytes became %d", len(plain), len(got))
		}
	})
}
