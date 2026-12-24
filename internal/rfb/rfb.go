// Package rfb carries the desktop of a host, as VNC shows it, to a browser:
// RFB, the protocol of RFC 6143. It reads every message of both sides, so that
// only what it knows passes, and the clipboard only if it may.
package rfb

import (
	"errors"
	"fmt"
)

// The encodings of pictures that desktops are asked for. A desktop that sends
// another one ends the session, as nobody would know where it ends.
const (
	encRaw      = 0
	encCopyRect = 1
	encTight    = 7
	encZRLE     = 16
)

// Pseudo-encodings: what a client understands besides pictures.
const (
	encDesktopSize         = -223
	encLastRect            = -224
	encCursor              = -239
	encQEMUKey             = -258
	encQEMULed             = -261
	encDesktopName         = -307
	encExtendedDesktopSize = -308
	encFence               = -312
	encContinuousUpdates   = -313
	encExtendedMouse       = -316
	encVMwareCursor        = 0x574d5664
	encExtendedClipboard   = -0x3f5e1a32

	encQuality0, encQuality9         = -32, -23
	encCompression0, encCompression9 = -256, -247
)

// Limits on what either side may have the server hold.
const (
	// maxPixels is a screen of 6K; the picture of a larger one is refused.
	maxPixels = 24 << 20
	// maxCursor is the longest side of a pointer.
	maxCursor = 1024
	// MaxClipboard bounds one text in the clipboard, packed or not.
	MaxClipboard = 1 << 20
	maxName      = 4 << 10
	maxReason    = 1 << 10
	maxFence     = 64
	maxScreens   = 16
	maxEncodings = 64
)

// pixelFormat is the only one that is spoken: 32 bits, of them 8 each for
// red, green and blue, as noVNC asks for.
var pixelFormat = [16]byte{32, 24, 0, 1, 0, 255, 0, 255, 0, 255, 0, 8, 16}

const bytesPerPixel = 4

// Error is what one side did that ends the session. Its text is for the user.
type Error struct{ msg string }

func (e *Error) Error() string { return e.msg }

func broken(format string, v ...any) error { return &Error{fmt.Sprintf(format, v...)} }

// ErrRefused says that the desktop did not let the user in. It told the
// browser why.
var ErrRefused = errors.New("the desktop refused the sign-in")

// offered says whether a desktop may be asked for enc.
func offered(enc int32, clipboard bool) bool {
	switch enc {
	case encRaw, encCopyRect, encTight, encZRLE,
		encDesktopSize, encLastRect, encCursor, encQEMUKey, encQEMULed, encDesktopName,
		encExtendedDesktopSize, encFence, encContinuousUpdates, encExtendedMouse, encVMwareCursor:
		return true
	case encExtendedClipboard:
		return clipboard
	}
	return enc >= encQuality0 && enc <= encQuality9 || enc >= encCompression0 && enc <= encCompression9
}
