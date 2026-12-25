package rdp

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/WangYihang/Platypus/internal/rfb"
)

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func same(t testing.TB, want, got any, what ...any) {
	t.Helper()
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("want %v, got %v %v", want, got, what)
	}
}

// windowsScreen is the size of the desktop in testdata/windows-2022.bin: what a
// Windows Server 2022 sent on the fast path, from the sign-in to the first
// moving pictures.
var windowsScreen = rfb.Screen{Width: 1280, Height: 1024}

func windowsBytes(t testing.TB) []byte {
	p, err := os.ReadFile("testdata/windows-2022.bin")
	must(t, err)
	return p
}

// messages cuts p into messages of the fast path, without their heads.
func messages(p []byte) (out [][]byte) {
	for len(p) > 0 {
		head, n := 2, int(p[1])
		if n&0x80 != 0 {
			head, n = 3, n&0x7f<<8|int(p[2])
		}
		out, p = append(out, p[head:n]), p[n:]
	}
	return out
}

// watcher is a recorder that paints what it gets, as the player does.
type watcher struct {
	rfb.Recorder
	t       testing.TB
	pixels  []byte
	size    rfb.Screen
	full    []bool
	largest int
}

func (w *watcher) BeginUpdate([]byte)  {}
func (w *watcher) EndUpdate(full bool) { w.full = append(w.full, full) }
func (w *watcher) WantsFull() bool     { return len(w.full) == 5 }

func (w *watcher) Picture(msg []byte) {
	w.largest = max(w.largest, len(msg))
	u16 := func(at int) int { return int(binary.BigEndian.Uint16(msg[at:])) }
	n := u16(2)
	msg = msg[4:]
	for range n {
		x, y, width, height, enc := u16(0), u16(2), u16(4), u16(6), binary.BigEndian.Uint32(msg[8:])
		msg = msg[12:]
		if enc != 0 {
			w.size, w.pixels = rfb.Screen{Width: width, Height: height}, make([]byte, 4*width*height)
			continue
		}
		for row := range height {
			copy(w.pixels[4*((y+row)*w.size.Width+x):], msg[:4*width])
			msg = msg[4*width:]
		}
	}
	same(w.t, 0, len(msg))
}

// The hash is what this decoder made of the bytes when its picture at the end of
// the whole session was, pixel for pixel, that of IronRDP.
func TestPicturesOfWindows(t *testing.T) {
	w := &watcher{t: t}
	u := updates{screen: &screen{to: w}}
	must(t, u.screen.resize(windowsScreen))
	for i, msg := range messages(windowsBytes(t)) {
		must(t, u.fast(msg))
		if i%3 == 0 {
			u.screen.record()
		}
	}
	u.screen.record()

	sum := sha256.New()
	must(t, binary.Write(sum, binary.LittleEndian, u.screen.pixels))
	same(t, "46c7da612dbe2894c9abe302a3d087cf6756bd35f5a2cc9e0f016b0ec0a2fa2c", hex.EncodeToString(sum.Sum(nil)))

	same(t, windowsScreen, w.size)
	for i, c := range u.screen.pixels {
		p := w.pixels[4*i:][:4]
		if got := uint16(p[0]>>3)<<11 | uint16(p[1]>>2)<<5 | uint16(p[2]>>3); got != c || p[3] != 0 {
			t.Fatalf("pixel %d: want %04x, got %x", i, c, p)
		}
	}
	same(t, true, w.full[0], "a player can begin with the first update")
	same(t, true, w.full[5], "and with the one that the recorder asked for")
	same(t, 2, len(slices.DeleteFunc(w.full, func(full bool) bool { return !full })))
	same(t, true, w.largest < 2*256<<10)
}

func TestRuns(t *testing.T) {
	const fg = 0xffff
	for name, c := range map[string]struct {
		data []byte
		want []uint16
	}{
		"colours, two in turn, white and black": {
			[]byte{0x62, 1, 0, 0xe1, 2, 0, 3, 0, 0xfd, 0xfe, 0x82, 4, 0, 5, 0},
			[]uint16{1, 1, 2, 3, fg, 0, 4, 5},
		},
		"a second background begins with the foreground": {[]byte{0x02, 0x02}, []uint16{0, 0, fg, 0, 0, 0, 0, 0}},
		"but not at the beginning of the second row":     {[]byte{0x64, 7, 0, 0x02, 0x02}, []uint16{7, 7, 7, 7, 7, 7, 7 ^ fg, 7}},
		"nor in the row above":                           {[]byte{0x04, 0x02, 0x02}, []uint16{0, 0, 0, 0, 0, 0, fg, 0}},
		"a new foreground, over what is above":           {[]byte{0x64, 1, 0, 0xc2, 2, 0, 0x22}, []uint16{1, 1, 1, 1, 3, 3, 3, 3}},
		"a mask":                                         {[]byte{0xd1, 4, 0, 0b10100101}, []uint16{4, 0, 4, 0, 0, 4, 0, 4}},
		"long lengths":                                   {[]byte{0xf3, 8, 0, 9, 0}, []uint16{9, 9, 9, 9, 9, 9, 9, 9}},
		"what is left out is black":                      {[]byte{0xfd}, []uint16{fg, 0, 0, 0, 0, 0, 0, 0}},
	} {
		out := []uint16{99, 99, 99, 99, 99, 99, 99, 99}
		must(t, unrun(c.data, out, 4))
		same(t, c.want, out, name)
	}
	for name, data := range map[string][]byte{
		"more pixels than there are": {0x69, 1, 0}, "no colour": {0x61, 1}, "no order": {0xf5, 1, 0}, "nor this": {0xff}, "no length": {0xf0, 1},
	} {
		same(t, errRuns, unrun(data, make([]uint16, 8), 4), name)
	}
}

// What cannot be recorded ends the desktop, instead of being missing.
func TestRefusedPictures(t *testing.T) {
	// one bitmap of 1 x 1 at 0, 0 with depth bits
	bitmap := func(depth byte) []byte {
		return []byte{1, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0, 1, 0, depth, 0, 0, 0, 4, 0, 1, 2, 0, 0}
	}
	message := func(head, flags byte, data []byte) []byte {
		out := []byte{head}
		if head>>6 == 2 {
			out = append(out, flags)
		}
		return append(binary.LittleEndian.AppendUint16(out, uint16(len(data))), data...)
	}
	try := func(msgs ...[]byte) error {
		u := updates{screen: &screen{}}
		must(t, u.screen.resize(rfb.Screen{Width: 8, Height: 8}))
		for _, msg := range msgs {
			if err := u.fast(msg); err != nil {
				return err
			}
		}
		same(t, uint16(0x0201), u.screen.pixels[0])
		return nil
	}
	must(t, try(message(updateBitmap, 0, bitmap(16))))
	first, last := bitmap(16)[:9], bitmap(16)[9:]
	must(t, try(message(updateBitmap|pieceFirst<<4, 0, first), message(updateBitmap|pieceLast<<4, 0, last)))

	for name, err := range map[string]error{
		"drawing orders":       try(message(updateOrders, 0, nil)),
		"surface commands":     try(message(updateSurface, 0, nil)),
		"a large pointer":      try(message(updateLargePointer, 0, nil)),
		"32 bits":              try(message(updateBitmap, 0, bitmap(32))),
		"another packing":      try(message(updateBitmap|0x80, packPacked|3, bitmap(16))),
		"a piece without more": try(message(updateBitmap|pieceLast<<4, 0, last)),
		"pieces of two kinds":  try(message(updateBitmap|pieceFirst<<4, 0, first), message(updateSync|pieceLast<<4, 0, last)),
		"a cut message":        try(message(updateBitmap, 0, bitmap(16))[:20]),
		"a cut bitmap":         try(message(updateBitmap, 0, bitmap(16)[:20])),
	} {
		var bad *rfb.Error
		same(t, true, errors.As(err, &bad), name)
	}
}

func FuzzPictures(f *testing.F) {
	for i, msg := range messages(windowsBytes(f)) {
		if i%20 == 0 {
			f.Add(msg)
		}
	}
	f.Fuzz(func(t *testing.T, p []byte) {
		u := updates{screen: &screen{to: &watcher{t: t}}}
		must(t, u.screen.resize(rfb.Screen{Width: 100, Height: 70}))
		_ = u.fast(p)
		_ = u.fast(p)
		u.screen.record()
	})
}

func TestScreenSize(t *testing.T) {
	var s screen
	must(t, s.resize(rfb.Screen{Width: 3840, Height: 2160}))
	if s.resize(rfb.Screen{Width: 6016, Height: 3384}) == nil {
		t.Error("a screen of 6K was taken")
	}
}

// A desktop may begin again as often as it likes, but each time costs as much as
// the picture that it clears, and no new memory.
func TestBeginAgain(t *testing.T) {
	s := NewSession(nil, nil, "", nil)
	s.Record(&watcher{t: t})
	s.updates.pace = newPace(t.Context())
	s.updates.pace.limit.SetLimit(0) // so that nothing comes back with time
	f, err := readFrame(bufReader(demandMessage(3840, 2160)), desktopSide)
	must(t, err)
	must(t, s.checkDesktop(f))
	s.updates.screen.pixels[7], s.updates.screen.tiles[7] = 1, box{x1: 1}
	before := &s.updates.screen.pixels[0]
	left := s.updates.pace.limit.Tokens()
	must(t, s.checkDesktop(f))
	same(t, true, before == &s.updates.screen.pixels[0], "the same memory")
	same(t, uint16(0), s.updates.screen.pixels[7])
	same(t, box{}, s.updates.screen.tiles[7])
	same(t, true, s.updates.pace.limit.Tokens() <= left-3840*2160)
}
