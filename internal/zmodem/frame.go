// Package zmodem speaks the part of the ZMODEM protocol that lrzsz's sz
// and rz use, over a terminal (#488). The server runs it, so that a file
// moved by a shell is checked, limited and recorded like one moved by the
// file manager. See docs/design/terminal-transfers.md.
//
// The link under a terminal loses and changes nothing, so an error ends the
// transfer; there is no resend and no resume.
package zmodem

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"hash/crc32"
)

// Header types.
const (
	zrqinit  = 0
	zrinit   = 1
	zsinit   = 2
	zack     = 3
	zfile    = 4
	zskip    = 5
	zabort   = 7
	zfin     = 8
	zrpos    = 9
	zdata    = 10
	zeof     = 11
	zferr    = 12
	zcan     = 16
	zfreecnt = 17
)

// Framing bytes.
const (
	pad  = '*'
	dle  = 0x18 // ZDLE, which is also CAN
	bin  = 'A'  // binary header, CRC-16
	hexa = 'B'  // hex header, CRC-16
	b32  = 'C'  // binary header, CRC-32

	crcE = 'h' // the last subpacket of a frame, a header follows
	crcG = 'i' // more subpackets follow
	crcQ = 'j' // more follow, answer with an ACK
	crcW = 'k' // the last subpacket, answer with an ACK

	// cansToAbort is how many CAN in a row end a session.
	cansToAbort = 5
)

// Receiver abilities in the last byte of a ZRINIT: full duplex, overlapped
// I/O, CRC-32.
const canAll = 0x01 | 0x02 | 0x20

// Errors of a transfer.
var (
	// ErrNoPeer: nothing on the host answered; the start header was only
	// text.
	ErrNoPeer = errors.New("no answer from the host")
	// ErrHostCanceled: sz or rz ended the transfer itself.
	ErrHostCanceled = errors.New("ended by the host")
	// ErrTimeout: the host was silent for too long.
	ErrTimeout = errors.New("the host stopped answering")
	// ErrSkip, returned for a file, passes over it.
	ErrSkip = errors.New("skipped")

	errProtocol = errors.New("the stream is damaged")
)

type header struct {
	typ byte
	arg [4]byte
	// wide: the subpackets that follow carry a CRC-32.
	wide bool
}

func (h header) pos() int64 { return int64(binary.LittleEndian.Uint32(h.arg[:])) }

func posArg(n int64) (a [4]byte) {
	binary.LittleEndian.PutUint32(a[:], uint32(n)) //nolint:gosec // G115: sizes are checked against MaxSize
	return a
}

// crc16 is CRC-16/XMODEM.
func crc16(b []byte) uint16 {
	var c uint16
	for _, x := range b {
		c = c<<8 ^ crcTable[byte(c>>8)^x]
	}
	return c
}

var crcTable = func() (t [256]uint16) {
	for i := range t {
		c := uint16(i) << 8
		for range 8 {
			if c&0x8000 != 0 {
				c = c<<1 ^ 0x1021
			} else {
				c <<= 1
			}
		}
		t[i] = c
	}
	return t
}()

// checksum is the CRC of b as it is sent.
func checksum(b []byte, wide bool) []byte {
	if wide {
		return binary.LittleEndian.AppendUint32(nil, crc32.ChecksumIEEE(b))
	}
	return binary.BigEndian.AppendUint16(nil, crc16(b))
}

// What this package sends contains no CR, LF or other control character but
// the three below. If sz or rz is gone, a shell gets it as typed text: no
// line of it may be entered as a command.
const (
	// killLine and bell go out as they are: escaped, they are the keys
	// Ctrl+X U (undo) and Ctrl+X G (expand) of a shell, the first of which
	// takes minutes on the tail of a file. As they are, they clear the line.
	killLine = 0x15
	bell     = 0x07
)

// hexHeader encodes a header the way a terminal can carry it. lrzsz wants
// a CR LF after it and ignores the high bit of both.
func hexHeader(typ byte, arg [4]byte) []byte {
	h := append([]byte{typ}, arg[:]...)
	h = append(h, checksum(h, false)...)
	return append([]byte("**\x18B"+hex.EncodeToString(h)), 0x8d, 0x8a)
}

// binHeader encodes the header of a frame that has subpackets.
func binHeader(typ byte, arg [4]byte) []byte {
	h := append([]byte{typ}, arg[:]...)
	return escape([]byte{pad, dle, bin}, append(h, checksum(h, false)...))
}

// subpacket encodes data, closed with end.
func subpacket(data []byte, end byte) []byte {
	out := escape(make([]byte, 0, len(data)*5/4+8), data)
	sum := checksum(append(bytes.Clone(data), end), false)
	return escape(append(out, dle, end), sum)
}

// escape appends b to dst with the control characters escaped.
func escape(dst, b []byte) []byte {
	for _, x := range b {
		if x&0x60 == 0 && x != killLine && x != bell {
			dst = append(dst, dle, x^0x40)
		} else {
			dst = append(dst, x)
		}
	}
	return dst
}
