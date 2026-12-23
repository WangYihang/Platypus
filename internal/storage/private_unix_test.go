//go:build unix

package storage

import (
	"bytes"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/log"
)

func TestSQLiteFile(t *testing.T) {
	for in, want := range map[string]string{
		"/d/platypus.db":              "/d/platypus.db",
		"sqlite:/d/p.db":              "/d/p.db",
		"sqlite:///d/p.db":            "/d/p.db",
		"file:/d/p.db?cache=shared":   "/d/p.db",
		"file:///d/a%20b.db":          "/d/a b.db",
		"file://localhost/d/p.db":     "/d/p.db",
		"file:p.db":                   "p.db",
		"file:x?mode=memory":          "",
		"file::memory:":               "",
		":memory:":                    "",
		"postgres://u:p@h/db":         "",
		"postgresql://u:p@h/db?a=b.c": "",
	} {
		if got := sqliteFile(in); got != want {
			t.Errorf("sqliteFile(%q) = %q, want %q", in, got, want)
		}
	}
}

func logged(t *testing.T) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	old := log.L
	log.L = slog.New(slog.NewTextHandler(&b, nil))
	t.Cleanup(func() { log.L = old })
	return &b
}

func fileMode(t *testing.T, name string) fs.FileMode {
	t.Helper()
	st, err := os.Stat(name)
	if err != nil {
		t.Fatal(err)
	}
	return st.Mode().Perm()
}

func TestSecureSQLiteFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "platypus.db")
	files := []string{path, path + "-wal", path + "-shm"}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	for _, f := range files {
		if err := os.Chmod(f, 0o644); err != nil { //nolint:gosec // G302: the point of the test
			t.Fatal(err)
		}
	}
	out := logged(t)
	SecureSQLiteFiles("sqlite:" + path)
	for _, f := range files {
		if got := fileMode(t, f); got != 0o600 {
			t.Errorf("%s: mode %o, want 600", f, got)
		}
	}
	if n := strings.Count(out.String(), "level=INFO"); n != 3 {
		t.Errorf("logged %d files, want 3:\n%s", n, out)
	}
	out.Reset()
	SecureSQLiteFiles(path)
	if out.Len() != 0 {
		t.Errorf("nothing to do, but logged:\n%s", out)
	}
	// A new database that a URI names.
	path = filepath.Join(t.TempDir(), "new.db")
	SecureSQLiteFiles("file:" + path + "?cache=private")
	created, err := OpenURL("file:" + path + "?cache=private")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = created.Close() }()
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if got := fileMode(t, path+suffix); got != 0o600 {
			t.Errorf("new.db%s: mode %o, want 600", suffix, got)
		}
	}
}

func TestSecureSQLiteFilesOfAnotherUser(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root to give a file away")
	}
	path := filepath.Join(t.TempDir(), "platypus.db")
	if err := os.WriteFile(path, nil, 0o644); err != nil { //nolint:gosec // G306: the point of the test
		t.Fatal(err)
	}
	if err := os.Chown(path, 12345, 12345); err != nil {
		t.Skip(err)
	}
	out := logged(t)
	SecureSQLiteFiles(path)
	if got := fileMode(t, path); got != 0o644 || !strings.Contains(out.String(), "level=WARN") {
		t.Errorf("mode %o, log:\n%s", got, out)
	}
}

func TestWarnOpenDataDir(t *testing.T) {
	dir := t.TempDir()
	for mode, want := range map[fs.FileMode]bool{0o700: false, 0o770: false, 0o755: true, 0o701: true} {
		if err := os.Chmod(dir, mode); err != nil {
			t.Fatal(err)
		}
		out := logged(t)
		WarnOpenDataDir(dir)
		if got := strings.Contains(out.String(), "level=WARN"); got != want {
			t.Errorf("mode %o: warned = %v, want %v", mode, got, want)
		}
	}
}
