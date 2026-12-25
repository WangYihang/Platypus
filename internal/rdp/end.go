package rdp

import (
	"encoding/binary"
	"fmt"
)

// End is a desktop that Windows ended, which is no failure.
type End struct {
	// Why is one of ends, the number that Windows gave, or "" without one.
	Why string
}

func (e *End) Error() string { return "the desktop ended: " + e.Why }

// ends are the numbers of Windows ([MS-RDPBCGR] 2.2.5.1.1) that the page has a
// sentence for. The last one is Microsoft's, but not in that list.
var ends = map[uint32]string{
	0x01: "disconnected_by_admin", 0x02: "signed_out_by_admin",
	0x03: "idle", 0x04: "time_over", 0x05: "taken_over",
	0x0b: "disconnected", 0x0c: "signed_out",
	0x19: "shutdown", 0x1a: "restart", 0x1c: "screen_locked",
}

// noRight is the number for an account that may not use Remote Desktop: Windows
// says so only after the sign-in.
const noRight = 0x09

// readEnd reads why Windows is about to end the desktop. 0 is no reason.
func readEnd(p []byte) error {
	if len(p) < 4 {
		return errShort
	}
	switch code := binary.LittleEndian.Uint32(p); {
	case code == 0:
		return nil
	case code == noRight:
		return &Refusal{RefusedNotAllowed}
	case ends[code] != "":
		return &End{ends[code]}
	default:
		return &End{fmt.Sprintf("0x%x", code)}
	}
}
