package fileintegrity

import (
	"bytes"
	"strings"
	"unicode/utf8"
)

// Line is a line of a diff.
type Line struct {
	// Op is "+" for a line that is only in the later version, "-" for one that
	// is only in the earlier, " " for one in both and "@" for a gap.
	Op string `json:"op" enums:"+,-, ,@"`
	// Old and New are its number in each version, 0 where it is not.
	Old  int    `json:"old,omitempty"`
	New  int    `json:"new,omitempty"`
	Text string `json:"text"`
}

const (
	diffContext = 3
	// maxDiffLines and maxLineBytes bound what is returned.
	maxDiffLines = 3000
	maxLineBytes = 2000
	// maxEdits bounds the search for the shortest diff. Beyond, all of the
	// part that differs is one block.
	maxEdits = 1000
)

// IsText says whether content can be shown in lines.
func IsText(content []byte) bool {
	return utf8.Valid(content) && bytes.IndexByte(content, 0) < 0
}

// Diff is what differs between two texts, with some lines around it. cut: it
// has more lines, or a longer one, than are returned.
func Diff(before, after []byte) (lines []Line, cut bool) {
	a, b := splitLines(before), splitLines(after)
	for _, l := range withContext(edits(a, b)) {
		if len(lines) == maxDiffLines {
			return lines, true
		}
		if len(l.Text) > maxLineBytes {
			l.Text, cut = strings.ToValidUTF8(l.Text[:maxLineBytes], ""), true
		}
		lines = append(lines, l)
	}
	return lines, cut
}

// splitLines keeps that the last line has no end, which is a difference too.
func splitLines(text []byte) []string {
	if len(text) == 0 {
		return nil
	}
	lines := strings.Split(string(text), "\n")
	if last := len(lines) - 1; lines[last] == "" {
		return lines[:last]
	}
	lines[len(lines)-1] += noEnd
	return lines
}

const noEnd = "\n(no line end)"

// edits are the lines of both, what they share once.
func edits(a, b []string) []Line {
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	end := 0
	for end < len(a)-start && end < len(b)-start && a[len(a)-1-end] == b[len(b)-1-end] {
		end++
	}
	var out []Line
	both := func(i, j, n int) {
		for k := range n {
			out = append(out, Line{Op: " ", Old: i + k + 1, New: j + k + 1, Text: a[i+k]})
		}
	}
	both(0, 0, start)
	i, j := start, start
	for _, m := range matches(a[start:len(a)-end], b[start:len(b)-end]) {
		for ; i < start+m[0]; i++ {
			out = append(out, Line{Op: "-", Old: i + 1, Text: a[i]})
		}
		for ; j < start+m[1]; j++ {
			out = append(out, Line{Op: "+", New: j + 1, Text: b[j]})
		}
		if start+m[0] < len(a)-end && start+m[1] < len(b)-end {
			both(i, j, 1)
			i, j = i+1, j+1
		}
	}
	both(len(a)-end, len(b)-end, end)
	return out
}

// matches are the positions of the lines that a and b share in the shortest
// diff (Myers), and at last the ends of both.
func matches(a, b []string) [][2]int {
	ends := [2]int{len(a), len(b)}
	limit := min(len(a)+len(b), maxEdits)
	// far[k] is how far in a the best path on the diagonal k = x-y got.
	far := map[int]int{1: 0}
	var steps []map[int]int
	for d := 0; d <= limit; d++ {
		step := make(map[int]int, d+1)
		for k := -d; k <= d; k += 2 {
			x := far[k-1] + 1
			if k == -d || k != d && far[k-1] < far[k+1] {
				x = far[k+1]
			}
			x += shared(a, b, x, x-k)
			step[k] = x
			if x >= len(a) && x-k >= len(b) {
				return append(walkBack(append(steps, step), len(a), len(b), a, b), ends)
			}
		}
		steps = append(steps, step)
		for k, x := range step {
			far[k] = x
		}
	}
	return [][2]int{ends}
}

// shared is how many lines a from x and b from y have in common.
func shared(a, b []string, x, y int) int {
	n := 0
	for x+n < len(a) && y+n < len(b) && a[x+n] == b[y+n] {
		n++
	}
	return n
}

// walkBack follows the steps from the end and returns the shared lines.
func walkBack(steps []map[int]int, x, y int, a, b []string) [][2]int {
	var out [][2]int
	for d := len(steps) - 1; d >= 0; d-- {
		k, px, py := x-y, 0, 0
		if d > 0 {
			last := steps[d-1]
			down, okDown := last[k+1]
			right, okRight := last[k-1]
			if k == -d || k != d && right < down || !okRight && okDown {
				px, py = down, down-k-1
			} else {
				px, py = right, right-k+1
			}
		}
		for x > px && y > py && a[x-1] == b[y-1] {
			x, y = x-1, y-1
			out = append(out, [2]int{x, y})
		}
		x, y = px, py
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// withContext leaves out the shared lines far from any other.
func withContext(all []Line) []Line {
	near := make([]bool, len(all))
	for i, l := range all {
		if l.Op != " " {
			for k := max(0, i-diffContext); k <= min(len(all)-1, i+diffContext); k++ {
				near[k] = true
			}
		}
	}
	var out []Line
	for i, l := range all {
		switch {
		case near[i]:
			out = append(out, l)
		case i == 0 || near[i-1]:
			out = append(out, Line{Op: "@"})
		}
	}
	return out
}
