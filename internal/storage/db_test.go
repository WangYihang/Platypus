package storage_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
)

// Opening an in-memory DB must apply every migration so the schema is ready
// for use. Any future migration that fails to register, or any driver change
// that breaks migration application, will surface here first.
func TestOpen_AppliesInitialSchema(t *testing.T) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	wantTables := []string{
		"users",
		"auth_tokens",
		"projects",
		"project_members",
		"hosts",
		"sessions",
	}
	for _, tbl := range wantTables {
		var name string
		err := db.QueryRow(
			"SELECT name FROM sqlite_master WHERE type='table' AND name=?",
			tbl,
		).Scan(&name)
		if err != nil {
			t.Errorf("table %q missing after migrations: %v", tbl, err)
		}
	}
}

// CHECK constraints on role enums are a first-line defence against bad data
// reaching the DB via an application-layer bug. Verify the user role check
// actually rejects unknown values.
func TestOpen_RejectsUnknownUserRole(t *testing.T) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	_, err = db.Exec(
		`INSERT INTO users (id, username, password_hash, role, created_at)
		 VALUES (?, ?, ?, ?, datetime('now'))`,
		"u1", "alice", "hash", "superuser",
	)
	if err == nil {
		t.Fatal("expected CHECK constraint to reject role='superuser'; got nil")
	}
}

// Foreign key enforcement is disabled by default in SQLite, so the wrapper
// must turn it on. Without this, ON DELETE CASCADE is silently ignored.
func TestOpen_EnforcesForeignKeys(t *testing.T) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	var on int
	if err := db.QueryRow("PRAGMA foreign_keys").Scan(&on); err != nil {
		t.Fatalf("query pragma: %v", err)
	}
	if on != 1 {
		t.Fatalf("foreign_keys pragma = %d; want 1", on)
	}
}

// A new SQLite database is readable by its owner only, whatever the umask;
// one that exists keeps the mode its operator gave it.
func TestOpen_DatabaseFileMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no POSIX modes")
	}
	path := filepath.Join(t.TempDir(), "platypus.db")
	mode := func(want os.FileMode) {
		t.Helper()
		db, err := storage.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = db.Close() }()
		for _, suffix := range []string{"", "-wal", "-shm"} {
			st, err := os.Stat(path + suffix)
			if err != nil {
				t.Fatal(err)
			}
			if got := st.Mode().Perm(); got != want {
				t.Errorf("platypus.db%s: mode %o, want %o", suffix, got, want)
			}
		}
	}
	mode(0o600)
	if err := os.Chmod(path, 0o640); err != nil { //nolint:gosec // G302: the point of the test
		t.Fatal(err)
	}
	mode(0o640)
}
