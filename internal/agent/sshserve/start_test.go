package sshserve

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTheCopyFollowsTheProgram(t *testing.T) {
	dir := t.TempDir()
	self, own := filepath.Join(dir, "platypus-agent.exe"), filepath.Join(dir, "ssh")
	if err := os.Mkdir(own, 0o700); err != nil {
		t.Fatal(err)
	}
	defer func() { ours = false }()
	for i, content := range []string{"one", "two", "two"} {
		if err := os.WriteFile(self, []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
		written := time.Unix(int64(1000+min(i, 1)), 0)
		if err := os.Chtimes(self, written, written); err != nil {
			t.Fatal(err)
		}
		name, err := asSSHD(self, own)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(name); err != nil || string(got) != content || filepath.Base(name) != "sshd.exe" {
			t.Fatalf("%s has %q, not %q (%v)", name, got, content, err)
		}
	}
	// Another file of the same size and time, from before the agent began.
	ours = false
	name, written := filepath.Join(own, "sshd.exe"), time.Unix(1001, 0)
	if err := errors.Join(os.WriteFile(name, []byte("bad"), 0o700), os.Chtimes(name, written, written)); err != nil {
		t.Fatal(err)
	}
	if _, err := asSSHD(self, own); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(name); string(got) != "two" {
		t.Errorf("it kept %q", got)
	}
	if left, _ := os.ReadDir(own); len(left) != 1 {
		t.Errorf("files beside the copy: %v", left)
	}
}
