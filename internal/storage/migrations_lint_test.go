package storage

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// migrations/lint.sh (run by `task lint`) accepts the good fixture set and
// rejects each bad one with the expected reason; the real migrations pass.
func TestMigrationLint(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not found")
	}
	run := func(dir string) (string, error) {
		out, err := exec.Command("bash", "migrations/lint.sh", dir).CombinedOutput() //nolint:gosec // G204: fixture paths
		return string(out), err
	}
	if out, err := run("migrations"); err != nil {
		t.Fatalf("real migrations fail the lint: %v\n%s", err, out)
	}
	if out, err := run("testdata/migration-lint/good"); err != nil {
		t.Fatalf("good fixtures fail the lint: %v\n%s", err, out)
	}
	want := map[string]string{
		"bad_autoincrement":   "AUTOINCREMENT",
		"bad_backtick":        "SQLite-only",
		"bad_datetime_type":   "DATETIME",
		"bad_drop_column":     "destructive",
		"bad_duplicate":       "duplicate version",
		"bad_gap":             "is missing",
		"bad_name":            "want NNNNNN_name.sql",
		"bad_orphan_override": "no shared",
		"bad_pragma":          "PRAGMA",
		"bad_rename":          "destructive",
		"bad_sqlite_only":     "INSERT OR",
		"bad_strftime":        "strftime(",
		"bad_without_rowid":   "WITHOUT ROWID",
	}
	dirs, err := filepath.Glob("testdata/migration-lint/bad_*")
	if err != nil || len(dirs) != len(want) {
		t.Fatalf("bad fixtures = %v (%v); want %d", dirs, err, len(want))
	}
	for _, dir := range dirs {
		out, err := run(dir)
		reason := want[filepath.Base(dir)]
		if err == nil || !strings.Contains(out, reason) {
			t.Errorf("%s: err=%v, output %q; want a failure mentioning %q", dir, err, out, reason)
		}
	}
	if _, err := os.Stat("testdata/migration-lint/good/.lint-grandfathered"); err != nil {
		t.Fatal(err)
	}
}

// Two branches that take the same number do not conflict in git.
func TestMigrationLintNumberTakenOnMain(t *testing.T) {
	dir := t.TempDir()
	run := func(name string, args ...string) (string, error) {
		cmd := exec.Command(name, args...) //nolint:gosec // G204: fixed commands
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	write := func(name string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("CREATE TABLE a (id INTEGER);\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, bin := range []string{"bash", "git"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " not found")
		}
	}
	lint, err := filepath.Abs("migrations/lint.sh")
	if err != nil {
		t.Fatal(err)
	}
	write("000001_first.sql")
	write("000002_theirs.sql")
	for _, args := range [][]string{
		{"init", "-q"},
		{"add", "."},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "commit", "-qm", "main"},
		{"update-ref", "refs/remotes/origin/main", "HEAD"},
	} {
		if out, err := run("git", args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if out, err := run("bash", lint, dir); err != nil {
		t.Fatalf("the same files as on main fail: %v\n%s", err, out)
	}
	if err := os.Remove(filepath.Join(dir, "000002_theirs.sql")); err != nil {
		t.Fatal(err)
	}
	write("000002_mine.sql")
	if out, err := run("bash", lint, dir); err == nil || !strings.Contains(out, "000002 is taken by 000002_theirs.sql") {
		t.Errorf("err=%v, output %q", err, out)
	}
}
