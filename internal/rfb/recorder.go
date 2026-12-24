package rfb

import (
	"bytes"
	"encoding/binary"
	"io"
	"slices"

	"github.com/klauspost/compress/zlib"
)

// Recorder keeps what a session shows and what is typed. An error ends the
// session: there is no desktop without its recording.
type Recorder interface {
	// Picture is messages of the desktop, one after the other, which need no
	// zlib stream of earlier ones. full: they paint the whole screen. The
	// parts are valid during the call only.
	Picture(full bool, parts ...[]byte) error
	// WantsFull says whether to ask the desktop for a full picture now.
	WantsFull() bool
	Key(down bool, keysym uint32, text string) error
	Pointer(x, y, buttons int) error
	Paste(text []byte) error
}

// Record keeps the session with r. Call it before Run.
func (s *Session) Record(r Recorder) { s.recorder = r }

// maxUpdate bounds one update unpacked, which is held as a whole.
const maxUpdate = 64 << 20

// tape makes messages of the desktop free of what came before: Tight and ZRLE
// share zlib streams from the first picture to the last, so what they packed is
// written as stored deflate. Its methods do nothing on nil, without a recorder.
type tape struct {
	msg   []byte // the update that is being read
	on    bool
	rects int
	area  int // painted without the old picture
	tight [4]inflater
	zrle  inflater
}

func (t *tape) start(kind byte) {
	if t == nil {
		return
	}
	if cap(t.msg) > maxUpdate/8 {
		t.msg = nil
	}
	t.msg, t.on, t.rects, t.area = t.msg[:0], kind == fromUpdate, 0, 0
}

func (t *tape) read(p []byte) error {
	if t == nil || !t.on {
		return nil
	}
	t.msg = append(t.msg, p...)
	return t.checkSize()
}

func (t *tape) checkSize() error {
	if len(t.msg) > maxUpdate {
		return broken("the desktop sent a picture that is too large to be recorded")
	}
	return nil
}

// mark is the place that has been reached.
func (t *tape) mark() int {
	if t == nil {
		return 0
	}
	return len(t.msg)
}

// painted counts r, which has been read.
func (t *tape) painted(r rect) {
	if t == nil {
		return
	}
	t.rects++
	if r.enc >= 0 && r.enc != encCopyRect && r.enc != encVMwareCursor {
		t.area += r.w * r.h
	}
}

// last takes the mark for the end of an update out again.
func (t *tape) last() {
	if t != nil {
		t.msg = t.msg[:len(t.msg)-12]
	}
}

// repackZRLE unpacks the data whose length is at from.
func (t *tape) repackZRLE(from int, r rect) error {
	if t == nil {
		return nil
	}
	plain, err := t.zrle.all(t.msg[from+4:], int(min(maxPacked(r), maxUpdate)))
	if err != nil {
		return err
	}
	t.msg = binary.BigEndian.AppendUint32(t.msg[:from], uint32(storedSize(len(plain)))) //nolint:gosec // G115: at most maxPacked
	t.msg = appendStored(t.msg, plain)
	return t.checkSize()
}

// resetTight starts the streams anew that the control byte names.
func (t *tape) resetTight(control int) {
	if t == nil {
		return
	}
	for i := range t.tight {
		if control>>i&1 == 1 {
			t.tight[i] = inflater{}
		}
	}
}

// repackTight unpacks the last n bytes to size. Their length is at length,
// and the control byte of the rectangle at control.
func (t *tape) repackTight(control, length, n, size int) error {
	if t == nil {
		return nil
	}
	packed := 2 + storedSize(size)
	if packed >= 1<<22 { // more than a length of Tight can say
		return broken("the desktop sent a picture that is too large to be recorded")
	}
	kind := t.msg[control] >> 4
	stream := kind & 3
	plain, err := t.tight[stream].exactly(t.msg[len(t.msg)-n:], size)
	if err != nil {
		return err
	}
	t.msg[control] = kind<<4 | 1<<stream // a player starts this stream anew
	t.msg = appendCompact(t.msg[:length], packed)
	t.msg = append(t.msg, 0x78, 0x01) // the head of a zlib stream
	t.msg = appendStored(t.msg, plain)
	return t.checkSize()
}

// inflater is one zlib stream over many rectangles.
type inflater struct {
	in bytes.Buffer
	z  io.ReadCloser
}

func (f *inflater) feed(p []byte) (err error) {
	f.in.Write(p)
	if f.z == nil {
		f.z, err = zlib.NewReader(&f.in)
	}
	return err
}

var errPacked = broken("the desktop sent a picture that cannot be unpacked")

// maxLeft is more than a stream needs after a rectangle: the mark of a flush.
const maxLeft = 64

// exactly unpacks p, which is size bytes.
func (f *inflater) exactly(p []byte, size int) ([]byte, error) {
	if err := f.feed(p); err != nil {
		return nil, errPacked
	}
	out := make([]byte, size)
	if _, err := io.ReadFull(f.z, out); err != nil || f.in.Len() > maxLeft {
		return nil, errPacked
	}
	return out, nil
}

// all unpacks p up to limit. Nobody says how long it is, but the sender flushes
// after each rectangle: when the input is used up, all of it has been read.
func (f *inflater) all(p []byte, limit int) ([]byte, error) {
	if err := f.feed(p); err != nil {
		return nil, errPacked
	}
	var out []byte
	for f.in.Len() > 0 {
		// At least a window of deflate, so that no output stays inside.
		out = slices.Grow(out, 64<<10)
		n, err := f.z.Read(out[len(out):cap(out)])
		out = out[:len(out)+n]
		if err != nil || len(out) > limit {
			return nil, errPacked
		}
	}
	return out, nil
}

// storedMax is the longest block of deflate that is not packed.
const storedMax = 65535

func storedSize(n int) int { return n + (n+storedMax-1)/storedMax*5 }

func appendStored(to, p []byte) []byte {
	to = slices.Grow(to, storedSize(len(p)))
	for part := range slices.Chunk(p, storedMax) {
		n := uint16(len(part)) //nolint:gosec // G115: at most storedMax
		to = append(to, 0)
		to = binary.LittleEndian.AppendUint16(to, n)
		to = binary.LittleEndian.AppendUint16(to, ^n)
		to = append(to, part...)
	}
	return to
}

// appendCompact writes a length as compact reads it.
func appendCompact(to []byte, n int) []byte {
	switch {
	case n < 1<<7:
		return append(to, byte(n))
	case n < 1<<14:
		return append(to, byte(n)|0x80, byte(n>>7))
	}
	return append(to, byte(n)|0x80, byte(n>>7)|0x80, byte(n>>14))
}

// record gives the recorder the update that has been read, and asks the desktop
// for a full picture when it wants one.
func (s *Session) record(t *tape) error {
	if t == nil || !t.on || t.rects == 0 {
		return nil
	}
	binary.BigEndian.PutUint16(t.msg[2:], uint16(t.rects)) //nolint:gosec // G115: counted by the same type
	parts := [][]byte{t.msg}
	full := t.area >= s.screen.Width*s.screen.Height
	if full {
		parts = [][]byte{sizeMessage(s.screen), t.msg}
	}
	if err := s.recorder.Picture(full, parts...); err != nil {
		return err
	}
	if !s.recorder.WantsFull() {
		return nil
	}
	return s.send(s.fullRequest())
}

// sizeMessage tells a player the size of the screen, wherever it starts.
func sizeMessage(s Screen) []byte {
	msg := []byte{fromUpdate, 0, 0, 1, 0, 0, 0, 0}
	msg = appendSize(msg, s)
	size := int32(encDesktopSize)
	return binary.BigEndian.AppendUint32(msg, uint32(size)) //nolint:gosec // G115: signed by the protocol
}

func (s *Session) fullRequest() []byte {
	return appendSize([]byte{msgRequest, 0, 0, 0, 0, 0}, s.screen)
}

func appendSize(to []byte, s Screen) []byte {
	to = binary.BigEndian.AppendUint16(to, uint16(s.Width))    //nolint:gosec // G115: from 16 bits
	return binary.BigEndian.AppendUint16(to, uint16(s.Height)) //nolint:gosec // G115: from 16 bits
}
