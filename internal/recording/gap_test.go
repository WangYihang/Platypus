package recording

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A cast that cannot be written for a moment misses nothing. After longer the
// place has a mark, and every line can be read.
func TestCastWithAFullDisk(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.cast")
	w, err := NewWriter(path, Header{})
	if err != nil {
		t.Fatal(err)
	}
	disk := w.f
	full, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = full.Close() }()
	write := func(to *os.File, text string) {
		w.f = to
		w.gap.failed = time.Time{} // tries again at once
		_ = w.WriteOutput([]byte(text))
	}
	write(disk, "before")
	write(full, "waits")
	write(disk, "after")
	if w.Missing() != "" {
		t.Errorf("missing: %q", w.Missing())
	}
	write(full, "gone"+strings.Repeat("x", maxWaiting))
	if len(w.gap.waiting) != 0 {
		t.Errorf("%d bytes wait in memory", len(w.gap.waiting))
	}
	write(disk, "again")
	write(full, "last")
	w.f = disk
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	cast, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, line := range strings.Split(strings.TrimSpace(string(cast)), "\n")[1:] {
		_, event, _ := strings.Cut(line, ", ")
		got = append(got, event)
	}
	want := `"o", "before"]|"o", "waits"]|"o", "after"]|"m", "missing here: 1s that could not be written"]|"o", "again"]|"o", "last"]`
	if strings.Join(got, "|") != want {
		t.Errorf("got  %s\nwant %s", strings.Join(got, "|"), want)
	}
	if size, events, _ := w.Stats(); size != int64(len(cast)) || events != 5 || !strings.Contains(w.Missing(), "missing for 1s") {
		t.Errorf("%d of %d bytes, %d events, %q", size, len(cast), events, w.Missing())
	}
}

// The end that could not be written is in the entry of the recording.
func TestCastWithoutItsEnd(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.cast")
	w, err := NewWriter(path, Header{})
	if err != nil {
		t.Fatal(err)
	}
	_ = w.f.Close()
	if err := w.WriteOutput([]byte("gone")); err == nil {
		t.Error("written to a closed file")
	}
	if err := w.Close(); err == nil || w.Missing() == "" {
		t.Errorf("closed: %v, missing %q", err, w.Missing())
	}
}
