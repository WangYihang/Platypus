package datadisk

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestLevels(t *testing.T) {
	for _, c := range []struct {
		name        string
		free, total uint64
		was, want   Level
	}{
		{"a tenth", 5 * gb, 40 * gb, Enough, Enough},
		{"less than a tenth", 3 * gb, 40 * gb, Enough, Low},
		{"less than 1 GB of a small disk", 900 * mb, 5 * gb, Enough, Low},
		{"plenty on a large disk", 50 * gb, 1000 * gb, Enough, Enough},
		{"less than 10 GB of a large disk", 9 * gb, 1000 * gb, Enough, Low},
		{"less than 200 MB", 150 * mb, 40 * gb, Low, Critical},
		{"a very small disk that is empty", 480 * mb, 500 * mb, Enough, Enough},
		{"just over the limit after low", 4200 * mb, 40 * gb, Low, Low},
		{"well over the limit after low", 5 * gb, 40 * gb, Low, Enough},
		{"just over 200 MB after critical", 210 * mb, 40 * gb, Critical, Critical},
		{"well over 200 MB after critical", 300 * mb, 40 * gb, Critical, Low},
		{"all is well again", 30 * gb, 40 * gb, Critical, Enough},
	} {
		if got := (Disk{Free: c.free, Total: c.total}).After(c.was); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestDisks(t *testing.T) {
	dir := t.TempDir()
	for name, n := range map[string]int{
		"platypus.db": 10, "platypus.db-wal": 30, "recordings/a/x.cast": 50, "spool/recordings/y.cast": 5, ".backup-web/f": 7, "cert.pem": 1,
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, make([]byte, n), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// The data directory may be a link to another disk; Windows may forbid links.
	if link := filepath.Join(t.TempDir(), "data"); os.Symlink(dir, link) == nil {
		dir = link
	}
	d := New([]Place{{"data", dir}, {"recordings", filepath.Join(dir, "recordings")}, {"recordings", filepath.Join(dir, "not-yet", "there")}}, dir,
		map[string]string{"platypus.db": "database", "recordings/": "recordings", "spool/": "recordings", ".backup-": "backups"})
	if got := d.Now(); len(got) != 1 || got[0].Path != dir || !slices.Equal(got[0].Holds, []string{"data", "recordings"}) || got[0].Total == 0 {
		t.Errorf("disks: %+v", got)
	}
	if got, want := d.Parts(), []Part{{"recordings", 55}, {"database", 40}, {"backups", 7}, {"other", 1}}; !slices.Equal(got, want) {
		t.Errorf("parts: %v", got)
	}
}
