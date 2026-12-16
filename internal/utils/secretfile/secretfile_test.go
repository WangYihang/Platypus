package secretfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReadTrimsTrailingNewlines(t *testing.T) {
	for in, want := range map[string]string{
		"abc":         "abc",
		"abc\n":       "abc",
		"abc\r\n":     "abc",
		"abc\n\n":     "abc",
		" a b \n":     " a b ",
		"line1\nl2\n": "line1\nl2",
	} {
		got, err := Read(writeFile(t, in))
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("Read(%q) = %q; want %q", in, got, want)
		}
	}
}

func TestResolve(t *testing.T) {
	file := writeFile(t, "from-file\n")

	if v, err := Resolve("--x", "", ""); err != nil || v != "" {
		t.Errorf("neither: %q, %v", v, err)
	}
	if v, err := Resolve("--x", "direct", ""); err != nil || v != "direct" {
		t.Errorf("value only: %q, %v", v, err)
	}
	if v, err := Resolve("--x", "", file); err != nil || v != "from-file" {
		t.Errorf("file only: %q, %v", v, err)
	}
	_, err := Resolve("--x", "direct", file)
	if err == nil || !strings.Contains(err.Error(), "both set") {
		t.Errorf("both: want 'both set' error, got %v", err)
	}
	_, err = Resolve("--x", "", filepath.Join(t.TempDir(), "missing"))
	if err == nil || !strings.Contains(err.Error(), "--x-file") {
		t.Errorf("missing file: want error naming --x-file, got %v", err)
	}
	_, err = Resolve("--x", "", writeFile(t, "\n"))
	if err == nil || !strings.Contains(err.Error(), "empty") {
		t.Errorf("empty file: want 'empty' error, got %v", err)
	}
}
