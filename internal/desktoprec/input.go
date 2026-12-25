package desktoprec

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"sync"
	"unicode/utf8"
)

// The kinds of an event, a line [ms, who, kind, ...]. who is 0, the user who
// opened the desktop: a shared one would have more.
const (
	inputDown    = "down"    // keysym, the text of the key or "", and the scancode if there is one
	inputUp      = "up"      // keysym, and the scancode if there is one
	inputMove    = "move"    // x, y
	inputButtons = "buttons" // x, y, and the buttons that are down, as bits
	inputPaste   = "paste"   // the text, or {bytes, sha256} of a long one
)

const (
	moveEvery = 100 // ms
	maxPaste  = 64 << 10
	// inputBuffer waits in memory, and more only while nothing can be written.
	inputBuffer = 4 << 10
	maxWaiting  = 1 << 20
	// maxLine is more than a line has: a control character takes 6 bytes.
	maxLine = 7 * maxPaste
)

// input writes the file of the input.
type input struct {
	mu      sync.Mutex
	parts   *parts
	waiting []byte
	lost    bool // events could not be written
	buttons int
	moved   int64 // when a move was written last
	// at, atMS: the move after that, which is written if it stays the last.
	at   [2]int
	atMS int64
}

func createInput(dir string, done func(string)) (*input, error) {
	p, err := createParts(dir, InputEnding, done)
	if err != nil {
		return nil, err
	}
	return &input{parts: p, moved: -moveEvery}, nil
}

// event writes one line, after the move that came before it.
func (i *input) event(ms int64, kind string, v ...any) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.rest()
	i.line(ms, kind, v...)
}

func (i *input) line(ms int64, kind string, v ...any) {
	b, err := json.Marshal(append([]any{ms, 0, kind}, v...))
	if err != nil {
		i.lost = true
		return
	}
	i.waiting = append(append(i.waiting, b...), '\n')
	if len(i.waiting) >= inputBuffer {
		i.write()
	}
}

// write writes what waits. If that fails it waits on, up to a limit.
func (i *input) write() {
	if len(i.waiting) == 0 {
		return
	}
	if i.parts.write(i.waiting, false) == nil {
		i.waiting = i.waiting[:0]
		if i.parts.end >= inputPart {
			i.parts.next()
		}
	} else if len(i.waiting) > maxWaiting {
		i.waiting, i.lost = nil, true
	}
}

// rest writes where the pointer came to rest.
func (i *input) rest() {
	if i.atMS == 0 {
		return
	}
	ms := i.atMS
	i.atMS, i.moved = 0, ms
	i.line(ms, inputMove, i.at[0], i.at[1])
}

func (i *input) key(ms int64, down bool, keysym, scancode uint32, text string) {
	kind, v := inputUp, []any{keysym}
	if down {
		kind = inputDown
		if text != "" || scancode != 0 {
			v = append(v, text)
		}
	}
	if scancode != 0 {
		v = append(v, scancode)
	}
	i.event(ms, kind, v...)
}

// pointer keeps every change of the buttons, and ten moves a second.
func (i *input) pointer(ms int64, x, y, buttons int) {
	i.mu.Lock()
	changed := buttons != i.buttons
	i.buttons = buttons
	if !changed {
		defer i.mu.Unlock()
		i.at, i.atMS = [2]int{x, y}, max(ms, 1)
		if ms-i.moved >= moveEvery {
			i.rest()
		}
		return
	}
	i.mu.Unlock()
	i.event(ms, inputButtons, x, y, buttons)
}

func (i *input) paste(ms int64, text []byte) {
	if len(text) <= maxPaste && utf8.Valid(text) {
		i.event(ms, inputPaste, string(text))
		return
	}
	sum := sha256.Sum256(text)
	i.event(ms, inputPaste, map[string]any{"bytes": len(text), "sha256": hex.EncodeToString(sum[:])})
}

// flush writes to the disk what is there.
func (i *input) flush() {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.rest()
	i.write()
}

func (i *input) close() {
	i.flush()
	i.mu.Lock()
	defer i.mu.Unlock()
	i.lost = i.lost || len(i.waiting) > 0
	i.parts.close()
}

// pointerOnly reads an input file for who may not read what was typed.
type pointerOnly struct {
	io.Closer
	lines *bufio.Scanner
	rest  []byte
}

// PointerOnly leaves only the pointer and its buttons in a file of input. What
// it does not understand is left out.
func PointerOnly(file io.ReadCloser) io.ReadCloser {
	lines := bufio.NewScanner(file)
	lines.Buffer(nil, maxLine)
	return &pointerOnly{Closer: file, lines: lines}
}

func (p *pointerOnly) Read(b []byte) (int, error) {
	for len(p.rest) == 0 {
		if !p.lines.Scan() {
			if err := p.lines.Err(); err != nil {
				return 0, err
			}
			return 0, io.EOF
		}
		if isPointer(p.lines.Bytes()) {
			p.rest = append(bytes.Clone(p.lines.Bytes()), '\n')
		}
	}
	n := copy(b, p.rest)
	p.rest = p.rest[n:]
	return n, nil
}

func isPointer(line []byte) bool {
	var event []json.RawMessage
	if json.Unmarshal(line, &event) != nil || len(event) < 3 {
		return false
	}
	var kind string
	if json.Unmarshal(event[2], &kind) != nil {
		return false
	}
	return kind == inputMove || kind == inputButtons
}
