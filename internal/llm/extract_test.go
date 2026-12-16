package llm

import (
	"encoding/json"
	"io"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
)

func TestExtractFromCast_PlainSession(t *testing.T) {
	cast := `{"version":2,"width":80,"height":24,"timestamp":1700000000}` + "\n" +
		`[0.1, "o", "hello\r\n"]` + "\n" +
		`[0.2, "r", "120x40"]` + "\n" +
		`[0.3, "o", "world\r\n"]` + "\n"
	got, err := ExtractFromCast(strings.NewReader(cast))
	if err != nil {
		t.Fatal(err)
	}
	want := "hello\nworld\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestExtractFromCast_StripsANSI(t *testing.T) {
	// Bash-style coloured prompt + clear-to-EOL.
	cast := `{"version":2,"width":80,"height":24,"timestamp":1}` + "\n" +
		`[0.1, "o", "\u001b[1;32m$ \u001b[0m\u001b[Kls\r\n"]` + "\n"
	got, err := ExtractFromCast(strings.NewReader(cast))
	if err != nil {
		t.Fatal(err)
	}
	want := "$ ls\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestExtractFromCast_TailTrim(t *testing.T) {
	// Build a cast with > MaxExtractBytes of output. Each "o" event
	// emits 1 KB of 'a's; produce 100 of them = 100 KB.
	var b strings.Builder
	b.WriteString(`{"version":2,"width":80,"height":24,"timestamp":1}` + "\n")
	chunk := strings.Repeat("a", 1024)
	for i := 0; i < 100; i++ {
		b.WriteString(`[`)
		b.WriteString("0.001,")
		b.WriteString(` "o", "`)
		b.WriteString(chunk)
		b.WriteString(`"]`)
		b.WriteByte('\n')
	}
	got, err := ExtractFromCast(strings.NewReader(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != MaxExtractBytes {
		t.Errorf("len = %d, want %d (MaxExtractBytes)", len(got), MaxExtractBytes)
	}
	// And it should be the TAIL — last byte should be 'a' from the
	// final chunk, not e.g. a header byte.
	if got[len(got)-1] != 'a' {
		t.Errorf("tail byte = %c, want 'a'", got[len(got)-1])
	}
}

func TestExtractFromCast_SkipsResizeAndInput(t *testing.T) {
	cast := `{"version":2,"width":80,"height":24,"timestamp":1}` + "\n" +
		`[0.1, "i", "ls\n"]` + "\n" +
		`[0.2, "r", "120x40"]` + "\n" +
		`[0.3, "o", "real output\n"]` + "\n"
	got, err := ExtractFromCast(strings.NewReader(cast))
	if err != nil {
		t.Fatal(err)
	}
	if got != "real output\n" {
		t.Errorf("got %q, want %q", got, "real output\n")
	}
}

func TestStripANSI_OSCBeyondCSI(t *testing.T) {
	// OSC 0 (set window title) terminated by BEL.
	in := "before\x1b]0;my title\x07after"
	got := stripANSI(in)
	if got != "beforeafter" {
		t.Errorf("got %q", got)
	}
}

func TestStripANSI_BackspaceClearsPriorChar(t *testing.T) {
	in := "abc\bd"
	got := stripANSI(in)
	if got != "abd" {
		t.Errorf("got %q, want %q", got, "abd")
	}
}

// A single ANSI escape sequence split across two output events must be
// stripped as if the events were concatenated. The old whole-string
// stripper got this for free by joining every event first; the
// streaming stripper must carry its state machine across feed() calls.
func TestExtractFromCast_ANSISplitAcrossEvents(t *testing.T) {
	// "\x1b[1;32m" (set bold green) split after "\x1b[1;" , then the
	// OSC title sequence split across its BEL terminator too.
	cast := `{"version":2,"width":80,"height":24,"timestamp":1}` + "\n" +
		`[0.1, "o", "\u001b[1;"]` + "\n" +
		`[0.2, "o", "32mred"]` + "\n" +
		`[0.3, "o", "\u001b]0;ti"]` + "\n" +
		`[0.4, "o", "tle\u0007text\r\n"]` + "\n"
	got, err := ExtractFromCast(strings.NewReader(cast))
	if err != nil {
		t.Fatal(err)
	}
	want := "redtext\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// The streaming result must equal the old algorithm byte-for-byte:
// concatenate every "o" payload, strip ANSI over the whole thing, then
// keep the last MaxExtractBytes. We reproduce that reference here and
// compare against ExtractFromCast over randomised, ANSI-laden output
// that comfortably exceeds the cap.
func TestExtractFromCast_MatchesWholeStringReference(t *testing.T) {
	// Deterministic pseudo-random payloads with colour codes, OSC
	// titles, carriage returns and backspaces sprinkled in. Split
	// into many small events at arbitrary boundaries.
	var full strings.Builder
	var cast strings.Builder
	cast.WriteString(`{"version":2,"width":80,"height":24,"timestamp":1}` + "\n")

	rng := uint32(2463534242)
	next := func() uint32 { // xorshift
		rng ^= rng << 13
		rng ^= rng >> 17
		rng ^= rng << 5
		return rng
	}
	pieces := []string{
		"hello world ", "ls -la ", "\x1b[1;32m", "\x1b[0m", "\x1b[K",
		"\x1b]0;my title\x07", "\r\n", "output line\n", "abc\bd",
		"\x1b[?25l", "\x1b[2J", "deadbeef ", "café ", "\x1b=",
	}
	for i := 0; i < 40000; i++ {
		p := pieces[next()%uint32(len(pieces))]
		full.WriteString(p)
	}
	// Chop the concatenated output into events of varying length, so
	// escape sequences land across event boundaries.
	s := full.String()
	for i := 0; i < len(s); {
		n := int(next()%7) + 1
		if i+n > len(s) {
			n = len(s) - i
		}
		// Extend to a rune boundary: a real recording never splits a
		// multi-byte char across the JSON string of two events, and
		// re-encoding such a fragment through json.Marshal would
		// mangle it into U+FFFD.
		for i+n < len(s) && s[i+n]&0xc0 == 0x80 {
			n++
		}
		chunk := s[i : i+n]
		enc, _ := json.Marshal(chunk)
		cast.WriteString("[0.001, \"o\", ")
		cast.Write(enc)
		cast.WriteString("]\n")
		i += n
	}

	// Reference: whole-string strip + tail trim.
	ref := stripANSI(s)
	if len(ref) > MaxExtractBytes {
		ref = ref[len(ref)-MaxExtractBytes:]
	}

	got, err := ExtractFromCast(strings.NewReader(cast.String()))
	if err != nil {
		t.Fatal(err)
	}
	if got != ref {
		t.Fatalf("streaming result differs from whole-string reference\n len(got)=%d len(ref)=%d", len(got), len(ref))
	}
	if len(got) != MaxExtractBytes {
		t.Fatalf("expected a full-cap result, got len=%d", len(got))
	}
}

// Memory must stay bounded regardless of recording size: the old code
// held the whole decoded output twice (~2× the recording). We feed a
// large synthetic recording through a generating reader (so the test's
// own footprint stays small) and sample the heap while ExtractFromCast
// is mid-stream. Peak growth must be a small multiple of the cap, far
// below the recording size.
func TestExtractFromCast_MemoryBounded(t *testing.T) {
	// Tighten GC so HeapAlloc tracks the live set rather than
	// accumulated garbage from the per-event JSON decode.
	old := debug.SetGCPercent(20)
	defer debug.SetGCPercent(old)

	const recordingBytes = 64 << 20 // 64 MiB of output across many events

	runtime.GC()
	var base runtime.MemStats
	runtime.ReadMemStats(&base)

	var peak uint64
	gen := &castGen{
		total: recordingBytes,
		onReadMid: func() {
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			if m.HeapAlloc > peak {
				peak = m.HeapAlloc
			}
		},
	}

	out, err := ExtractFromCast(gen)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != MaxExtractBytes {
		t.Fatalf("len(out)=%d, want %d", len(out), MaxExtractBytes)
	}
	if gen.emitted < recordingBytes {
		t.Fatalf("generator only emitted %d of %d bytes", gen.emitted, recordingBytes)
	}

	var growth uint64
	if peak > base.HeapAlloc {
		growth = peak - base.HeapAlloc
	}
	// 16 MiB is generous headroom over the ~150 KiB tail buffer, the
	// 1 MiB scanner line buffer and transient per-event garbage, yet
	// a quarter of the recording: a buffer-everything implementation
	// (old behaviour) would blow well past it.
	const limit = 16 << 20
	if growth > limit {
		t.Fatalf("heap grew %d bytes while streaming a %d-byte recording; want <= %d",
			growth, recordingBytes, limit)
	}
}

// castGen streams a synthetic asciinema recording of roughly `total`
// bytes of "o" output without ever holding it all in memory, so the
// memory test measures ExtractFromCast's footprint, not the test's.
type castGen struct {
	total     int
	emitted   int
	wroteHdr  bool
	pending   []byte
	reads     int
	onReadMid func()
}

func (g *castGen) Read(p []byte) (int, error) {
	g.reads++
	if g.reads%64 == 0 && g.onReadMid != nil && g.emitted > g.total/4 {
		g.onReadMid()
	}
	if len(g.pending) == 0 {
		if !g.wroteHdr {
			g.pending = []byte(`{"version":2,"width":80,"height":24,"timestamp":1}` + "\n")
			g.wroteHdr = true
		} else if g.emitted < g.total {
			// Each event carries 1 KiB of printable output plus a
			// colour code to exercise the stripper.
			const chunk = 1024
			g.pending = []byte("[0.001, \"o\", \"\\u001b[32m" + strings.Repeat("x", chunk) + "\\u001b[0m\\r\\n\"]\n")
			g.emitted += chunk
		} else {
			return 0, io.EOF
		}
	}
	n := copy(p, g.pending)
	g.pending = g.pending[n:]
	return n, nil
}
