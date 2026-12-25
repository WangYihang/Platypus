package rdp

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
)

// Messages come in two forms ([MS-RDPBCGR] 2.2.8 and 2.2.9): those of the fast
// path, with input or pictures, and all others inside TPKT.
const (
	formFast = 0
	formTPKT = 3
)

// dataHead is that of X.224 before every message inside TPKT but the first.
var dataHead = []byte{2, 0xf0, 0x80}

// Messages of MCS inside TPKT: their first byte.
const (
	mcsErect        = 0x04
	mcsDisconnect   = 0x20 // with two bits of the reason, see mcsKind
	mcsAttach       = 0x28
	mcsAttached     = 0x2e
	mcsJoin         = 0x38
	mcsJoined       = 0x3e
	mcsFromBrowser  = 0x64
	mcsFromDesktop  = 0x68
	mcsConnect      = 0x7f
	mcsMainChannel  = 1003 // every desktop uses this number for its own messages
	mcsHead         = 6    // before the length
	mcsWhole        = 0x30 // the first part and the last
	controlHeadSize = 6
)

// mcsKind is the kind of a message of MCS: the lowest bits belong to its content.
func mcsKind(body []byte) byte {
	if body[0]&^3 == mcsDisconnect {
		return mcsDisconnect
	}
	return body[0]
}

// frame is one message, with everything that is passed on.
type frame struct {
	raw  []byte
	fast bool
	body []byte // without the head of the form
}

// readFrame reads one message. who sent it is for the error.
func readFrame(r *bufio.Reader, who string) (frame, error) {
	head, err := r.Peek(1)
	if err != nil {
		return frame{}, err
	}
	switch head[0] & 3 {
	case formFast:
		return readFast(r, who)
	case formTPKT:
		raw, err := readTPKT(r, who)
		if err != nil {
			return frame{}, err
		}
		body, ok := bytes.CutPrefix(raw[4:], dataHead)
		if !ok || len(body) == 0 {
			return frame{}, broken("%s sent a message of an unknown form", who)
		}
		return frame{raw: raw, body: body}, nil
	}
	return frame{}, broken("%s sent a message of an unknown form", who)
}

func readFast(r *bufio.Reader, who string) (frame, error) {
	head, err := r.Peek(3)
	if err != nil {
		return frame{}, cut(err)
	}
	size, n := 2, int(head[1])
	if n&0x80 != 0 {
		size, n = 3, n&0x7f<<8|int(head[2])
	}
	if n <= size || head[0]>>6 != 0 { // the highest bits: encrypted once more
		return frame{}, broken("%s sent a message of an unknown form", who)
	}
	raw := make([]byte, n)
	_, err = io.ReadFull(r, raw)
	return frame{raw: raw, fast: true, body: raw[size:]}, cut(err)
}

func readTPKT(r io.Reader, who string) ([]byte, error) {
	head := make([]byte, 4)
	if _, err := io.ReadFull(r, head); err != nil {
		return nil, cut(err)
	}
	n := int(binary.BigEndian.Uint16(head[2:]))
	if head[0] != formTPKT || n < 7 {
		return nil, broken("%s does not speak RDP", who)
	}
	raw := append(head, make([]byte, n-4)...)
	_, err := io.ReadFull(r, raw[4:])
	return raw, cut(err)
}

// cut makes an end in the middle of a message one like any other.
func cut(err error) error {
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return io.EOF
	}
	return err
}

// channelData is what a message of MCS carries on the main channel: there are no
// others, as the browser may ask for none.
func channelData(body []byte, who string) ([]byte, error) {
	if len(body) < mcsHead+2 {
		return nil, broken("%s sent a message that is cut off", who)
	}
	if binary.BigEndian.Uint16(body[3:]) != mcsMainChannel {
		return nil, broken("%s sent something on a channel that is not open", who)
	}
	if body[mcsHead-1]&mcsWhole != mcsWhole { // else input could be hidden in the parts
		return nil, broken("%s sent a message in parts", who)
	}
	n, data := int(body[mcsHead]), body[mcsHead+1:]
	if n&0x80 != 0 {
		n, data = n&0x7f<<8|int(data[0]), data[1:]
	}
	if n != len(data) {
		return nil, broken("%s sent a message whose length is wrong", who)
	}
	return data, nil
}

// Kinds of a message on the main channel, the lowest bits of its second number.
// Those of the sign-in have another head there, with version 0.
const (
	controlVersion     = 0x10
	controlDemand      = 1 // the desktop says what it can
	controlConfirm     = 3 // the browser as well
	controlDeactivate  = 6
	controlData        = 7
	controlRedirection = 10
)

// control splits what is on the main channel into its messages. kind is -1 for one
// of the sign-in.
func control(p []byte, each func(kind int, body []byte) error) error {
	for len(p) > 0 {
		r := reader{p: p}
		size, kind := r.u16(), r.u16()
		if r.short {
			return errShort
		}
		if kind&0xfff0 != controlVersion {
			return each(-1, p)
		}
		if size < controlHeadSize || size > len(p) {
			return errShort
		}
		if err := each(kind&0x0f, p[controlHeadSize:size]); err != nil {
			return err
		}
		p = p[size:]
	}
	return nil
}

// sharedData is the head of a controlData message, and its content.
type sharedData struct {
	kind, packed int
	data         []byte
}

func parseSharedData(body []byte) (sharedData, error) {
	if len(body) < 12 {
		return sharedData{}, errShort
	}
	return sharedData{kind: int(body[8]), packed: int(body[9]), data: body[12:]}, nil
}
