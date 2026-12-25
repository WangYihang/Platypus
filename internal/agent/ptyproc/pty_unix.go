//go:build !windows

package ptyproc

import (
	"os"
	"os/exec"
	"strings"
	"syscall"

	"github.com/creack/pty"

	"github.com/WangYihang/Platypus/internal/agent/runas"
)

// unixPTY wraps a creack/pty master and the exec.Cmd it started.
type unixPTY struct {
	cmd  *exec.Cmd
	ptmx *os.File
}

// Start starts cmd attached to a new pseudo-terminal of the given size,
// which belongs to u, or to the agent if u is nil.
func Start(cmd *exec.Cmd, u *runas.User, cols, rows uint16) (Session, error) {
	cmd.Env = withTerm(cmd.Environ())
	ptmx, tty, err := pty.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tty.Close() }()
	if err := startOn(cmd, u, ptmx, tty, &pty.Winsize{Cols: cols, Rows: rows}); err != nil {
		_ = ptmx.Close()
		return nil, err
	}
	return &unixPTY{cmd: cmd, ptmx: ptmx}, nil
}

func startOn(cmd *exec.Cmd, u *runas.User, ptmx, tty *os.File, size *pty.Winsize) error {
	if err := pty.Setsize(ptmx, size); err != nil {
		return err
	}
	if u != nil {
		if err := u.OwnTerminal(tty); err != nil {
			return err
		}
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setsid, cmd.SysProcAttr.Setctty = true, true
	cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
	return cmd.Start()
}

// withTerm adds the terminal the web UI is (xterm.js) to env unless it names
// one: an agent started by systemd or in a container has none, and without
// it clear, less and editors fail.
func withTerm(env []string) []string {
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "TERM="); ok && v != "" {
			return env
		}
	}
	return append(env, "TERM=xterm-256color")
}

func (u *unixPTY) Read(b []byte) (int, error)  { return u.ptmx.Read(b) }
func (u *unixPTY) Write(b []byte) (int, error) { return u.ptmx.Write(b) }
func (u *unixPTY) Close() error                { return u.ptmx.Close() }
func (u *unixPTY) Pid() int                    { return u.cmd.Process.Pid }
func (u *unixPTY) Kill() error                 { return u.cmd.Process.Kill() }

func (u *unixPTY) Resize(cols, rows uint16) error {
	return pty.Setsize(u.ptmx, &pty.Winsize{Cols: cols, Rows: rows})
}

func (u *unixPTY) Wait() (int32, error) {
	err := u.cmd.Wait()
	if u.cmd.ProcessState == nil {
		return -1, err
	}
	return int32(u.cmd.ProcessState.ExitCode()), err //nolint:gosec // G115: 0 to 255, or -1
}
