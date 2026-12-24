// Lab of docs/design/remote-desktop.md: reads what a browser sent to a desktop
// and writes its keys, clicks and pointer as lines of JSON.
//
//	input vnc|rdp UP.tap OUT.jsonl [SEARCH]
//
// Everything else is left out: sign-in, clipboard, requests for pictures.
package main

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

type event struct {
	ms   int
	text string // of a key that is pressed, if known
}

var (
	out     bytes.Buffer
	typed   []event
	count   = map[string]int{}
	buttons int
	moved   = -1000
	last    [2]int
	pending bool
)

func write(ms int, kind string, v ...any) {
	count[kind]++
	b, _ := json.Marshal(append([]any{ms, 0, kind}, v...)) // 0: who, for shared desktops
	out.Write(append(b, '\n'))
}

func key(ms int, down bool, id, text string) {
	if !down {
		write(ms, "up", id)
		return
	}
	write(ms, "down", id, text)
	if text != "" {
		typed = append(typed, event{ms, text})
	}
}

// pointer keeps at most 10 moves a second, and the exact place of every click.
func pointer(ms, x, y, mask int) {
	count["all pointer messages"]++
	last, pending = [2]int{x, y}, true
	if mask != buttons {
		write(ms, "buttons", x, y, mask)
		buttons, pending = mask, false
	} else if ms >= moved+100 {
		write(ms, "move", x, y)
		moved, pending = ms, false
	}
}

// vnc: a key is a keysym, so its text is known.
func vnc(ms int, b []byte) int {
	need := func(n int) int {
		if len(b) < n {
			return 0
		}
		return n
	}
	n := 0
	switch b[0] {
	case 0:
		return need(20)
	case 2:
		if len(b) >= 4 {
			n = need(4 + 4*int(binary.BigEndian.Uint16(b[2:])))
		}
		return n
	case 3, 150:
		return need(10)
	case 4, 255:
		size, at := 8, 4
		if b[0] == 255 {
			size = 12
		}
		if need(size) == 0 {
			return 0
		}
		sym := binary.BigEndian.Uint32(b[at:])
		down := b[1] != 0
		if b[0] == 255 {
			down = binary.BigEndian.Uint16(b[2:]) != 0
		}
		text := ""
		if sym >= 0x20 && sym < 0x100 {
			text = string(rune(sym))
		} else if sym>>24 == 1 {
			text = string(rune(sym & 0xffffff))
		} else if sym == 0xff0d {
			text = "\n"
		}
		key(ms, down, fmt.Sprintf("%#x", sym), text)
		return size
	case 5:
		n = 6
		if len(b) > 1 && b[1]&0x80 != 0 {
			n = 7
		}
		if need(n) > 0 {
			mask := int(b[1] & 0x7f)
			if n == 7 {
				mask |= int(b[6]) << 7
			}
			pointer(ms, int(binary.BigEndian.Uint16(b[2:])), int(binary.BigEndian.Uint16(b[4:])), mask)
		}
		return need(n)
	case 6:
		if len(b) >= 8 {
			size := int(int32(binary.BigEndian.Uint32(b[4:])))
			if n = need(8 + max(size, -size)); n > 0 {
				count["clipboards left out"]++
			}
		}
		return n
	case 248:
		if len(b) >= 9 {
			n = need(9 + int(b[8]))
		}
		return n
	case 251:
		if len(b) >= 8 {
			n = need(8 + 16*int(b[6]))
		}
		return n
	}
	panic(fmt.Sprintf("unknown message %d", b[0]))
}

// The places of the letters on a US keyboard: only a guess at the text.
var us = map[byte]string{0x1c: "\n", 0x39: " "}
var shifted = map[byte]string{0x39: " "}
var shift bool

func init() {
	for first, row := range map[byte][2]string{2: {"1234567890-=", "!@#$%^&*()_+"}, 0x10: {"qwertyuiop[]", "QWERTYUIOP{}"},
		0x1e: {"asdfghjkl;'`", `ASDFGHJKL:"~`}, 0x2b: {`\zxcvbnm,./`, "|ZXCVBNM<>?"}} {
		for i := range row[0] {
			us[first+byte(i)], shifted[first+byte(i)] = row[0][i:i+1], row[1][i:i+1]
		}
	}
}

// rdp reads fast-path input only. The sign-in and the clipboard are on the slow path.
func rdp(ms int, b []byte) int {
	if len(b) < 4 {
		return 0
	}
	switch b[0] {
	case 3:
		n := int(binary.BigEndian.Uint16(b[2:]))
		if len(b) < n {
			return 0
		}
		return n
	case 0x30: // the first message to the server, and NLA
		n, k := int(b[1]), 0
		if n&0x80 != 0 {
			k = n & 0x7f
			n = 0
			for _, c := range b[2 : 2+k] {
				n = n<<8 | int(c)
			}
		}
		if len(b) < 2+k+n {
			return 0
		}
		return 2 + k + n
	}
	n, h := int(b[1]), 2
	if n&0x80 != 0 {
		n, h = (n&0x7f)<<8|int(b[2]), 3
	}
	if len(b) < n {
		return 0
	}
	events := int(b[0] >> 2 & 15)
	p := b[h:n]
	if events == 0 {
		events, p = int(p[0]), p[1:]
	}
	for ; events > 0; events-- {
		code, flags := p[0]>>5, p[0]&31
		p = p[1:]
		switch code {
		case 0:
			down, text := flags&1 == 0, us[p[0]]
			if p[0] == 0x2a || p[0] == 0x36 {
				shift = down
			}
			if shift {
				text = shifted[p[0]]
			}
			key(ms, down, fmt.Sprintf("scan %#x", p[0]), text)
			p = p[1:]
		case 1, 2:
			f, x, y := binary.LittleEndian.Uint16(p), int(binary.LittleEndian.Uint16(p[2:])), int(binary.LittleEndian.Uint16(p[4:]))
			mask := buttons
			if code == 1 {
				for i, bit := range []uint16{0x1000, 0x4000, 0x2000} {
					if f&bit != 0 {
						mask &^= 1 << i
						if f&0x8000 != 0 {
							mask |= 1 << i
						}
					}
				}
				if f&0x600 != 0 {
					write(ms, "wheel", x, y, f&0x1ff)
				}
			}
			pointer(ms, x, y, mask)
			p = p[6:]
		case 3:
		case 4:
			key(ms, flags&1 == 0, "unicode", string(rune(binary.LittleEndian.Uint16(p))))
			p = p[2:]
		case 6:
			p = p[4:]
		default:
			panic(fmt.Sprintf("unknown event %d", code))
		}
	}
	return n
}

func main() {
	raw, err := os.ReadFile(os.Args[2])
	if err != nil {
		panic(err)
	}
	read := map[string]func(int, []byte) int{"vnc": vnc, "rdp": rdp}[os.Args[1]]
	var all []byte
	skip := 0
	if os.Args[1] == "vnc" {
		skip = 12 + 1 + 16 + 1 // version, type, answer, shared
	}
	ms := 0
	for p := raw; len(p) >= 8; {
		n := int(binary.LittleEndian.Uint32(p[4:]))
		ms = int(binary.LittleEndian.Uint32(p))
		b := p[8 : 8+n]
		p = p[8+n:]
		if string(b) == "KEY" { // the tap's own mark
			continue
		}
		all = append(all, b...)
		cut := min(skip, len(all))
		all, skip = all[cut:], skip-cut
		for len(all) > 0 {
			n := read(ms, all)
			if n == 0 {
				break
			}
			all = all[n:]
		}
	}
	if pending {
		write(ms, "move", last[0], last[1])
	}
	_ = os.WriteFile(os.Args[3], out.Bytes(), 0o600)
	var z bytes.Buffer
	g := gzip.NewWriter(&z)
	_, _ = g.Write(out.Bytes())
	_ = g.Close()
	var text strings.Builder
	var at []int
	for _, e := range typed {
		for range len(e.text) {
			at = append(at, e.ms)
		}
		text.WriteString(e.text)
	}
	fmt.Printf("%d ms: %v; %d bytes, %d packed; not understood at the end: %d\ntyped: %q\n", ms, count, out.Len(), z.Len(), len(all), text.String())
	if len(os.Args) > 4 {
		for from := 0; ; {
			i := strings.Index(text.String()[from:], os.Args[4])
			if i < 0 {
				break
			}
			fmt.Printf("%q at %d ms\n", os.Args[4], at[from+i])
			from += i + 1
		}
	}
}
