package rfb

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
)

// Messages of the desktop. Some have the number of one of the browser.
const (
	fromUpdate          = 0
	fromBell            = 2
	fromCutText         = 3
	fromEndOfContinuous = 150
	fromFence           = 248
)

// The kinds of a rectangle in Tight.
const (
	tightFill     = 8
	tightJPEG     = 9
	tightExplicit = 4 // a filter follows
	filterPalette = 1
	filterMax     = 2
	// tightWhole is the size below which nothing is packed.
	tightWhole = 12
)

// desktopReader reads the desktop's messages and passes on to the browser what it
// reads, unless hidden. Nothing waits for the end of a message.
type desktopReader struct {
	from   *bufio.Reader
	to     *bufio.Writer
	hidden bool
	tape   *tape // nil without a recorder
}

// Read passes on what it gives before it waits for more.
func (d *desktopReader) Read(p []byte) (int, error) {
	if d.from.Buffered() == 0 {
		if err := d.to.Flush(); err != nil {
			return 0, err
		}
	}
	n, err := d.from.Read(p)
	if terr := d.tape.read(p[:n]); terr != nil {
		return n, terr
	}
	if n > 0 && !d.hidden {
		if _, werr := d.to.Write(p[:n]); werr != nil {
			return n, werr
		}
	}
	return n, err
}

func (d *desktopReader) take(n int) ([]byte, error) {
	p := make([]byte, n)
	_, err := io.ReadFull(d, p)
	return p, unexpected(err)
}

func (d *desktopReader) u8() (int, error) {
	p, err := d.take(1)
	return int(p[0]), err
}

func (d *desktopReader) u32() (uint32, error) {
	p, err := d.take(4)
	return binary.BigEndian.Uint32(p), err
}

// pass carries n bytes that nobody looks at.
func (d *desktopReader) pass(n int) error {
	_, err := io.CopyN(io.Discard, d, int64(n))
	return unexpected(err)
}

// unexpected: an end in the middle of a message is none that was meant.
func unexpected(err error) error {
	if errors.Is(err, io.EOF) {
		return io.ErrUnexpectedEOF
	}
	return err
}

// fromDesktop passes the desktop's messages on until it ends.
func (s *Session) fromDesktop(from io.Reader) error {
	d := &desktopReader{from: bufio.NewReaderSize(from, 64<<10), to: bufio.NewWriterSize(s.browser, 64<<10)}
	if s.recorder != nil {
		d.tape = &tape{to: s.recorder}
	}
	for {
		if d.from.Buffered() == 0 {
			if err := d.to.Flush(); err != nil {
				return err
			}
		}
		kind, err := d.from.Peek(1)
		if err != nil {
			return err
		}
		d.hidden = kind[0] == fromCutText && !s.clipboard.Load()
		d.tape.start(kind[0])
		if _, err := d.u8(); err != nil {
			return err
		}
		if err := s.desktopMessage(d, kind[0]); err != nil {
			return errors.Join(err, d.to.Flush())
		}
	}
}

// desktopMessage passes a message on, and records it.
func (s *Session) desktopMessage(d *desktopReader, kind byte) error {
	if err := s.passMessage(d, kind); err != nil {
		return err
	}
	return s.record(d.tape)
}

func (s *Session) passMessage(d *desktopReader, kind byte) error {
	switch kind {
	case fromUpdate:
		return s.update(d)
	case fromBell, fromEndOfContinuous:
		return nil
	case fromCutText:
		head, err := d.take(7)
		if err != nil {
			return err
		}
		n := cutTextSize(head[3:])
		if n > MaxClipboard {
			return broken("the desktop sent a clipboard that is too large")
		}
		return d.pass(n)
	case fromFence:
		head, err := d.take(8)
		if err != nil {
			return err
		}
		return d.pass(int(head[7]))
	}
	return broken("the desktop sent a message of an unknown kind, %d", kind)
}

// rectHead is the length of what every rectangle begins with.
const rectHead = 12

// rect is where a rectangle is, and how it is packed.
type rect struct {
	x, y, w, h int
	enc        int32
}

func parseRect(p []byte) rect {
	n := func(at int) int { return int(binary.BigEndian.Uint16(p[at:])) }
	return rect{n(0), n(2), n(4), n(6), int32(binary.BigEndian.Uint32(p[8:]))} //nolint:gosec // G115: signed by the protocol
}

func (s *Session) update(d *desktopReader) error {
	if d.tape != nil {
		s.recorder.BeginUpdate(sizeMessage(s.screen))
	}
	head, err := d.take(3)
	if err != nil {
		return err
	}
	for range binary.BigEndian.Uint16(head[1:]) {
		head, err := d.take(rectHead)
		if err != nil {
			return err
		}
		r := parseRect(head)
		if r.enc == encLastRect {
			d.tape.last()
			return nil
		}
		if err := s.rect(d, r); err != nil {
			return err
		}
		d.tape.painted(r)
	}
	return nil
}

// rect reads what follows the head of a rectangle.
func (s *Session) rect(d *desktopReader, r rect) error {
	switch r.enc {
	case encRaw, encCopyRect, encTight, encZRLE:
		return s.picture(d, r)
	case encCursor, encVMwareCursor:
		return cursor(d, r)
	case encDesktopSize:
		return s.resize(r)
	case encExtendedDesktopSize:
		n, err := d.u8()
		if err != nil {
			return err
		}
		if r.x != 1 || r.y == 0 { // else it says no to the browser's wish
			if err := s.resize(r); err != nil {
				return err
			}
		}
		return d.pass(3 + 16*n)
	case encDesktopName:
		return name(d)
	case encQEMULed:
		return d.pass(1)
	case encQEMUKey:
		s.qemuKeys.Store(true)
		return nil
	case encExtendedMouse:
		s.extendedMouse.Store(true)
		return nil
	}
	return broken("the desktop sent a picture in a form that nobody asked for, %d", r.enc)
}

func name(d *desktopReader) error {
	n, err := d.u32()
	if err == nil && n > maxName {
		err = broken("the desktop sent a name that is too long")
	}
	if err != nil {
		return err
	}
	return d.pass(int(n))
}

func (s *Session) resize(r rect) error {
	size := Screen{r.w, r.h}
	if err := size.check(); err != nil {
		return err
	}
	s.screen = size
	s.watch.size.Store(&size)
	if s.recorder != nil && s.watch.continuous.Load() {
		return s.askChanges() // its area is still that of the old size
	}
	return nil
}

func (s *Session) picture(d *desktopReader, r rect) error {
	if r.x+r.w > s.screen.Width || r.y+r.h > s.screen.Height {
		return broken("the desktop sent a picture outside of its screen")
	}
	switch r.enc {
	case encRaw:
		return raw(d, r)
	case encCopyRect:
		return d.pass(4)
	case encZRLE:
		n, err := d.u32()
		if err == nil && int64(n) > maxPacked(r) {
			err = broken("the desktop sent a picture that is too large")
		}
		if err != nil {
			return err
		}
		if d.tape == nil {
			return d.pass(int(n))
		}
		return d.tape.zrle(d, int(n), r)
	}
	return tight(d, r)
}

// raw reads pixels that are not packed. The recording gets a large picture as
// several, of whole rows.
func raw(d *desktopReader, r rect) error {
	row := r.w * bytesPerPixel
	rows := messageSize/max(row, 1) + 1
	for r.h > rows {
		at := d.tape.mark() - rectHead
		if err := d.pass(rows * row); err != nil {
			return err
		}
		d.tape.split(at, r, rows)
		r.y, r.h = r.y+rows, r.h-rows
	}
	return d.pass(r.h * row)
}

// maxPacked is more than r ever needs: its pixels, a palette for each tile, and
// what packing adds to what cannot be packed.
func maxPacked(r rect) int64 { return int64(r.w)*int64(r.h)*5 + 64<<10 }

func cursor(d *desktopReader, r rect) error {
	if r.w > maxCursor || r.h > maxCursor {
		return broken("the desktop sent a pointer that is too large")
	}
	pixels := r.w * r.h * bytesPerPixel
	if r.enc == encCursor {
		return d.pass(pixels + (r.w+7)/8*r.h)
	}
	head, err := d.take(2)
	if err != nil {
		return err
	}
	if head[0] == 0 { // two masks instead of colors with transparency
		pixels *= 2
	}
	return d.pass(pixels)
}

// tight reads one rectangle of the encoding Tight.
func tight(d *desktopReader, r rect) error {
	from := d.tape.mark()
	control, err := d.u8()
	if err != nil {
		return err
	}
	d.tape.resetTight(control)
	kind := control >> 4
	switch {
	case kind == tightFill:
		return d.pass(3)
	case kind == tightJPEG:
		n, err := d.compact()
		if err != nil {
			return err
		}
		return d.pass(n)
	case kind > tightJPEG:
		return broken("the desktop sent a picture in an unknown form of Tight, %d", kind)
	}
	size, err := tightSize(d, r, kind)
	if err != nil {
		return err
	}
	if size < tightWhole {
		return d.pass(size)
	}
	length := d.tape.mark()
	n, err := d.compact()
	if err != nil {
		return err
	}
	if err := d.pass(n); err != nil {
		return err
	}
	return d.tape.repackTight(from, length, n, size)
}

// tightSize reads the filter and its palette, and returns how large the rest is unpacked.
func tightSize(d *desktopReader, r rect, kind int) (int, error) {
	size := r.w * r.h * 3
	if kind&tightExplicit == 0 {
		return size, nil
	}
	filter, err := d.u8()
	if err != nil {
		return 0, err
	}
	if filter > filterMax {
		return 0, broken("the desktop sent a picture with an unknown filter of Tight, %d", filter)
	}
	if filter != filterPalette {
		return size, nil
	}
	n, err := d.u8()
	if err != nil {
		return 0, err
	}
	colors := n + 1
	if colors <= 2 {
		size = (r.w + 7) / 8 * r.h
	} else {
		size = r.w * r.h
	}
	return size, d.pass(3 * colors)
}

// compact reads a length of one to three bytes, up to 4 MB.
func (d *desktopReader) compact() (int, error) {
	n := 0
	for shift := 0; ; shift += 7 {
		c, err := d.u8()
		if err != nil {
			return 0, err
		}
		if shift == 14 {
			return n | c<<14, nil
		}
		n |= c & 0x7f << shift
		if c&0x80 == 0 {
			return n, nil
		}
	}
}
