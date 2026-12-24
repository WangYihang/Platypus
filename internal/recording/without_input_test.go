package recording

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func TestWithoutInput(t *testing.T) {
	const header = `{"version":2,"width":80,"height":24}` + "\n"
	long := strings.Repeat("x", 3*lineStart)
	for name, c := range map[string]struct{ cast, want string }{
		"empty":            {"", ""},
		"in between":       {header + `[0.1, "o", "$ "]` + "\n" + `[0.2, "i", "typed"]` + "\n" + `[0.3, "r", "90x30"]` + "\n", header + `[0.1, "o", "$ "]` + "\n" + `[0.3, "r", "90x30"]` + "\n"},
		"a gap":            {header + `[0.1, "m", "missing"]` + "\n" + `[0.2, "i", "typed"]` + "\n", header + `[0.1, "m", "missing"]` + "\n"},
		"without spaces":   {header + `[0.1,"i","typed"]` + "\n" + `[0.2,"o","a"]` + "\n", header + `[0.2,"o","a"]` + "\n"},
		"looks like it":    {header + `[0.1, "i", ", \"o\", "]` + "\n" + `[0.2, "o", "[1, \"i\", "]` + "\n", header + `[0.2, "o", "[1, \"i\", "]` + "\n"},
		"long lines":       {header + `[0.1, "i", "` + long + `"]` + "\n" + `[0.2, "o", "` + long + `"]` + "\n", header + `[0.2, "o", "` + long + `"]` + "\n"},
		"cut off input":    {header + `[0.1, "o", "a"]` + "\n" + `[0.2, "i", "typ`, header + `[0.1, "o", "a"]` + "\n"},
		"cut off output":   {header + `[0.1, "o", "a`, header + `[0.1, "o", "a`},
		"not understood":   {header + `[0.1, "\u0069", "typed"]` + "\n" + `{"i": "typed"}` + "\n" + `typed` + "\n\n", header},
		"without a header": {`[0.1, "i", "typed"]` + "\n" + `[0.2, "o", "a"]` + "\n", `[0.2, "o", "a"]` + "\n"},
	} {
		got, err := io.ReadAll(newWithoutInput(io.NopCloser(iotest.HalfReader(strings.NewReader(c.cast)))))
		if err != nil || string(got) != c.want {
			t.Errorf("%s: %.200q, %v; want %.200q", name, got, err, c.want)
		}
	}
}

// A store that fails in the middle does not look like the end of the file.
func TestWithoutInputPassesOnAnError(t *testing.T) {
	broken := io.MultiReader(bytes.NewBufferString("{}\n"), iotest.ErrReader(io.ErrUnexpectedEOF))
	if got, err := io.ReadAll(newWithoutInput(io.NopCloser(broken))); err != io.ErrUnexpectedEOF || string(got) != "{}\n" {
		t.Errorf("%q, %v", got, err)
	}
}
