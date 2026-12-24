package operations

import (
	"bytes"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	// maxLogLine is where a line is cut, maxLogBytes how much of a log is
	// kept: its end.
	maxLogLine  = 8 << 10
	maxLogBytes = 2 << 20
	// logLineCost is what a line takes beside its text.
	logLineCost = 64
)

// ContainerLogLine is a line of a container's log.
type ContainerLogLine struct {
	// Time is when the runtime got it, RFC 3339.
	Time string `json:"time"`
	Text string `json:"text"`
	// Stderr: it was written to standard error, which says nothing about how
	// bad it is.
	Stderr bool `json:"stderr,omitempty"`
	// Cut: it was longer.
	Cut bool `json:"cut,omitempty"`

	at time.Time
}

// logReader makes lines of what a runtime writes to one of its outputs, in a
// bounded amount of memory.
type logReader struct {
	stderr bool
	lines  []ContainerLogLine
	bytes  int
	// dropped: older lines did not fit.
	dropped bool
	// said is what has no time: messages of the runtime itself.
	said []byte

	part []byte
	cut  bool
}

func (r *logReader) write(p []byte) {
	for {
		line, rest, whole := bytes.Cut(p, []byte("\n"))
		if room := maxLogLine - len(r.part); len(line) > room {
			line, r.cut = line[:room], true
		}
		r.part = append(r.part, line...)
		if !whole {
			return
		}
		r.end()
		p = rest
	}
}

// end takes the line that was read.
func (r *logReader) end() {
	line, cut := string(r.part), r.cut
	r.part, r.cut = r.part[:0], false
	if line == "" {
		return
	}
	stamp, text, _ := strings.Cut(line, " ")
	at, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil {
		if len(r.said) < maxLogLine {
			r.said = append(append(r.said, line...), '\n')
		}
		return
	}
	text = cleanLogText(text)
	r.lines = append(r.lines, ContainerLogLine{Time: at.UTC().Format(time.RFC3339Nano), Text: text, Stderr: r.stderr, Cut: cut, at: at})
	r.bytes += len(text) + logLineCost
	drop := 0
	for ; r.bytes > maxLogBytes; drop++ {
		r.bytes -= len(r.lines[drop].Text) + logLineCost
	}
	if drop > 0 {
		r.lines, r.dropped = r.lines[drop:], true
	}
}

// mergeLogs sorts the lines of both outputs by time and keeps the last ones:
// at most most, and maxLogBytes. dropped: some did not fit in maxLogBytes.
func mergeLogs(out, err *logReader, most int) (lines []ContainerLogLine, dropped bool) {
	lines = slices.Concat(out.lines, err.lines)
	slices.SortStableFunc(lines, func(a, b ContainerLogLine) int { return a.at.Compare(b.at) })
	lines = lines[max(0, len(lines)-most):]
	size, first := 0, len(lines)
	for first > 0 && size+len(lines[first-1].Text)+logLineCost <= maxLogBytes {
		first--
		size += len(lines[first].Text) + logLineCost
	}
	return lines[first:], first > 0 || out.dropped || err.dropped
}

// escapeSequence is what moves the cursor or sets colours, titles and links
// of a terminal.
var escapeSequence = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|[\]PX^_][^\x07\x1b]*(?:\x07|\x1b\\)?|[ -/]*[0-~])`)

// cleanLogText is a line as a terminal would leave it, without colours: what
// follows the last carriage return, and nothing that is not shown or turns
// the direction of the text around it.
func cleanLogText(s string) string {
	s = strings.TrimRight(s, "\r")
	s = s[strings.LastIndexByte(s, '\r')+1:]
	s = escapeSequence.ReplaceAllString(strings.ToValidUTF8(s, "\uFFFD"), "")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return r
		case unicode.IsControl(r), unicode.Is(unicode.Bidi_Control, r), r == '\u2028', r == '\u2029':
			return -1
		}
		return r
	}, s)
}
