//go:build windows

package plugin

import (
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"golang.org/x/sys/windows"

	"github.com/WangYihang/Platypus/internal/agent/ptyproc"
)

// runTree is cmd.Run, except that the end of cmd's context kills what the
// command started too, not only the command. The job object is for that
// alone: a command that ends by itself may leave children behind.
func runTree(cmd *exec.Cmd) error {
	if line, ok := cmdExeLine(cmd.Args); ok {
		cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: line}
	}
	var (
		mu  sync.Mutex // Cancel may come before the job is there
		job windows.Handle
	)
	cmd.Cancel = func() error {
		mu.Lock()
		defer mu.Unlock()
		if job != 0 {
			return windows.TerminateJobObject(job, 1)
		}
		return cmd.Process.Kill()
	}
	mu.Lock()
	err := cmd.Start()
	if err == nil {
		// Without a job, Cancel kills the command alone.
		_ = cmd.Process.WithHandle(func(h uintptr) { job = ptyproc.NewJob(windows.Handle(h), 0) })
	}
	mu.Unlock()
	if err != nil {
		return err
	}
	err = cmd.Wait()
	mu.Lock()
	defer mu.Unlock()
	if job != 0 {
		_ = windows.CloseHandle(job)
	}
	job = 0
	return err
}

// cmdExeLine is the command line for `cmd /c <line>`. cmd.exe does not
// know the \" that Go escapes quotes with; with /s it takes everything
// between the outer quotes as it is.
func cmdExeLine(args []string) (string, bool) {
	if len(args) != 3 || !strings.EqualFold(args[1], "/c") {
		return "", false
	}
	name := strings.ToLower(filepath.Base(args[0]))
	if strings.TrimSuffix(name, ".exe") != "cmd" {
		return "", false
	}
	return `cmd /s /c "` + args[2] + `"`, true
}
