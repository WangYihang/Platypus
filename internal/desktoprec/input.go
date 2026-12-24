package desktoprec

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"sync"
	"unicode/utf8"
)

// The kinds of an event, a line [ms, who, kind, ...]. who is 0, the user who
// opened the desktop: a shared one would have more.
const (
	inputDown    = "down"    // keysym, and the text of the key if it is known
	inputUp      = "up"      // keysym
	inputMove    = "move"    // x, y
	inputButtons = "buttons" // x, y, and the buttons that are down, as bits
	inputPaste   = "paste"   // the text, or {bytes, sha256} of a long one
)

const (
	moveEvery = 100 // ms
	maxPaste  = 64 << 10
	maxInput  = 256 << 20
	// maxLine is more than a line has: a control character takes 6 bytes.
	maxLine = 7 * maxPaste
)

// input writes the file of the input.
type input struct {
	mu      sync.Mutex
	f       *os.File
	w       *bufio.Writer
	size    int64
	buttons int
	moved   int64 // when a move was written last
	// at, atMS: the move after that, which is written if it stays the last.
	at   [2]int
	atMS int64
}

func createInput(path string) (*input, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // G304: <spool>/<random id>.input
	if err != nil {
		return nil, err
	}
	return &input{f: f, w: bufio.NewWriter(f), moved: -moveEvery}, nil
}

// event writes one line, after the move that came before it.
func (i *input) event(ms int64, kind string, v ...any) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if err := i.rest(); err != nil {
		return err
	}
	return i.line(ms, kind, v...)
}

func (i *input) line(ms int64, kind string, v ...any) error {
	b, err := json.Marshal(append([]any{ms, 0, kind}, v...))
	if err != nil {
		return err
	}
	if i.size += int64(len(b)) + 1; i.size > maxInput {
		return ErrFull
	}
	_, err = i.w.Write(append(b, '\n'))
	return err
}

// rest writes where the pointer came to rest.
func (i *input) rest() error {
	if i.atMS == 0 {
		return nil
	}
	ms := i.atMS
	i.atMS, i.moved = 0, ms
	return i.line(ms, inputMove, i.at[0], i.at[1])
}

func (i *input) key(ms int64, down bool, keysym uint32, text string) error {
	switch {
	case !down:
		return i.event(ms, inputUp, keysym)
	case text == "":
		return i.event(ms, inputDown, keysym)
	}
	return i.event(ms, inputDown, keysym, text)
}

// pointer keeps every change of the buttons, and ten moves a second.
func (i *input) pointer(ms int64, x, y, buttons int) error {
	i.mu.Lock()
	changed := buttons != i.buttons
	i.buttons = buttons
	if !changed {
		defer i.mu.Unlock()
		i.at, i.atMS = [2]int{x, y}, max(ms, 1)
		if ms-i.moved < moveEvery {
			return nil
		}
		return i.rest()
	}
	i.mu.Unlock()
	return i.event(ms, inputButtons, x, y, buttons)
}

func (i *input) paste(ms int64, text []byte) error {
	if len(text) <= maxPaste && utf8.Valid(text) {
		return i.event(ms, inputPaste, string(text))
	}
	sum := sha256.Sum256(text)
	return i.event(ms, inputPaste, map[string]any{"bytes": len(text), "sha256": hex.EncodeToString(sum[:])})
}

// flush writes to the disk what is there.
func (i *input) flush() error {
	i.mu.Lock()
	defer i.mu.Unlock()
	return errors.Join(i.rest(), i.w.Flush())
}

func (i *input) close() error { return errors.Join(i.flush(), i.f.Close()) }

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
