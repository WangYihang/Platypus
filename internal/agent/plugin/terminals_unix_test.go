//go:build !windows

package plugin

import (
	"os/exec"
	"testing"

	"github.com/WangYihang/Platypus/internal/agent/ptyproc"
)

func startTerminal(t *testing.T) ptyproc.Session {
	t.Helper()
	s, err := ptyproc.Start(exec.Command("/bin/sh", "-c", "read line"), nil, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = s.Kill()
		_, _ = s.Wait()
		_ = s.Close()
	})
	return s
}

// InFront knows a terminal from its start until its end.
func TestInFront(t *testing.T) {
	s := startTerminal(t)
	if _, known := InFront(s.Pid()); known {
		t.Error("known before it was noted")
	}
	noteTerminal(s)
	if front, known := InFront(s.Pid()); !known || front != s.Pid() {
		t.Errorf("%d, %v, want %d", front, known, s.Pid())
	}
	forgetTerminal(s)
	if _, known := InFront(s.Pid()); known {
		t.Error("known after its end")
	}
}
