package rdp

import (
	"sync"

	"github.com/WangYihang/Platypus/internal/rfb"
)

// tileSize is the side of the squares in which changes are noted.
const tileSize = 32

// maxScreen is a screen of 4K. One picture of it is held for each desktop, 16 MB,
// as RDP sends only changes, and the host chooses the size.
const maxScreen = 8 << 20

// box is what changed in a tile: from x0, y0 to before x1, y1.
type box struct{ x0, y0, x1, y1 int8 }

// screen is the picture of the desktop, for the recording. What changed is given
// to it as uncompressed messages of RFB, which the player reads.
type screen struct {
	to rfb.Recorder

	mu       sync.Mutex
	size     rfb.Screen
	pixels   []uint16 // red 5 bits, green 6, blue 5
	tiles    []box    // in rows
	across   int      // tiles in a row
	changed  bool
	resized  bool
	wantFull bool
	out      rfb.Update
}

// resize begins a new picture, which is black.
func (s *screen) resize(size rfb.Screen) error {
	if err := size.Check(); err != nil {
		return err
	}
	if size.Width*size.Height > maxScreen {
		return broken("the desktop is larger than 4K: %d x %d", size.Width, size.Height)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.across = (size.Width + tileSize - 1) / tileSize
	s.size = size
	// Often the size is the same, and a desktop may begin again at any time.
	s.pixels = blank(s.pixels, size.Width*size.Height)
	s.tiles = blank(s.tiles, s.across*((size.Height+tileSize-1)/tileSize))
	s.resized, s.wantFull = true, true
	return nil
}

// ask has the next record give a full picture.
func (s *screen) ask() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wantFull = true
}

// blank is n zeros, in p if it is large enough.
func blank[T any](p []T, n int) []T {
	if cap(p) < n {
		return make([]T, n)
	}
	p = p[:n]
	clear(p)
	return p
}

// paint draws rows of width pixels, the lowest first, with the upper left corner
// at x, y. Of each row the first w are shown.
func (s *screen) paint(x, y, w int, rows []uint16, width int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := len(rows) / width
	w = min(w, width, s.size.Width-x)
	bottom := min(y+h, s.size.Height)
	if w <= 0 || bottom <= y {
		return
	}
	for row := y; row < bottom; row++ {
		from := (y + h - 1 - row) * width
		copy(s.pixels[row*s.size.Width+x:], rows[from:from+w])
	}
	s.note(x, y, x+w, bottom)
}

// note marks the tiles of an area as changed.
func (s *screen) note(x0, y0, x1, y1 int) {
	s.changed = true
	for ty := y0 / tileSize; ty*tileSize < y1; ty++ {
		for tx := x0 / tileSize; tx*tileSize < x1; tx++ {
			left, top := tx*tileSize, ty*tileSize
			b := box{
				int8(max(x0-left, 0)), int8(max(y0-top, 0)), //nolint:gosec // G115: inside a tile
				int8(min(x1-left, tileSize)), int8(min(y1-top, tileSize)), //nolint:gosec // G115: inside a tile
			}
			if t := &s.tiles[ty*s.across+tx]; t.x1 == 0 {
				*t = b
			} else {
				*t = box{min(t.x0, b.x0), min(t.y0, b.y0), max(t.x1, b.x1), max(t.y1, b.y1)}
			}
		}
	}
}

// record gives the recorder what changed since the last call.
func (s *screen) record() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pixels == nil || !s.changed && !s.wantFull {
		return
	}
	size := rfb.SizeMessage(s.size)
	s.to.BeginUpdate(size)
	if s.resized {
		s.to.Picture(size)
	}
	full := s.wantFull
	if full {
		s.note(0, 0, s.size.Width, s.size.Height)
	}
	for at := 0; at < len(s.tiles); at += s.across {
		s.recordRow(s.tiles[at:at+s.across], at/s.across*tileSize)
	}
	if msg := s.out.End(); msg != nil {
		s.to.Picture(msg)
	}
	s.to.EndUpdate(full)
	s.changed, s.resized = false, false
	s.wantFull = s.to.WantsFull()
}

// recordRow gives the changes of a row of tiles, those of neighbours as one.
func (s *screen) recordRow(tiles []box, top int) {
	for i := 0; i < len(tiles); i++ {
		b := tiles[i]
		if b.x1 == 0 {
			continue
		}
		x0 := i*tileSize + int(b.x0)
		for b.x1 == tileSize && i+1 < len(tiles) {
			next := tiles[i+1]
			if next.x1 == 0 || next.x0 != 0 || next.y0 != b.y0 || next.y1 != b.y1 {
				break
			}
			i, b = i+1, next
		}
		s.recordArea(x0, top+int(b.y0), i*tileSize+int(b.x1), top+int(b.y1))
	}
	clear(tiles)
}

func (s *screen) recordArea(x0, y0, x1, y1 int) {
	msg := s.out.Rect(x0, y0, x1-x0, y1-y0)
	for y := y0; y < y1; y++ {
		for _, c := range s.pixels[y*s.size.Width+x0 : y*s.size.Width+x1] {
			r, g, b := byte(c>>11), byte(c>>5&0x3f), byte(c&0x1f)
			msg = append(msg, r<<3|r>>2, g<<2|g>>4, b<<3|b>>2, 0)
		}
	}
	if whole := s.out.Painted(msg); whole != nil {
		s.to.Picture(whole)
	}
}
