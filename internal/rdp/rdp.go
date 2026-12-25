// Package rdp carries the desktop of a Windows host to a browser, over RDP
// ([MS-RDPBCGR]). The browser asks for the simplest pictures, bitmaps of 16 bits,
// and here everything else is refused: what passes can be recorded.
package rdp

import (
	"encoding/binary"

	"github.com/WangYihang/Platypus/internal/rfb"
)

var broken = rfb.Errorf

// errShort is a message that ends before it should.
var errShort = broken("the desktop sent a message that is cut off")

// reader reads the numbers of a message, little-endian. After the end it gives
// zeros, and short is true.
type reader struct {
	p     []byte
	short bool
}

func (r *reader) take(n int) []byte {
	if n < 0 || n > len(r.p) {
		r.p, r.short = nil, true
		return nil
	}
	out := r.p[:n]
	r.p = r.p[n:]
	return out
}

func (r *reader) u8() int {
	if p := r.take(1); p != nil {
		return int(p[0])
	}
	return 0
}

func (r *reader) u16() int {
	if p := r.take(2); p != nil {
		return int(binary.LittleEndian.Uint16(p))
	}
	return 0
}
