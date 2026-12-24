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
package desktoprec

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/klauspost/compress/zstd"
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
	// maxHeader is more than the first line ever has.
	maxHeader = 4 << 10
)

// The kinds of a block, bits of its second byte.
const (
	kindSeek = 1
	// kindSparse: only full pictures from here to the next block.
	kindSparse = 2
)

type head struct {
	kind         byte
	first, last  uint32 // ms
	packedLength uint32
}

const (
	blockMark = 'B'
	indexMark = 'X'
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
	return binary.LittleEndian.AppendUint32(to, uint32(blocks)) //nolint:gosec // G115: maxFile has fewer
}

// encoder is shared: EncodeAll keeps nothing between calls.
var encoder = func() *zstd.Encoder {
	e, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(2))
	if err != nil {
		panic(err)
	}
	return e
}()

// Repair ends the pictures that a crash cut off: it takes the last block out if
// it is not whole, and writes the index. It does nothing to a file that has its end.
func Repair(path string) (err error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0) //nolint:gosec // G304: in the spool
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	size, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	line, err := headerLine(f)
	if err != nil {
		return err
	}
	tail := make([]byte, headSize+footerSize)
	if size >= int64(line+len(tail)) {
		if _, err := f.ReadAt(tail, size-int64(len(tail))); err != nil {
			return err
		}
		if string(tail[headSize:headSize+len(footerMark)]) == footerMark && tail[0] == indexMark {
			return nil
		}
	}
	index, end, err := scan(f, int64(line), size)
	if err != nil {
		return err
	}
	if err := f.Truncate(end); err != nil {
		return err
	}
	_, err = f.WriteAt(appendFooter(index, line, len(index)/headSize), end)
	return err
}

// scan reads the heads of the whole blocks from at on, and returns their index
// and where they end.
func scan(f io.ReaderAt, at, size int64) (index []byte, end int64, err error) {
	for p := make([]byte, headSize); at+headSize <= size; {
		if _, err := f.ReadAt(p, at); err != nil {
			return nil, 0, err
		}
		h := parseHead(p)
		next := at + headSize + int64(h.packedLength)
		if p[0] != blockMark || next > size {
			break
		}
		index, at = h.append(index, indexMark), next
	}
	return index, at, nil
}

func headerLine(f io.ReaderAt) (length int, err error) {
	p := make([]byte, maxHeader)
	n, err := f.ReadAt(p, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return 0, err
	}
	for i, c := range p[:n] {
		if c == '\n' {
			return i + 1, json.Unmarshal(p[:i], new(Header))
		}
	}
	return 0, fmt.Errorf("not a recording of a desktop")
}
