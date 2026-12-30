package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteRebootJob(t *testing.T) {
	dir, cron := t.TempDir(), t.TempDir()
	job := filepath.Join(cron, "platypus-agent")
	if err := writeRebootJob(dir, cron); err != nil || fileExists(job) {
		t.Fatalf("without a reboot command: %v, a job: %t", err, fileExists(job))
	}
	if err := os.WriteFile(filepath.Join(dir, rebootCommandFile), []byte("exec '/a/platypus-agent' --detach\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeRebootJob(dir, filepath.Join(cron, "none")); err != nil {
		t.Fatalf("without cron: %v", err)
	}
	if err := writeRebootJob(dir, cron); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(job) //nolint:gosec // G304: of this test
	if err != nil || !strings.HasSuffix(string(got), "\n@reboot root exec '/a/platypus-agent' --detach\n") {
		t.Fatalf("job = %q, %v", got, err)
	}
	if left, _ := filepath.Glob(filepath.Join(cron, ".*")); len(left) > 0 {
		t.Fatalf("left behind: %v", left)
	}
	if err := os.WriteFile(filepath.Join(dir, rebootCommandFile), []byte("exec a%b"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeRebootJob(dir, cron); err == nil {
		t.Fatal("cron takes % for a line break, and it was written")
	}
}
