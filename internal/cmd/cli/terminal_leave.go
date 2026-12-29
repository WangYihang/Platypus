package cli

import (
	"bytes"
	"errors"
	"io"
	"os"
	"regexp"
	"strings"
	"time"
)

// Leaving a terminal that goes on: the key for it, and the window of the user
// after it.

var errLeft = errors.New("you left the terminal")

// leaveKey is Ctrl+], and leaveKeyNew the same from a terminal in which a
// program asked for the newer form of keys.
const (
	leaveKey    = 0x1d
	leaveKeyNew = "\x1b[93;5u"
	leaveWithin = time.Second // for all three
)

// leaving reads what the user types. It passes everything on at once, so that
// Ctrl+] is there for a program, and calls leave when it comes three times in a
// row, without the third.
type leaving struct {
	in    io.Reader
	leave func()

	part    int          // how much of leaveKeyNew came
	pressed [2]time.Time // the last two times
}

func (l *leaving) Read(p []byte) (int, error) {
	n, err := l.in.Read(p)
	if before, third := l.look(p[:n], time.Now()); third {
		l.leave()
		return before, io.EOF
	}
	return n, err
}

// look says whether p has the third press, and what is before it.
func (l *leaving) look(p []byte, now time.Time) (before int, third bool) {
	for i, b := range p {
		length := 1
		switch {
		case b == leaveKey:
		case l.part > 0 && b == leaveKeyNew[l.part]:
			if l.part++; l.part < len(leaveKeyNew) {
				continue
			}
			length = len(leaveKeyNew)
		case b == leaveKeyNew[0] && l.part == 0:
			l.part = 1
			continue
		default:
			l.part, l.pressed = 0, [2]time.Time{}
			continue
		}
		l.part = 0
		if !l.pressed[0].IsZero() && now.Sub(l.pressed[0]) <= leaveWithin {
			return max(0, i+1-length), true
		}
		l.pressed = [2]time.Time{l.pressed[1], now}
	}
	return 0, false
}

// windowOutput writes to the window of the user, and knows which of its two screens is
// shown.
type windowOutput struct {
	to     *os.File
	tail   []byte
	second bool
}

// switches turn the second screen on or off.
var switches = regexp.MustCompile(`\x1b\[\?(?:1049|1047|47)([hl])`)

const longestSwitch = len("\x1b[?1049h")

// clearAll is what the screen of a terminal begins with (AttachTerminal). It
// would delete what the window has scrolled by, in some of them.
var clearAll = []byte("\x1bc")

func (o *windowOutput) Write(p []byte) (int, error) {
	out := p
	if o.tail == nil && bytes.HasPrefix(p, clearAll) {
		_, rows := size(o.to)
		out = append([]byte(strings.Repeat("\r\n", rows)+"\x1b[H\x1b[J"), p[len(clearAll):]...)
	}
	seen := append(o.tail, p...)
	if all := switches.FindAllSubmatch(seen, -1); all != nil {
		o.second = all[len(all)-1][1][0] == 'h'
	}
	o.tail = bytes.Clone(seen[max(0, len(seen)-longestSwitch+1):])
	if _, err := o.to.Write(out); err != nil {
		return 0, err
	}
	return len(p), nil
}

// reset turns off what a program turned on in the window and did not turn off,
// as it still runs.
func (o *windowOutput) reset() {
	text := "\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1004l\x1b[?1006l" + // the mouse, and who has the focus
		"\x1b[?2004l\x1b[?1l\x1b>\x1b[<u\x1b[>4;0m" + // pasting marks, other forms of keys
		"\x1b[0m\x1b[?25h\x1b[?7h\x1b7\x1b[r\x1b8" // colors, the cursor, lines that wrap, a part that scrolls
	if o.second {
		text += "\x1b[?1049l"
	}
	_, _ = o.to.WriteString(text + "\r\n")
}
