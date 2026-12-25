package rdp

import "encoding/binary"

// Flags of a compressed message.
const (
	packTypeMask  = 0x0f
	pack64K       = 1
	packPacked    = 0x20
	packAtFront   = 0x40
	packFlushed   = 0x80
	packedHistory = 64 << 10
)

var errPacked = broken("the desktop sent data that cannot be unpacked")

// unpacker is MPPC with 64 kB of history ([MS-RDPBCGR] 3.1.8.4.2), which all
// messages of the desktop share.
type unpacker struct {
	history []byte
	at      int
}

// unpack returns the plain data, which is valid until the next call.
func (u *unpacker) unpack(data []byte, flags int) ([]byte, error) {
	if flags&(packFlushed|packAtFront|packPacked) != 0 && u.history == nil {
		u.history = make([]byte, packedHistory)
	}
	if flags&packAtFront != 0 {
		u.at = 0
	}
	if flags&packFlushed != 0 {
		clear(u.history)
		u.at = 0
	}
	if flags&packPacked == 0 {
		return data, nil
	}
	if flags&packTypeMask != pack64K {
		return nil, broken("the desktop packs its data in a way that it was not asked for")
	}
	from := u.at
	bits := bitReader{p: data, left: 8 * len(data)}
	for bits.left >= 8 { // less is only filling
		if !u.token(&bits) {
			return nil, errPacked
		}
	}
	return u.history[from:u.at], nil
}

// token reads one byte, or a copy of earlier ones.
func (u *unpacker) token(b *bitReader) bool {
	if u.at >= len(u.history) {
		return false
	}
	next := b.peek(5)
	if next>>3 < 3 { // 0 and 7 bits, or 10 and 7 bits
		high := byte(0)
		if next>>4 == 1 {
			b.skip(1)
			high = 0x80
		}
		b.skip(1)
		u.history[u.at] = high | byte(b.read(7))
		u.at++
		return b.left >= 0
	}
	var back int
	switch {
	case next == 0b11111:
		b.skip(5)
		back = b.read(6)
	case next == 0b11110:
		b.skip(5)
		back = b.read(8) + 64
	case next>>1 == 0b1110:
		b.skip(4)
		back = b.read(11) + 320
	default:
		b.skip(3)
		back = b.read(16) + 2368
	}
	ones := 0
	for ; b.read(1) == 1; ones++ {
		if ones == 14 {
			return false
		}
	}
	length := 3
	if ones > 0 {
		length = 1<<(ones+1) + b.read(ones+1)
	}
	if b.left < 0 || back == 0 || back > len(u.history) || u.at+length > len(u.history) {
		return false
	}
	// Byte by byte: a copy may reach into itself, and before the beginning it
	// wraps around.
	for range length {
		u.history[u.at] = u.history[(u.at-back)&(packedHistory-1)]
		u.at++
	}
	return true
}

// bitReader reads bits, the highest first, and zeros after the end, where left
// is negative.
type bitReader struct {
	p    []byte
	at   int // in bits
	left int
}

func (b *bitReader) peek(n int) int {
	from := b.at >> 3
	var word uint32
	if from+4 <= len(b.p) {
		word = binary.BigEndian.Uint32(b.p[from:])
	} else {
		var tail [4]byte
		if from < len(b.p) {
			copy(tail[:], b.p[from:])
		}
		word = binary.BigEndian.Uint32(tail[:])
	}
	return int(word << (b.at & 7) >> (32 - n))
}

func (b *bitReader) skip(n int) { b.at, b.left = b.at+n, b.left-n }

func (b *bitReader) read(n int) int {
	v := b.peek(n)
	b.skip(n)
	return v
}
