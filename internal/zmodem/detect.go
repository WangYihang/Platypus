package zmodem

import (
	"bytes"
	"encoding/hex"
)

// Kind is what a program on the host wants to do.
type Kind int

// Kinds of a start header.
const (
	None Kind = iota
	// HostSends: sz wants to send files.
	HostSends
	// HostReceives: rz waits for files.
	HostReceives
)

// startLen is the length of a start header from its ZDLE on: ZDLE, 'B' and
// 14 hex digits (type, argument, CRC).
const startLen = 16

// Detector finds the start of a transfer in a terminal's output.
type Detector struct {
	held []byte  // an incomplete header, kept back
	head []byte  // see Start
	last [2]byte // the two bytes before held
}

// Feed takes the next output. It returns what to show and, when a start
// header is complete, its kind and the bytes after it. The header must be
// exact, with a correct checksum. Only output that ends inside one is kept
// back, until the next call.
func (d *Detector) Feed(p []byte) (show []byte, kind Kind, rest []byte) {
	if len(d.held) == 0 && bytes.IndexByte(p, dle) < 0 {
		d.remember(p)
		return p, None, nil
	}
	buf := append(d.held, p...)
	d.held = nil
	for from := 0; ; {
		i := bytes.IndexByte(buf[from:], dle)
		if i < 0 {
			break
		}
		at := from + i
		from = at + 1
		if d.before(buf, at) != [2]byte{pad, pad} {
			continue
		}
		head := buf[at:min(at+startLen, len(buf))]
		if len(head) < startLen {
			if maybeStart(head) {
				d.held = bytes.Clone(head)
				d.last = [2]byte{pad, pad}
				return buf[:at], None, nil
			}
			continue
		}
		if kind = startKind(head); kind != None {
			d.last = [2]byte{}
			show = bytes.TrimSuffix(buf[:at], []byte("**"))
			d.head = bytes.Clone(buf[len(show) : at+startLen])
			return show, kind, buf[at+startLen:]
		}
	}
	d.remember(buf)
	return buf, None, nil
}

// Start is the last start header that Feed found and did not show.
func (d *Detector) Start() []byte { return d.head }

// before is the two bytes in front of buf[at].
func (d *Detector) before(buf []byte, at int) [2]byte {
	switch at {
	case 0:
		return d.last
	case 1:
		return [2]byte{d.last[1], buf[0]}
	}
	return [2]byte{buf[at-2], buf[at-1]}
}

func (d *Detector) remember(p []byte) {
	if len(p) > 0 {
		d.last = d.before(p, len(p))
	}
}

// maybeStart reports whether an incomplete header may still become one.
func maybeStart(head []byte) bool {
	const zeros = "\x18B0"
	n := min(len(head), len(zeros))
	return string(head[:n]) == zeros[:n]
}

func startKind(head []byte) Kind {
	if !maybeStart(head) {
		return None
	}
	h, ok := parseHex(head[2:])
	switch {
	case ok && h.typ == zrqinit:
		return HostSends
	case ok && h.typ == zrinit:
		return HostReceives
	}
	return None
}

// parseHex decodes the 14 digits of a hex header.
func parseHex(digits []byte) (header, bool) {
	var b [7]byte
	if _, err := hex.Decode(b[:], digits); err != nil || crc16(b[:]) != 0 {
		return header{}, false
	}
	return header{typ: b[0], arg: [4]byte(b[1:5])}, true
}

// Flush returns what Feed kept back, for when no more output follows.
func (d *Detector) Flush() []byte {
	held := d.held
	d.held = nil
	d.remember(held)
	return held
}

// Holding reports whether Feed kept something back.
func (d *Detector) Holding() bool { return len(d.held) > 0 }
