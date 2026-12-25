package rdp

// The kinds of an update: those of the fast path ([MS-RDPBCGR] 2.2.9.1.2.1), and
// of the slow one, which has the first four.
const (
	updateOrders  = 0
	updateBitmap  = 1
	updatePalette = 2
	updateSync    = 3
	updateSurface = 4
	// from here to updateNewPointer: the pointer, which the player draws itself.
	updateNoPointer    = 5
	updateNewPointer   = 11
	updateLargePointer = 12
)

// How an update is cut into several.
const (
	pieceOnly  = 0
	pieceLast  = 1
	pieceFirst = 2
	pieceNext  = 3
)

// Flags of a bitmap.
const (
	bitmapRuns   = 0x0001
	bitmapNoHead = 0x0400
)

const (
	// maxPieces is what the browser says that it takes in pieces.
	maxPieces = 8 << 20
	// maxBitmap bounds the pixels of one bitmap, which a few bytes can fill. Windows
	// sends 64 x 64.
	maxBitmap = 64 << 10
)

// updates reads the pictures out of what the desktop sends, onto a screen. Both
// paths share the history of the packing, so it sees every message.
type updates struct {
	unpacker
	pace     pace
	screen   *screen
	pieces   []byte
	joining  bool
	kind     int // of the pieces
	unpacked []uint16
}

// fast reads the updates in a message of the fast path, without its head.
func (u *updates) fast(p []byte) error {
	for r := (reader{p: p}); len(r.p) > 0; {
		head, flags := r.u8(), 0
		if head>>6 == 2 {
			flags = r.u8()
		}
		data := r.take(r.u16())
		if r.short {
			return errShort
		}
		if err := u.piece(head&0x0f, head>>4&3, data, flags); err != nil {
			return err
		}
	}
	return nil
}

func (u *updates) piece(kind, piece int, data []byte, flags int) error {
	data, err := u.unpack(data, flags)
	if err != nil {
		return err
	}
	if err := u.pace.spend(len(data)); err != nil {
		return err
	}
	if piece == pieceOnly {
		return u.update(kind, data)
	}
	if piece == pieceFirst {
		u.pieces, u.kind, u.joining = u.pieces[:0], kind, true
	}
	if !u.joining || kind != u.kind || len(u.pieces)+len(data) > maxPieces {
		return broken("the desktop sent a picture whose parts do not fit")
	}
	u.pieces = append(u.pieces, data...)
	if piece != pieceLast {
		return nil
	}
	u.joining = false
	return u.update(kind, u.pieces)
}

func (u *updates) update(kind int, data []byte) error {
	switch {
	case kind == updateBitmap:
		r := reader{p: data}
		r.u16() // the kind once more
		return u.bitmaps(&r)
	case kind == updatePalette, kind == updateSync, kind >= updateNoPointer && kind <= updateNewPointer:
		return nil
	}
	return broken("the desktop sent pictures in a way that it was not asked for (%d)", kind)
}

// bitmaps paints a list of bitmaps.
func (u *updates) bitmaps(r *reader) error {
	for range r.u16() {
		left, top, right := r.u16(), r.u16(), r.u16()
		r.u16() // the lower edge, which the height says too
		width, height, depth := r.u16(), r.u16(), r.u16()
		flags := r.u16()
		data := r.take(r.u16())
		if r.short {
			return errShort
		}
		if depth != 16 {
			return broken("the desktop sent pictures with %d bits, not 16", depth)
		}
		if width == 0 || height == 0 || width*height > maxBitmap {
			return errRuns
		}
		if err := u.pace.spend(width * height); err != nil {
			return err
		}
		if err := u.bitmap(data, flags, width, height); err != nil {
			return err
		}
		u.screen.paint(left, top, right-left+1, u.unpacked, width)
	}
	if r.short {
		return errShort
	}
	return nil
}

// bitmap unpacks one into u.unpacked.
func (u *updates) bitmap(data []byte, flags, width, height int) error {
	if cap(u.unpacked) < width*height {
		u.unpacked = make([]uint16, width*height)
	}
	u.unpacked = u.unpacked[:width*height]
	if flags&bitmapRuns != 0 {
		if flags&bitmapNoHead == 0 {
			if len(data) < 8 {
				return errShort
			}
			data = data[8:]
		}
		return unrun(data, u.unpacked, width)
	}
	r := reader{p: data}
	for row := 0; row < len(u.unpacked); row += width {
		for i := range width {
			u.unpacked[row+i] = uint16(r.u16()) //nolint:gosec // G115: 16 bits
		}
		r.take(width % 2 * 2) // rows have a multiple of 4 bytes
	}
	if r.short {
		return errShort
	}
	return nil
}
