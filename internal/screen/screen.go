// Package screen keeps what a terminal shows, so that a browser that comes
// back can draw it (docs/design/terminal-stays.md).
package screen

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf8"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/parser"
)

// maxAbove bounds the lines that scrolled out of the screen, in bytes.
const maxAbove = 256 << 10

// maxBegun is longer than a sequence that is not a picture.
const maxBegun = 4 << 10

// kept are the modes that a browser has to be told: those that decide what its
// keys, its mouse and what is pasted send. All are off in a new one.
var kept = []int{1, 9, 45, 66, 1000, 1002, 1003, 1004, 1005, 1006, 1015, 1016, 2004}

// Screen is one terminal. It is not safe for use by several at a time.
type Screen struct {
	vt         *cvt.Emulator
	cols, rows int
	// above are the lines that scrolled out, each with its line end: as bytes
	// they take a fraction of the memory of cells.
	above []byte
	// under draws the screen of the shell while a program has the other one.
	under       string
	top, bottom int // of what scrolls, from 1; 0 for all
	pen         uv.Style
	modes       map[int]bool
	// begun is a sequence or character of which the rest is still to come.
	begun []byte
}

// New is an empty terminal. answer takes what it says to a program that asks,
// such as for the place of the cursor; nil drops it.
func New(cols, rows int, answer func([]byte)) *Screen {
	s := &Screen{vt: cvt.NewEmulator(cols, rows), cols: cols, rows: rows, modes: map[int]bool{}}
	go s.answers(answer)
	s.vt.Scrollback().SetSink(s.scrolledOut)
	mode := func(on bool) func(ansi.Mode) {
		return func(m ansi.Mode) {
			if dec, ok := m.(ansi.DECMode); ok {
				s.modes[int(dec)] = on
			}
		}
	}
	s.vt.SetCallbacks(cvt.Callbacks{
		EnableMode: mode(true), DisableMode: mode(false),
		AltScreen: func(bool) { s.top, s.bottom = 0, 0 },
	})
	s.listen()
	return s
}

// answers reads what the emulator says, which waits for that.
func (s *Screen) answers(answer func([]byte)) {
	buf := make([]byte, 256)
	for {
		n, err := s.vt.Read(buf)
		if n > 0 && answer != nil {
			answer(bytes.Clone(buf[:n]))
		}
		if err != nil {
			return
		}
	}
}

// listen notes what the emulator does not tell. Each handler comes before the
// emulator's own, to which false leaves the work.
func (s *Screen) listen() {
	s.vt.RegisterCsiHandler(ansi.Command('?', 0, 'h'), func(p ansi.Params) bool {
		for i := range p {
			if n, _, _ := p.Param(i, 0); !s.vt.IsAltScreen() && (n == 47 || n == 1047 || n == 1049) {
				s.under = s.lines() + s.cursor()
			}
		}
		return false
	})
	s.vt.RegisterCsiHandler('J', func(p ansi.Params) bool {
		if n, _, _ := p.Param(0, 0); n == 3 {
			s.above = nil
		}
		return false
	})
	s.vt.RegisterCsiHandler('r', func(p ansi.Params) bool {
		s.top, _, _ = p.Param(0, 1)
		s.bottom, _, _ = p.Param(1, s.rows)
		return false
	})
	s.vt.RegisterCsiHandler('m', func(p ansi.Params) bool {
		uv.ReadStyle(p, &s.pen)
		return false
	})
}

func (s *Screen) scrolledOut(l uv.Line) {
	s.above = append(append(s.above, l.Render()...), '\r', '\n')
	if len(s.above) > maxAbove*5/4 { // so that it is not moved for each line
		cut := s.above[len(s.above)-maxAbove:]
		s.above = append(s.above[:0], cut[bytes.IndexByte(cut, '\n')+1:]...)
	}
}

// Write takes output of the shell.
func (s *Screen) Write(p []byte) (int, error) {
	s.begun = unfinished(append(s.begun, p...))
	return s.vt.Write(p)
}

// unfinished is what p ends with that says nothing without its rest.
func unfinished(p []byte) []byte {
	if i := bytes.LastIndexByte(p, ansi.ESC); i >= 0 && len(p)-i < maxBegun {
		var seq ansi.Parser
		seq.SetDataSize(maxBegun)
		seq.SetParamsSize(parser.MaxParamsSize)
		for _, b := range p[i:] {
			seq.Advance(b)
		}
		if seq.State() != parser.GroundState && seq.State() != parser.Utf8State {
			return bytes.Clone(p[i:])
		}
	}
	for i := len(p) - 1; i >= max(0, len(p)-utf8.UTFMax); i-- {
		if utf8.RuneStart(p[i]) {
			if utf8.FullRune(p[i:]) {
				break
			}
			return bytes.Clone(p[i:])
		}
	}
	return nil
}

// Resize follows the window. Lines wrap again, as in xterm.
func (s *Screen) Resize(cols, rows int) {
	if s.vt.IsAltScreen() {
		under := New(s.cols, s.rows, nil)
		_, _ = under.Write([]byte(s.under))
		under.Resize(cols, rows)
		s.above, s.under = append(s.above, under.above...), under.lines()+under.cursor()
		_ = under.Close()
	}
	s.vt.Resize(cols, rows)
	s.cols, s.rows, s.top, s.bottom = cols, rows, 0, 0
}

func (s *Screen) lines() string {
	var b strings.Builder
	line := make(uv.Line, s.cols)
	for y := range s.rows {
		for x := range line {
			line[x] = uv.EmptyCell
			if c := s.vt.CellAt(x, y); c != nil {
				line[x] = *c
			}
		}
		n := s.cols
		for n > 0 && line[n-1].Equal(&uv.EmptyCell) {
			n-- // or it would wrap in a smaller window
		}
		if n > 0 {
			fmt.Fprintf(&b, "\x1b[%dH%s", y+1, line[:n].Render())
		}
	}
	return b.String()
}

func (s *Screen) cursor() string {
	at := s.vt.CursorPosition()
	return fmt.Sprintf("\x1b[%d;%dH", at.Y+1, at.X+1)
}

// Draw is what an xterm of the same size has to be given to show the same and
// to go on from there. above adds the lines that scrolled out.
func (s *Screen) Draw(above bool) []byte {
	var b bytes.Buffer
	b.WriteString("\x1bc")
	if above && len(s.above) > 0 {
		b.Write(s.above)
		b.WriteString(strings.Repeat("\n", s.rows-1)) // they leave the screen too
	}
	if s.vt.IsAltScreen() {
		b.WriteString(s.under + "\x1b[?1049h")
	}
	b.WriteString(s.lines())
	if s.bottom > 0 {
		fmt.Fprintf(&b, "\x1b[%d;%dr", s.top, s.bottom)
	}
	for _, m := range kept {
		if s.modes[m] {
			fmt.Fprintf(&b, "\x1b[?%dh", m)
		}
	}
	if wraps, known := s.modes[7]; known && !wraps {
		b.WriteString("\x1b[?7l")
	}
	b.WriteString(s.cursor())
	if !s.pen.IsZero() {
		b.WriteString(s.pen.String())
	}
	if s.vt.CursorHidden() {
		b.WriteString("\x1b[?25l")
	}
	b.Write(s.begun)
	return b.Bytes()
}

// Close ends it.
func (s *Screen) Close() error { return s.vt.Close() }
