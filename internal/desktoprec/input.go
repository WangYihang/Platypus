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

// Who an event is from: who opened the desktop, or a guest of theirs.
const (
	byOwner = iota
	byGuest
)

// The kinds of an event, a line [ms, who, kind, ...].
const (
	inputBegin   = "begin"   // the user name of the guest who may act from now on
	inputEnd     = "end"     // that is over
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
	lost    bool    // events could not be written
	hands   [2]hand // by who
}

// hand is somebody's pointer.
type hand struct {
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
	return &input{parts: p, hands: [2]hand{{moved: -moveEvery}, {moved: -moveEvery}}}, nil
}

// event writes one line, after the move that came before it.
func (i *input) event(ms int64, who int, kind string, v ...any) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.rest()
	i.line(ms, who, kind, v...)
}

func (i *input) line(ms int64, who int, kind string, v ...any) {
	b, err := json.Marshal(append([]any{ms, who, kind}, v...))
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

// rest writes where each pointer came to rest, the earlier one first.
func (i *input) rest() {
	order := []int{byOwner, byGuest}
	if i.hands[byGuest].atMS < i.hands[byOwner].atMS {
		order = []int{byGuest, byOwner}
	}
	for _, who := range order {
		h := &i.hands[who]
		if h.atMS == 0 {
			continue
		}
		ms := h.atMS
		h.atMS, h.moved = 0, ms
		i.line(ms, who, inputMove, h.at[0], h.at[1])
	}
}

func (i *input) key(ms int64, who int, down bool, keysym, scancode uint32, text string) {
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
	i.event(ms, who, kind, v...)
}

// pointer keeps every change of the buttons, and ten moves a second.
func (i *input) pointer(ms int64, who, x, y, buttons int) {
	i.mu.Lock()
	h := &i.hands[who]
	changed := buttons != h.buttons
	h.buttons = buttons
	if !changed {
		defer i.mu.Unlock()
		h.at, h.atMS = [2]int{x, y}, max(ms, 1)
		if ms-h.moved >= moveEvery {
			i.rest()
		}
		return
	}
	i.mu.Unlock()
	i.event(ms, who, inputButtons, x, y, buttons)
}

func (i *input) paste(ms int64, who int, text []byte) {
	if len(text) <= maxPaste && utf8.Valid(text) {
		i.event(ms, who, inputPaste, string(text))
		return
	}
	sum := sha256.Sum256(text)
	i.event(ms, who, inputPaste, map[string]any{"bytes": len(text), "sha256": hex.EncodeToString(sum[:])})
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

// PointerOnly leaves only the pointers with their buttons in a file of input, and
// whose they are. What it does not understand is left out.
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
	return kind == inputMove || kind == inputButtons || kind == inputBegin || kind == inputEnd
}
