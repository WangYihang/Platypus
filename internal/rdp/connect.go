package rdp

import (
	"bytes"

	"github.com/WangYihang/Platypus/internal/rfb"
)

// Blocks in the first message after the sign-in ([MS-RDPBCGR] 2.2.1.3).
const (
	blockCore     = 0xc001
	blockSecurity = 0xc002
	blockChannels = 0xc003
	blockCluster  = 0xc004
	blockMonitor  = 0xc005
)

// blocksMark comes before the blocks, with their length after it.
var blocksMark = []byte("Duca")

// readConnect reads what the browser says of itself: the size that it wants, and
// that it opens no channel for something else, such as the clipboard or drives.
//
// It also gives the computer of the browser the name client, if that is not
// empty: the desktop shows it, and the agent finds the session by it.
func readConnect(raw []byte, client string) (size rfb.Screen, err error) {
	bad := broken("the browser sent a first message that cannot be read")
	body, ok := bytes.CutPrefix(raw[4:], dataHead)
	_, blocks, found := bytes.Cut(body, blocksMark)
	if !ok || len(body) == 0 || body[0] != mcsConnect || !found || len(blocks) < 2 {
		return size, bad
	}
	n := int(blocks[0])
	if blocks = blocks[1:]; n&0x80 != 0 {
		n, blocks = n&0x7f<<8|int(blocks[0]), blocks[1:]
	}
	if n != len(blocks) {
		return size, bad
	}
	for r := (reader{p: blocks}); len(r.p) > 0; {
		kind := r.u16()
		block := reader{p: r.take(r.u16() - 4)}
		if r.short {
			return size, bad
		}
		switch kind {
		case blockCore:
			block.take(4)
			size = rfb.Screen{Width: block.u16(), Height: block.u16()}
			if err := setClientName(&block, client); err != nil {
				return size, err
			}
		case blockChannels:
			if count := block.take(4); !bytes.Equal(count, make([]byte, 4)) {
				return size, broken("the browser asked for more than the picture and the input")
			}
		case blockSecurity, blockCluster, blockMonitor:
		default:
			return size, broken("the browser asked for something that is not supported (%#x)", kind)
		}
	}
	return size, size.Check()
}

// MaxClientName is how many characters the name of a computer may have.
const MaxClientName = 15

// setClientName writes over the name, of 32 bytes in UTF-16 with a zero at the
// end. block is after the size.
func setClientName(block *reader, name string) error {
	if name == "" {
		return nil
	}
	block.take(12) // colours, keyboard and version
	field := block.take(2 * (MaxClientName + 1))
	if block.short {
		return broken("the browser does not say the name of its computer")
	}
	clear(field)
	for i, c := range []byte(name[:min(len(name), MaxClientName)]) {
		field[2*i] = c
	}
	return nil
}
