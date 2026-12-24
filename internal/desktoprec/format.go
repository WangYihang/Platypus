// Package desktoprec writes and reads recordings of desktops
// (docs/design/remote-desktop.md). One is two files with one clock, in ms:
//
// The pictures, messages of RFB that noVNC plays:
//
//	{"version":1,...}\n    a Header
//	block, block, ...      head of 16 bytes, then zstd of (ms, length, messages)...
//	index                  the heads of all blocks again, marked X instead of B
//	"PDRX", the length of the line, the number of blocks
//
// Numbers have 32 bits, little-endian. A block that is a seek point needs none
// before it. The input, one line for each event: see input.go.
//
// Both are kept in parts, 000001.desktop and so on, which one after the other are
// the file. A part of the pictures begins with a seek point, so it can be read
// without the others.
package desktoprec

import (
	"encoding/binary"
)

// Header is the first line of the pictures.
type Header struct {
	Version  int    `json:"version"`
	Protocol string `json:"protocol"` // of the messages: "rfb"
	Width    int    `json:"width"`
	Height   int    `json:"height"`
}

const (
	headSize   = 16
	footerSize = 12
	footerMark = "PDRX"
)

// The kinds of a block, bits of its second byte.
const (
	kindSeek = 1
	// kindSparse: only full pictures from here to the next block.
	kindSparse = 2
	// kindGap: what came before it could not be written.
	kindGap = 4
	// kindPart: the first block of a part.
	kindPart = 8
)

type head struct {
	kind         byte
	first, last  uint32 // ms
	packedLength uint32
}

const (
	blockMark = 'B'
	indexMark = 'X'
	// openMark is that of a block whose length is not known yet.
	openMark = 'b'
	// lineMark is the first head of the index in the spool, with the length of the line.
	lineMark = 'H'
)

func (h head) append(to []byte, mark byte) []byte {
	to = append(to, mark, h.kind, 0, 0)
	for _, n := range []uint32{h.first, h.last, h.packedLength} {
		to = binary.LittleEndian.AppendUint32(to, n)
	}
	return to
}

func parseHead(p []byte) head {
	n := func(at int) uint32 { return binary.LittleEndian.Uint32(p[at:]) }
	return head{p[1], n(4), n(8), n(12)}
}

func appendFooter(to []byte, line, blocks int) []byte {
	to = append(to, footerMark...)
	to = binary.LittleEndian.AppendUint32(to, uint32(line))     //nolint:gosec // G115: at most maxHeader
	return binary.LittleEndian.AppendUint32(to, uint32(blocks)) //nolint:gosec // G115: one in 10 s, or 8 MB
}
