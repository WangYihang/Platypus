package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

func TestLeaveKey(t *testing.T) {
	const newKey = leaveKeyNew
	at := time.Unix(1000, 0)
	for name, c := range map[string]struct {
		reads  []string
		pause  time.Duration // between them
		passes string        // of the read that leaves
		leaves bool
	}{
		"three at once":       {[]string{"ls\x1d\x1d\x1dx"}, 0, "ls\x1d\x1d", true},
		"one by one":          {[]string{"\x1d", "\x1d", "\x1d"}, leaveWithin / 2, "", true},
		"two":                 {[]string{"\x1d\x1d"}, 0, "", false},
		"too slow":            {[]string{"\x1d", "\x1d", "\x1d"}, leaveWithin, "", false},
		"another key between": {[]string{"\x1d\x1dx\x1d"}, 0, "", false},
		"the newer form":      {[]string{newKey + newKey[:3], newKey[3:], newKey}, 0, "", true},
		"an arrow between":    {[]string{newKey, newKey, "\x1b[A", newKey}, 0, "", false},
		"the last of four":    {[]string{"\x1d", "", "", "\x1d\x1d\x1d"}, leaveWithin / 2, "\x1d\x1d", true},
	} {
		var l leaving
		left, passes := false, ""
		for i, r := range c.reads {
			if n, third := l.look([]byte(r), at.Add(time.Duration(i)*c.pause)); third {
				left, passes = true, r[:n]
			}
		}
		if left != c.leaves || passes != c.passes {
			t.Errorf("%s: left %v, passed %q", name, left, passes)
		}
	}
}

// The window goes back to its first screen only from the second: that would move
// the cursor. What it scrolled by stays.
func TestWindowAfterwards(t *testing.T) {
	for name, c := range map[string]struct {
		out, begins string
		second      bool
	}{
		"a shell":        {"$ ls", "$ ls", false},
		"vim":            {"$ vim\x1b[?1049h~", "$ vim", true},
		"vim that ended": {"\x1b[?1049h~\x1b[?1049l$ ", "\x1b[?1049h", false},
		"comes back":     {"\x1bc$ ", "\r\n\r\n", false},
	} {
		f, err := os.Create(filepath.Join(t.TempDir(), "window"))
		if err != nil {
			t.Fatal(err)
		}
		w := &windowOutput{to: f}
		if _, err := w.Write([]byte(c.out[:2])); err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(struct{ io.Writer }{w}, iotest.OneByteReader(strings.NewReader(c.out[2:]))); err != nil {
			t.Fatal(err)
		}
		written, _ := os.ReadFile(f.Name())
		if w.second != c.second || string(written[:len(c.begins)]) != c.begins {
			t.Errorf("%s: second %v, %q", name, w.second, written)
		}
		_ = f.Close()
	}
}
