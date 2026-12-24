package rfb

import (
	"bytes"
	"encoding/binary"
	"io"

	"github.com/klauspost/compress/zlib"
)

// recordInput keeps msg of the browser, which goes to the desktop.
func (s *Session) recordInput(msg []byte) {
	if s.recorder == nil {
		return
	}
	switch msg[0] {
	case msgKey:
		s.recordKey(msg[1] != 0, msg[4:], 0)
	case msgQEMU:
		s.recordKey(msg[2]|msg[3] != 0, msg[4:], binary.BigEndian.Uint32(msg[8:]))
	case msgPointer:
		buttons := int(msg[1] &^ extendedPointer)
		if len(msg) > 6 {
			buttons |= int(msg[6]) << 7
		}
		s.recorder.Pointer(int(binary.BigEndian.Uint16(msg[2:])), int(binary.BigEndian.Uint16(msg[4:])), buttons)
	case msgCutText:
		if text, ok := pasted(msg); ok {
			s.recorder.Paste(text)
		}
	}
}

func (s *Session) recordKey(down bool, p []byte, scancode uint32) {
	keysym := binary.BigEndian.Uint32(p)
	s.recorder.Key(down, keysym, scancode, keyText(keysym))
}

// keyText is what a key writes, if its number says so.
func keyText(keysym uint32) string {
	switch {
	case keysym >= 0x20 && keysym < 0x7f, keysym >= 0xa0 && keysym < 0x100:
		return string(rune(keysym))
	case keysym>>24 == 1:
		return string(rune(keysym & 0xffffff))
	case keysym >= 0xffb0 && keysym <= 0xffb9: // the digits at the right
		return string(rune('0' + keysym - 0xffb0))
	case keysym == 0xff0d, keysym == 0xff8d:
		return "\n"
	}
	return ""
}

// The extended form of a text for the clipboard.
const (
	cutProvide = 1 << 28 // it has the content
	cutText    = 1
	cutFormats = 1<<16 - 1
)

// providesMore says whether msg has another content than text, which would not be
// in the recording.
func providesMore(msg []byte) bool {
	if int32(binary.BigEndian.Uint32(msg[4:])) >= 0 || len(msg) < 12 { //nolint:gosec // G115: signed by the protocol
		return false
	}
	flags := binary.BigEndian.Uint32(msg[8:])
	return flags&cutProvide != 0 && flags&cutFormats != cutText
}

// pasted is the text of msg. What cannot be read is given as it came, and
// messages of the extended form without content are none.
func pasted(msg []byte) (text []byte, ok bool) {
	body := msg[8:]
	if int32(binary.BigEndian.Uint32(msg[4:])) >= 0 { //nolint:gosec // G115: signed by the protocol
		runes := make([]rune, len(body)) // Latin-1
		for i, c := range body {
			runes[i] = rune(c)
		}
		return []byte(string(runes)), true
	}
	if len(body) < 4 || binary.BigEndian.Uint32(body)&cutProvide == 0 {
		return nil, false
	}
	if binary.BigEndian.Uint32(body)&cutText != 0 {
		if text, err := unpackText(body[4:]); err == nil {
			return bytes.TrimSuffix(text, []byte{0}), true
		}
	}
	return body, true
}

func unpackText(p []byte) ([]byte, error) {
	z, err := zlib.NewReader(bytes.NewReader(p))
	if err != nil {
		return nil, err
	}
	var size uint32
	if err := binary.Read(z, binary.BigEndian, &size); err != nil {
		return nil, err
	}
	text, err := io.ReadAll(io.LimitReader(z, int64(min(size, MaxClipboard+1))))
	if err != nil || len(text) != int(size) {
		return nil, errPacked
	}
	return text, nil
}
