package fileintegrity

import (
	"math/rand/v2"
	"strings"
	"testing"
)

func shown(lines []Line) string {
	var out strings.Builder
	for _, l := range lines {
		out.WriteString(l.Op + l.Text + "\n")
	}
	return out.String()
}

func TestDiff(t *testing.T) {
	long := strings.Repeat("same\n", 20)
	for _, tc := range []struct{ before, after, want string }{
		{"a\nb\nc\n", "a\nx\nc\n", " a\n-b\n+x\n c\n"},
		{"", "a\nb\n", "+a\n+b\n"},
		{"a\n", "", "-a\n"},
		{"a\n", "a\n", "@\n"},
		{"a", "a\n", "-a\n(no line end)\n+a\n"},
		{long + "a\n" + long, long + long, "@\n same\n same\n same\n-a\n same\n same\n same\n@\n"},
		{"a\nb\nc\na\nb\nb\na\n", "c\nb\na\nb\na\nc\n", "-a\n-b\n c\n+b\n a\n b\n-b\n a\n+c\n"},
	} {
		got, cut := Diff([]byte(tc.before), []byte(tc.after))
		if shown(got) != tc.want || cut {
			t.Errorf("%q to %q:\n%s", tc.before, tc.after, shown(got))
		}
	}
	got, _ := Diff([]byte("a\nb\n"), []byte("b\nc\n"))
	if want := []Line{{Op: "-", Old: 1, Text: "a"}, {Op: " ", Old: 2, New: 1, Text: "b"}, {Op: "+", New: 2, Text: "c"}}; len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Errorf("numbers = %+v", got)
	}
}

// A diff applied to one text gives the other, also when it is too long to be
// the shortest.
func TestDiff_LeadsFromOneToTheOther(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // G404: a test
	for round := range 200 {
		size, kinds := r.IntN(30), 4
		if round == 0 {
			size, kinds = 3000, 100_000
		}
		text := func() []string {
			out := make([]string, size)
			for i := range out {
				out[i] = string(rune('a' + r.IntN(kinds)))
			}
			return out
		}
		a, b := text(), text()
		var before, after []string
		for _, l := range edits(a, b) {
			if l.Op != "+" {
				before = append(before, l.Text)
			}
			if l.Op != "-" {
				after = append(after, l.Text)
			}
		}
		if strings.Join(before, "|") != strings.Join(a, "|") || strings.Join(after, "|") != strings.Join(b, "|") {
			t.Fatalf("%v to %v gives %v to %v", a, b, before, after)
		}
	}
}

func TestDiff_IsBounded(t *testing.T) {
	lines, cut := Diff(nil, []byte(strings.Repeat("x\n", 5000)))
	if len(lines) != maxDiffLines || !cut {
		t.Errorf("%d lines, cut %v", len(lines), cut)
	}
	lines, cut = Diff(nil, []byte(strings.Repeat("é", 5000)))
	if len(lines) != 1 || len(lines[0].Text) > maxLineBytes || !cut || !IsText([]byte(lines[0].Text)) {
		t.Errorf("a long line: cut %v", cut)
	}
}
