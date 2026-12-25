package rfb

import (
	"bufio"
	"encoding/binary"
	"io"
	"slices"

	"github.com/klauspost/compress/zlib"
)

const (
	tileSide  = 64
	tilePixel = 3 // bytes: ZRLE leaves out the unused one
)

// zrleReader unpacks the pictures of ZRLE while they come. They share a zlib
// stream, and only the tiles say where a picture ends.
type zrleReader struct {
	from   io.Reader
	left   int   // of the packed picture, not read yet
	err    error // why from ended
	packed *bufio.Reader
	plain  *bufio.Reader
}

// Read gives zlib the packed bytes of this picture only.
func (z *zrleReader) Read(p []byte) (int, error) {
	if z.left == 0 {
		return 0, io.EOF
	}
	n, err := z.from.Read(p[:min(len(p), z.left)])
	z.left -= n
	if err != nil {
		z.err = unexpected(err)
	}
	return n, err
}

// begin is told that a picture of n packed bytes follows.
func (z *zrleReader) begin(from io.Reader, n int) error {
	z.from, z.left = from, n
	if z.plain != nil || n == 0 {
		return nil
	}
	z.packed = bufio.NewReaderSize(z, 32<<10)
	unpacked, err := zlib.NewReader(z.packed)
	if err != nil {
		return z.why()
	}
	z.plain = bufio.NewReader(unpacked)
	return nil
}

// end keeps what the stream has after the last tile: the mark of a flush.
func (z *zrleReader) end() error {
	if z.plain == nil {
		return nil
	}
	rest := z.packed.Buffered() + z.left
	if z.plain.Buffered() > 0 || rest > maxLeft {
		return errPacked
	}
	if _, err := z.packed.Peek(rest); err != nil {
		return z.why()
	}
	return nil
}

func (z *zrleReader) why() error {
	if z.err != nil {
		return z.err
	}
	return errPacked
}

// take appends n unpacked bytes to out.
func (z *zrleReader) take(out []byte, n int) ([]byte, error) {
	if z.plain == nil {
		return out, errPacked
	}
	end := len(out) + n
	out = slices.Grow(out, n)[:end]
	if _, err := io.ReadFull(z.plain, out[end-n:]); err != nil {
		return out, z.why()
	}
	return out, nil
}

// tile appends a tile as it is, unpacked by zlib only.
func (z *zrleReader) tile(out []byte, w, h int) ([]byte, error) {
	out, err := z.take(out, 1)
	if err != nil {
		return out, err
	}
	kind := int(out[len(out)-1])
	switch {
	case kind == 0:
		return z.take(out, w*h*tilePixel)
	case kind == 1:
		return z.take(out, tilePixel)
	case kind <= 16:
		bits := 4
		if kind == 2 {
			bits = 1
		} else if kind <= 4 {
			bits = 2
		}
		return z.take(out, kind*tilePixel+(w*bits+7)/8*h)
	case kind == 128:
		return z.runs(out, w*h, tilePixel)
	case kind >= 130:
		if out, err = z.take(out, (kind-128)*tilePixel); err != nil {
			return out, err
		}
		return z.runs(out, w*h, 1)
	}
	return out, errPacked
}

// runs appends runs of equal pixels: a color, or its number in the palette, whose
// highest bit says that a length follows.
func (z *zrleReader) runs(out []byte, pixels, color int) (_ []byte, err error) {
	for pixels > 0 {
		if out, err = z.take(out, color); err != nil {
			return out, err
		}
		pixels--
		more := color > 1 || out[len(out)-1]&0x80 != 0
		for more {
			if out, err = z.take(out, 1); err != nil {
				return out, err
			}
			n := int(out[len(out)-1])
			pixels -= n
			more = n == 255 && pixels >= 0
		}
	}
	if pixels < 0 {
		return out, errPacked
	}
	return out, nil
}

// zrle reads the n packed bytes of r. The recording gets a large picture as
// several, of whole rows of tiles, so that it is never held.
func (t *tape) zrle(d *desktopReader, n int, r rect) error {
	t.msg = t.msg[:len(t.msg)-4] // the length
	t.aside = true
	defer func() { t.aside = false }()
	if err := t.tiles.begin(d, n); err != nil {
		return err
	}
	at, rows := t.mark()-rectHead, 0
	var plain []byte
	for r.w > 0 && rows < r.h {
		if len(plain) >= messageSize {
			t.stored(plain)
			t.split(at, r, rows)
			at, plain = t.mark()-rectHead, plain[:0]
			r.y, r.h, rows = r.y+rows, r.h-rows, 0
		}
		h := min(tileSide, r.h-rows)
		for x := 0; x < r.w; x += tileSide {
			var err error
			if plain, err = t.tiles.tile(plain, min(tileSide, r.w-x), h); err != nil {
				return err
			}
		}
		rows += h
	}
	t.stored(plain)
	return t.tiles.end()
}

// stored ends the picture with its data.
func (t *tape) stored(plain []byte) {
	t.msg = binary.BigEndian.AppendUint32(t.msg, uint32(storedSize(len(plain)))) //nolint:gosec // G115: a few rows of tiles
	t.msg = appendStored(t.msg, plain)
}
