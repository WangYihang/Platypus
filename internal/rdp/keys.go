package rdp

import (
	"unicode/utf16"

	"github.com/WangYihang/Platypus/internal/rfb"
)

// key is one in the recording: the number that VNC has for it, its place on the
// keyboard as VNC gives that, and its text.
type key struct {
	sym, scancode uint32
	text          string
}

// keyboard turns places into keys. RDP sends only the place, so that the text is
// that of a US keyboard: on others it is a guess, but the place is right.
type keyboard struct {
	shift             [2]bool
	numLock, capsLock bool
	high              rune // the first half of a character
}

const (
	placeShiftLeft  = 0x2a
	placeShiftRight = 0x36
	placeCapsLock   = 0x3a
	placeNumLock    = 0x45
	placePauseBegin = 0x1d
	symPause        = 0xff13
)

// rows are the places of characters, without and with Shift.
var rows = map[int][2]string{
	0x02: {"1234567890-=", "!@#$%^&*()_+"},
	0x10: {"qwertyuiop[]", "QWERTYUIOP{}"},
	0x1e: {"asdfghjkl;'`", `ASDFGHJKL:"~`},
	0x2b: {`\zxcvbnm,./`, "|ZXCVBNM<>?"},
	0x39: {" ", " "},
	0x56: {`\`, "|"},
}

// keypad begins at 0x47; without NumLock it has the keys of extendedKeys.
const keypad = "789-456+1230."

var plainKeys = map[int]uint32{
	0x01: 0xff1b, 0x0e: 0xff08, 0x0f: 0xff09, 0x1c: 0xff0d, 0x1d: 0xffe3, 0x2a: 0xffe1, 0x36: 0xffe2, 0x37: 0xffaa,
	0x38: 0xffe9, 0x3a: 0xffe5, 0x45: 0xff7f, 0x46: 0xff14, 0x57: 0xffc8, 0x58: 0xffc9,
}

var extendedKeys = map[int]uint32{
	0x1c: 0xff8d, 0x1d: 0xffe4, 0x35: 0xffaf, 0x37: 0xff61, 0x38: 0xffea, 0x46: 0xff6b,
	0x47: 0xff50, 0x48: 0xff52, 0x49: 0xff55, 0x4b: 0xff51, 0x4c: 0xff0b, 0x4d: 0xff53, 0x4f: 0xff57, 0x50: 0xff54, 0x51: 0xff56, 0x52: 0xff63, 0x53: 0xffff,
	0x5b: 0xffeb, 0x5c: 0xffec, 0x5d: 0xff67,
}

// code is the key at a place.
func (k *keyboard) code(place, flags int) key {
	down := flags&keyReleased == 0
	if flags&keyExtendedMore != 0 && place == placePauseBegin {
		return key{sym: symPause, scancode: uint32(place)} //nolint:gosec // G115: 8 bits
	}
	if flags&keyExtended != 0 {
		return key{sym: extendedKeys[place], scancode: uint32(place | 0x80), text: rfb.KeyText(extendedKeys[place])} //nolint:gosec // G115: 8 bits
	}
	switch place {
	case placeShiftLeft:
		k.shift[0] = down
	case placeShiftRight:
		k.shift[1] = down
	case placeCapsLock:
		k.capsLock = k.capsLock != down
	case placeNumLock:
		k.numLock = k.numLock != down
	}
	sym := k.sym(place)
	return key{sym: sym, scancode: uint32(place), text: rfb.KeyText(sym)} //nolint:gosec // G115: 8 bits
}

func (k *keyboard) sym(place int) uint32 {
	if place >= 0x3b && place <= 0x44 {
		return uint32(0xffbe + place - 0x3b) //nolint:gosec // G115: F1 to F10
	}
	if at := place - 0x47; at >= 0 && at < len(keypad) {
		if c := keypad[at]; k.numLock || c == '-' || c == '+' {
			return 0xff80 + uint32(c)
		}
		return extendedKeys[place]
	}
	for first, row := range rows {
		if at := place - first; at >= 0 && at < len(row[0]) {
			return uint32(k.typed(row[0][at], row[1][at]))
		}
	}
	return plainKeys[place]
}

func (k *keyboard) typed(plain, shifted byte) byte {
	letter := plain >= 'a' && plain <= 'z'
	if (k.shift[0] || k.shift[1]) != (letter && k.capsLock) {
		return shifted
	}
	return plain
}

// character is a key that was sent as its text, in UTF-16. Of one with two halves
// the second has the text.
func (k *keyboard) character(unit int) key {
	c := rune(unit) //nolint:gosec // G115: 16 bits
	if utf16.IsSurrogate(c) {
		if c < 0xdc00 {
			k.high = c
			return key{sym: 1<<24 | uint32(c)} //nolint:gosec // G115: 16 bits
		}
		c, k.high = utf16.DecodeRune(k.high, c), 0
	}
	sym := uint32(c) //nolint:gosec // G115: not negative
	if c < 0x20 || c > 0xff || c >= 0x7f && c < 0xa0 {
		sym |= 1 << 24
	}
	return key{sym: sym, text: rfb.KeyText(sym)}
}
