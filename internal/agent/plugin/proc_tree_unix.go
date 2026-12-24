//go:build !windows

package plugin

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// runTree is cmd.Run, except that the end of cmd's context kills what the
// command started too, not only the command.
func runTree(cmd *exec.Cmd) error {
	if cmd.SysProcAttr == nil { // else a new session, which is a group too
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	return cmd.Run()
}
