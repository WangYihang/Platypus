package rfb

import "encoding/binary"

// What a desktop with another protocol needs to be recorded like one of VNC.

// Errorf is an Error of another protocol.
func Errorf(format string, v ...any) error { return broken(format, v...) }

// SizeMessage is an update that only says how large the screen is.
func SizeMessage(s Screen) []byte { return sizeMessage(s) }

// Check says whether a screen of this size is supported.
func (s Screen) Check() error { return s.check() }

// Update is a message with uncompressed pictures.
type Update struct {
	msg   []byte
	rects uint16
}

// Rect begins a picture. The caller appends w*h pixels to the result, each as
// red, green, blue and 0, and gives it to Painted.
func (u *Update) Rect(x, y, w, h int) []byte {
	if u.rects == 0 {
		u.msg = append(u.msg[:0], fromUpdate, 0, 0, 0)
	}
	for _, n := range []int{x, y, w, h} {
		u.msg = binary.BigEndian.AppendUint16(u.msg, uint16(n)) //nolint:gosec // G115: inside a Screen
	}
	return binary.BigEndian.AppendUint32(u.msg, encRaw)
}

// Painted ends the picture that Rect began, and returns the message if it is
// large enough. It is valid until the next Rect.
func (u *Update) Painted(msg []byte) []byte {
	u.msg = msg
	if u.rects++; len(msg) >= messageSize {
		return u.End()
	}
	return nil
}

// End is the message with what is left, or nil.
func (u *Update) End() []byte {
	if u.rects == 0 {
		return nil
	}
	binary.BigEndian.PutUint16(u.msg[2:], u.rects)
	u.rects = 0
	return u.msg
}

// KeyText is what a key writes, if its number says so.
func KeyText(keysym uint32) string { return keyText(keysym) }
