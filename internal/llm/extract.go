package llm

import (
	"bufio"
	"encoding/json"
	"io"
	"strings"
)

// MaxExtractBytes caps the prompt size to keep input-token cost
// bounded and fit comfortably in any model's context. Tail-trim
// (see ExtractFromCast) keeps the LAST 50 KB because the
// operator's intent is usually clearest near the end of the
// session — final commands + final outputs.
const MaxExtractBytes = 50 * 1024

// tailKeep is the size of the bounded tail buffer ExtractFromCast
// maintains while streaming: about 2× the output cap. Keeping 2× the
// final cap means the last MaxExtractBytes bytes are always identical
// to stripping the whole recording and taking its tail, while memory
// stays O(MaxExtractBytes) instead of O(recording size). See
// ExtractFromCast.
const tailKeep = 2 * MaxExtractBytes

// tailTrimAt is the high-water mark at which the tail buffer is shifted
// back down to tailKeep. The slack (one MaxExtractBytes between shifts)
// amortises the shift to O(1) per byte while capping the buffer's live
// size at tailTrimAt.
const tailTrimAt = 3 * MaxExtractBytes

// ExtractFromCast reads an asciinema v2 .cast file and returns the
// human-readable terminal text suitable for an LLM prompt:
//
//   - drops the JSON header and resize ("r") events
//   - decodes "o" output events into their raw bytes
//   - strips ANSI / DEC private-mode escape sequences
//   - tail-trims to MaxExtractBytes
//
// Memory is bounded: the cast is streamed a line at a time, output is
// stripped of ANSI incrementally (escape sequences split across events
// are carried over), and only a bounded tail (about 2× the cap) of the
// cleaned text is retained. The result is byte-for-byte identical to
// concatenating every output event, stripping ANSI over the whole
// string, and keeping the last MaxExtractBytes.
//
// Errors propagate from the reader; a malformed event line is
// skipped silently (matches asciinema-player's tolerant parser).
func ExtractFromCast(r io.Reader) (string, error) {
	tb := &tailBuf{keep: tailKeep, trimAt: tailTrimAt}
	stripper := ansiStripper{sink: tb}

	scanner := bufio.NewScanner(r)
	// Cast lines can be long-ish — bash prompts with PROMPT_COMMAND
	// hit ~1 KB easily. Bump the buffer to the same cap as the
	// extract output so we never short-read.
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	first := true
	for scanner.Scan() {
		line := scanner.Bytes()
		if first {
			// Header line (JSON object). Skip.
			first = false
			continue
		}
		if len(line) == 0 || line[0] != '[' {
			continue
		}
		var ev []json.RawMessage
		if err := json.Unmarshal(line, &ev); err != nil || len(ev) < 3 {
			continue
		}
		var kind string
		if err := json.Unmarshal(ev[1], &kind); err != nil {
			continue
		}
		if kind != "o" {
			// Skip resize / input / marker events.
			continue
		}
		var payload string
		if err := json.Unmarshal(ev[2], &payload); err != nil {
			continue
		}
		stripper.feed(payload)
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}

	data := tb.data
	if len(data) > MaxExtractBytes {
		data = data[len(data)-MaxExtractBytes:]
	}
	return string(data), nil
}

// tailBuf keeps only the most recent bytes written to it. It never
// grows past trimAt: once it does, the oldest bytes are dropped in
// place so that the last keep bytes remain. Because the buffer always
// holds a suffix of the full cleaned stream (and keep >= MaxExtractBytes
// once the stream is large enough), taking its last MaxExtractBytes
// yields the same bytes as trimming the full stream.
type tailBuf struct {
	data   []byte
	keep   int
	trimAt int
}

func (t *tailBuf) writeByte(c byte) {
	t.data = append(t.data, c)
	if len(t.data) > t.trimAt {
		n := copy(t.data, t.data[len(t.data)-t.keep:])
		t.data = t.data[:n]
	}
}

func (t *tailBuf) deleteLast() {
	if len(t.data) > 0 {
		t.data = t.data[:len(t.data)-1]
	}
}

// ansiSink receives the cleaned bytes an ansiStripper emits. deleteLast
// drops the most recently emitted byte (for backspace handling).
type ansiSink interface {
	writeByte(byte)
	deleteLast()
}

// ANSI stripper states. Kept across feed() calls so an escape sequence
// split across two output events is handled correctly.
const (
	stNormal = iota
	stEsc    // last byte was ESC (0x1b)
	stCSI    // inside a CSI sequence (ESC [ ...), awaiting final byte
	stOSC    // inside an OSC sequence (ESC ] ...), awaiting BEL or ST
	stOSCEsc // inside OSC and saw ESC, awaiting '\' to complete ST
)

// ansiStripper removes the escape sequences a normal bash session
// emits (CSI colours, cursor moves, mode toggles) one byte at a time,
// writing the surviving text to its sink. It is the incremental form
// of the old whole-string stripANSI and produces identical output. It
// handles:
//
//   - CSI (ESC [ ... letter), including DEC private-mode (ESC [ ? ...)
//   - OSC (ESC ] ... ESC \ or BEL)
//   - single-char ESC sequences (ESC = / ESC > etc.)
//
// It also drops \r so the LLM sees clean line breaks, and applies \b
// by removing the previously emitted byte.
type ansiStripper struct {
	state int
	sink  ansiSink
}

func (a *ansiStripper) feed(p string) {
	for i := 0; i < len(p); i++ {
		a.step(p[i])
	}
}

// step advances the state machine by one byte. Each state has its own
// handler so no single function grows past the complexity limit.
func (a *ansiStripper) step(c byte) {
	switch a.state {
	case stEsc:
		a.stepEsc(c)
	case stCSI:
		// Skip until a final byte (0x40-0x7e). Intermediate bytes,
		// including the DEC private '?', are consumed silently.
		if isCSIFinal(c) {
			a.state = stNormal
		}
	case stOSC:
		a.stepOSC(c)
	case stOSCEsc:
		a.stepOSCEsc(c)
	default: // stNormal
		a.stepNormal(c)
	}
}

func (a *ansiStripper) stepNormal(c byte) {
	switch c {
	case 0x1b: // ESC
		a.state = stEsc
	case '\r':
		// drop
	case '\b':
		// Backspace: drop the previously emitted char. Keeps
		// `cd /usr/local/bin` clean from interactive line editing.
		a.sink.deleteLast()
	default:
		a.sink.writeByte(c)
	}
}

func (a *ansiStripper) stepEsc(c byte) {
	switch c {
	case '[':
		a.state = stCSI
	case ']':
		a.state = stOSC
	default:
		// Single-char sequence (ESC = / ESC > / ESC 7 / ESC 8 / ...).
		a.state = stNormal
	}
}

func (a *ansiStripper) stepOSC(c byte) {
	switch c {
	case 0x07: // BEL terminates OSC
		a.state = stNormal
	case 0x1b: // maybe the start of ST (ESC \)
		a.state = stOSCEsc
	}
}

func (a *ansiStripper) stepOSCEsc(c byte) {
	if c == '\\' {
		// ST (ESC \) terminates OSC.
		a.state = stNormal
		return
	}
	// The ESC was a stray byte inside the OSC; re-examine c as a plain
	// OSC byte (BEL ends it, another ESC may start ST).
	a.state = stOSC
	a.stepOSC(c)
}

// builderSink collects cleaned bytes into a strings.Builder; used by
// stripANSI for whole-string stripping.
type builderSink struct {
	b strings.Builder
}

func (s *builderSink) writeByte(c byte) { _ = s.b.WriteByte(c) }

func (s *builderSink) deleteLast() {
	cur := s.b.String()
	if len(cur) > 0 {
		s.b.Reset()
		s.b.WriteString(cur[:len(cur)-1])
	}
}

// stripANSI removes escape sequences from a complete string. It is the
// whole-string form of ansiStripper and shares its state machine, so
// it stays in lock-step with the streaming path used by
// ExtractFromCast.
func stripANSI(s string) string {
	var sink builderSink
	sink.b.Grow(len(s))
	stripper := ansiStripper{sink: &sink}
	stripper.feed(s)
	return sink.b.String()
}

func isCSIFinal(b byte) bool {
	return b >= 0x40 && b <= 0x7e
}
