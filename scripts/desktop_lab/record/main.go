// Lab of docs/design/remote-desktop.md: makes a recording of the bytes that a
// VNC desktop sent, which a player can start in the middle of.
//
//	record IN.tap OUT.pdr [BLOCK_MB [LIMIT_KB_S]]
//
// IN is a list of (ms, length, bytes). The sign-in, the clipboard and flow
// control are left out. Tight and ZRLE share zlib streams from the first
// picture to the last, so each rectangle is unpacked and written as stored
// deflate: no rectangle then needs an earlier one. gzip packs it again, block
// by block. A block starts at each full picture: a seek point.
package main

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"time"

	"github.com/klauspost/compress/zstd"
)

const (
	encTight, encTightPNG, encZRLE        = 7, -260, 16
	encSize, encLast, encCursor, encXSize = -223, -224, -239, -308
	encVMCursor                           = 0x574d5664
)

type reader struct {
	b   []byte
	pos int
}

func (r *reader) take(n int) []byte {
	if n < 0 || r.pos+n > len(r.b) {
		panic(io.ErrUnexpectedEOF)
	}
	r.pos += n
	return r.b[r.pos-n : r.pos]
}
func (r *reader) u8() int  { return int(r.take(1)[0]) }
func (r *reader) u16() int { return int(binary.BigEndian.Uint16(r.take(2))) }
func (r *reader) u32() int { return int(binary.BigEndian.Uint32(r.take(4))) }
func (r *reader) compact() int {
	n := 0
	for i := 0; i < 3; i++ {
		c := r.u8()
		n |= (c & 0x7f) << (7 * i)
		if i == 2 {
			n = n&0x3fff | c<<14
		}
		if c&0x80 == 0 {
			break
		}
	}
	return n
}

type stream struct {
	in *bytes.Buffer
	z  io.ReadCloser
}

func (s *stream) unpack(p []byte, want int) []byte {
	if s.in == nil {
		s.in = &bytes.Buffer{}
	}
	s.in.Write(p)
	if s.z == nil {
		var err error
		if s.z, err = zlib.NewReader(s.in); err != nil {
			panic(err)
		}
	}
	if want >= 0 {
		out := make([]byte, want)
		if _, err := io.ReadFull(s.z, out); err != nil {
			panic(fmt.Errorf("tight: %w", err))
		}
		return out
	}
	// ZRLE does not say how long it is unpacked: read until the input is used up.
	var out []byte
	buf := make([]byte, 64<<10)
	for {
		n, err := s.z.Read(buf)
		out = append(out, buf[:n]...)
		if s.in.Len() == 0 && n < 32<<10 || err != nil {
			return out
		}
	}
}

func stored(p []byte, header bool) []byte {
	var out []byte
	if header {
		out = []byte{0x78, 0x01}
	}
	for len(p) > 0 {
		n := min(len(p), 65535)
		out = append(out, 0, byte(n), byte(n>>8), ^byte(n), ^byte(n>>8))
		out = append(out, p[:n]...)
		p = p[n:]
	}
	return out
}

func compact(n int) []byte {
	if n < 1<<7 {
		return []byte{byte(n)}
	}
	if n < 1<<14 {
		return []byte{byte(n) | 0x80, byte(n >> 7)}
	}
	return []byte{byte(n) | 0x80, byte(n>>7) | 0x80, byte(n >> 14)}
}

type state struct {
	tight         [4]stream
	zrle          stream
	width, height int
	cursor        []byte // the last one, whole rectangle
	seen          map[int]int
}

// rect reads the body of one rectangle and gives it back without history.
func (s *state) rect(r *reader, w, h, enc int) []byte {
	from := r.pos
	same := func() []byte { return r.b[from:r.pos] }
	s.seen[enc]++
	switch enc {
	case 0:
		r.take(w * h * 4)
	case 1:
		r.take(4)
	case encTight, encTightPNG:
		ctl := r.u8()
		for i := range s.tight {
			if ctl>>i&1 == 1 {
				s.tight[i] = stream{}
			}
		}
		kind := ctl >> 4
		switch {
		case kind == 8:
			r.take(3)
			return same()
		case kind == 9 || kind == 10:
			r.take(r.compact())
			return same()
		case kind > 10:
			panic("tight: unknown kind")
		}
		id, size := kind&3, w*h*3
		if kind&4 != 0 {
			switch r.u8() {
			case 1:
				n := r.u8() + 1
				r.take(3 * n)
				if size = w * h; n <= 2 {
					size = (w + 7) / 8 * h
				}
			}
		}
		if size < 12 {
			r.take(size)
			return same()
		}
		head := bytes.Clone(same())
		head[0] = head[0]&0xf0 | 1<<id
		data := stored(s.tight[id].unpack(r.take(r.compact()), size), true)
		if len(data) >= 1<<22 {
			panic("tight: rectangle too large for its length") // to be split in rows
		}
		return append(append(head, compact(len(data))...), data...)
	case encZRLE:
		// The player puts the zlib header before the first one it plays.
		data := stored(s.zrle.unpack(r.take(r.u32()), -1), false)
		return append(binary.BigEndian.AppendUint32(nil, uint32(len(data))), data...)
	case encCursor:
		r.take(w*h*4 + (w+7)/8*h)
	case encVMCursor:
		n := w * h * 4
		if r.u8() == 0 {
			n *= 2
		}
		r.take(1 + n)
	case encSize:
		s.width, s.height = w, h
	case encXSize:
		n := r.u8()
		r.take(3 + 16*n)
		s.width, s.height = w, h
	case encLast, -258, -316:
	case -261:
		r.take(1)
	case -307:
		r.take(r.u32())
	default:
		panic(fmt.Errorf("unknown encoding %d", enc))
	}
	return same()
}

// message reads one message; keep is nil if it is not for the recording.
func (s *state) message(r *reader) (keep []byte, area int) {
	from := r.pos
	switch t := r.u8(); t {
	case 0:
		r.take(1)
		n := r.u16()
		out, count := []byte{0, 0, 0, 0}, 0
		for i := 0; i < n; i++ {
			head := r.take(12)
			w, h := int(binary.BigEndian.Uint16(head[4:])), int(binary.BigEndian.Uint16(head[6:]))
			enc := int(int32(binary.BigEndian.Uint32(head[8:])))
			body := s.rect(r, w, h, enc)
			if enc == encLast {
				break
			}
			if enc == encCursor || enc == encVMCursor {
				s.cursor = append(bytes.Clone(head), body...)
			}
			if enc >= 0 || enc == encTightPNG {
				area += w * h
				if enc == 1 {
					area -= w * h // CopyRect needs the old picture
				}
			}
			out = append(append(out, head...), body...)
			count++
		}
		binary.BigEndian.PutUint16(out[2:], uint16(count))
		return out, area
	case 1:
		r.take(3)
		r.take(6 * r.u16())
		return r.b[from:r.pos], 0
	case 2:
	case 3: // the clipboard
		r.take(3)
		n := int(int32(r.u32()))
		r.take(max(n, -n))
	case 150:
	case 248:
		r.take(7)
		r.take(r.u8())
	case 250:
		r.take(3)
	default:
		panic(fmt.Errorf("unknown message %d at %d", t, from))
	}
	return nil, 0
}

func main() {
	number := func(i, or int) int {
		if len(os.Args) > i {
			or, _ = strconv.Atoi(os.Args[i])
		}
		return or
	}
	blockSize, limit := number(3, 1)<<20, number(4, 0)*1000
	budget, budgetAt, sparse, dropped := 10*limit, 0, false, 0
	raw, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	var all []byte
	var ends, times []int
	for p := raw; len(p) >= 8; {
		n := int(binary.LittleEndian.Uint32(p[4:]))
		all = append(all, p[8:8+n]...)
		ends, times = append(ends, len(all)), append(times, int(binary.LittleEndian.Uint32(p)))
		p = p[8+n:]
	}
	r := &reader{b: all}
	at := func() int { return times[min(sort.SearchInts(ends, r.pos), len(times)-1)] }
	// The sign-in with a VNC password: version, types, challenge, result.
	r.take(12)
	r.take(r.u8())
	r.take(16 + 4)
	s := &state{seen: map[int]int{}}
	s.width, s.height = r.u16(), r.u16()
	r.take(16)
	r.take(r.u32())

	out, err := os.Create(os.Args[2])
	if err != nil {
		panic(err)
	}
	head, _ := json.Marshal(map[string]any{"version": 1, "protocol": "rfb", "width": s.width, "height": s.height})
	fmt.Fprintf(out, "%s\n", head)

	var block []byte
	first, last, seek, blocks, seeks := 0, 0, 0, 0, 0
	unpacked, zstdSize := 0, 0
	pack := time.Duration(0)
	enc, _ := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault))
	// A block: 'B', 1 if it is a seek point, 2 bytes 0, first and last ms, packed length.
	flush := func() {
		if len(block) == 0 {
			return
		}
		t0 := time.Now()
		var z bytes.Buffer
		g, _ := gzip.NewWriterLevel(&z, 6)
		_, _ = g.Write(block)
		_ = g.Close()
		pack += time.Since(t0)
		zstdSize += len(enc.EncodeAll(block, nil))
		h := []byte{'B', byte(seek), 0, 0}
		for _, v := range []int{first, last, z.Len()} {
			h = binary.LittleEndian.AppendUint32(h, uint32(v))
		}
		_, _ = out.Write(append(h, z.Bytes()...))
		blocks, seeks = blocks+1, seeks+seek
		budget = min(10*limit, budget+(last-budgetAt)*limit/1000) - z.Len()
		budgetAt = last
		if limit > 0 && budget < 0 {
			sparse = true
		}
		unpacked += len(block)
		block, seek = nil, 0
	}
	add := func(ms int, m []byte) {
		if len(block) == 0 {
			first = ms
		}
		last = ms
		block = binary.LittleEndian.AppendUint32(block, uint32(ms))
		block = binary.LittleEndian.AppendUint32(block, uint32(len(m)))
		block = append(block, m...)
	}
	start := time.Now()
	func() {
		defer func() {
			if e := recover(); e != nil && e != io.ErrUnexpectedEOF {
				panic(e)
			} else if e != nil {
				fmt.Println("input ends in the middle of a message: kept what is whole")
			}
		}()
		for r.pos < len(all) {
			m, area := s.message(r)
			if m == nil {
				continue
			}
			full := area >= s.width*s.height
			if full {
				flush()
				if limit > 0 && min(10*limit, budget+(at()-budgetAt)*limit/1000) > 5*limit {
					sparse = false
				}
			} else if sparse {
				dropped++
				continue
			}
			if full {
				seek = 1
				size := binary.BigEndian.AppendUint16(nil, uint16(s.width))
				size = binary.BigEndian.AppendUint16(size, uint16(s.height))
				first := append([]byte{0, 0, 0, 1, 0, 0, 0, 0}, size...)
				add(at(), append(first, 0xff, 0xff, 0xff, 0x21)) // DesktopSize
				if s.cursor != nil {
					add(at(), append([]byte{0, 0, 0, 1}, s.cursor...))
				}
			}
			add(at(), m)
			if len(block) > blockSize {
				flush()
			}
		}
	}()
	flush()
	size, _ := out.Seek(0, io.SeekCurrent)
	_ = out.Close()
	total := time.Since(start)
	fmt.Printf("%d ms of desktop: received %d, unpacked %d, gzip file %d (zstd %d); %d blocks, %d seek points; encodings %v; %d messages left out by the limit; %d ms of work, %d of it gzip\n",
		times[len(times)-1], len(all), unpacked, size, zstdSize, blocks, seeks, s.seen, dropped, total.Milliseconds(), pack.Milliseconds())
}
