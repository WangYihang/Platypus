package lookonly

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestRead_Absent_IsOff(t *testing.T) {
	dir := t.TempDir()
	if got := Read(dir); got.Set {
		t.Fatalf("absent mark read as set: %+v", got)
	}
}

func TestEnableReadDisable(t *testing.T) {
	dir := t.TempDir()
	when := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	if err := Enable(dir, when, false); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	got := Read(dir)
	if !got.Set {
		t.Fatal("after Enable, Read reports off")
	}
	if !got.Since.Equal(when) {
		t.Fatalf("since = %v, want %v", got.Since, when)
	}
	if got.Env {
		t.Fatal("Env set after Enable(byEnv=false)")
	}
	// Enabling with byEnv records it, and clears on a plain re-enable.
	if err := Enable(dir, when, true); err != nil {
		t.Fatalf("Enable byEnv: %v", err)
	}
	if g := Read(dir); !g.Env || !g.Since.Equal(when) {
		t.Fatalf("after Enable(byEnv=true): env=%v since=%v", g.Env, g.Since)
	}
	if err := Enable(dir, when, false); err != nil {
		t.Fatalf("re-enable: %v", err)
	}
	if Read(dir).Env {
		t.Fatal("Env still set after a plain re-enable")
	}
	// The mark is root-only (0600), so another user cannot change it.
	if info, err := os.Stat(Path(dir)); err != nil {
		t.Fatalf("stat: %v", err)
	} else if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("mark perm = %o, want 600", perm)
	}
	if err := Disable(dir); err != nil {
		t.Fatalf("Disable: %v", err)
	}
	if Read(dir).Set {
		t.Fatal("after Disable, Read still reports set")
	}
	// Disabling an absent mark is not an error.
	if err := Disable(dir); err != nil {
		t.Fatalf("Disable (already absent): %v", err)
	}
}

func TestRead_PresentButUnreadable_CountsAsSet(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits do not gate a read the same way on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads a 0000 file regardless of its mode")
	}
	dir := t.TempDir()
	p := Path(dir)
	// A file that is there but cannot be read must count as set: a wrong
	// permission or a transient error must not silently lift the option.
	if err := os.WriteFile(p, []byte("2026-12-29T10:00:00Z\n"), 0o000); err != nil {
		t.Fatalf("write: %v", err)
	}
	if got := Read(dir); !got.Set {
		t.Fatalf("unreadable mark read as off: %+v", got)
	}
}

func TestRead_MalformedTime_SetWithZeroSince(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(Path(dir), []byte("not a time\n"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	got := Read(dir)
	if !got.Set {
		t.Fatal("mark with garbage body read as off")
	}
	if !got.Since.IsZero() {
		t.Fatalf("since = %v, want zero for an unparseable body", got.Since)
	}
}

func TestRead_DirectoryInPlace_CountsAsSet(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, FileName), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if got := Read(dir); !got.Set {
		t.Fatalf("a directory where the mark should be read as off: %+v", got)
	}
}

func TestActive(t *testing.T) {
	t.Cleanup(func() { SetActive(false) })
	if Active() {
		t.Fatal("Active is true before SetActive")
	}
	SetActive(true)
	if !Active() {
		t.Fatal("Active is false after SetActive(true)")
	}
	SetActive(false)
	if Active() {
		t.Fatal("Active is true after SetActive(false)")
	}
}
