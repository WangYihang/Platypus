package sshserve

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTheCopyFollowsTheProgram(t *testing.T) {
	dir := t.TempDir()
	self, data := filepath.Join(dir, "platypus-agent.exe"), filepath.Join(dir, "data")
	for i, content := range []string{"one", "two", "two"} {
		if err := os.WriteFile(self, []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
		written := time.Unix(int64(1000+min(i, 1)), 0)
		if err := os.Chtimes(self, written, written); err != nil {
			t.Fatal(err)
		}
		name, err := asSSHD(self, data)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(name); err != nil || string(got) != content || filepath.Base(name) != "sshd.exe" {
			t.Fatalf("%s has %q, not %q (%v)", name, got, content, err)
		}
	}
	if left, _ := os.ReadDir(filepath.Join(data, "ssh")); len(left) != 1 {
		t.Errorf("files beside the copy: %v", left)
	}
}
