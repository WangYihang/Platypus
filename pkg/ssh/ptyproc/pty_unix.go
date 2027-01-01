//go:build !windows

package ptyproc

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

// terminal wraps a creack/pty master and the exec.Cmd it started.
type terminal struct {
	cmd  *exec.Cmd
	ptmx *os.File
}

func start(cmd *exec.Cmd, o Options) (*terminal, error) {
	cmd.Env = withTerm(cmd.Environ())
	ptmx, tty, err := pty.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tty.Close() }()
	if err := startOn(cmd, o, ptmx, tty); err != nil {
		_ = ptmx.Close()
		return nil, err
	}
	return &terminal{cmd: cmd, ptmx: ptmx}, nil
}

func startOn(cmd *exec.Cmd, o Options, ptmx, tty *os.File) error {
	if err := setSize(ptmx, o.Cols, o.Rows); err != nil {
		return err
	}
	if o.Prepare != nil {
		if err := o.Prepare(tty); err != nil {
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

// withTerm adds the usual kind of terminal to env unless it names one: a program
// started by systemd or in a container has none, and without it clear, less
// and editors fail.
func withTerm(env []string) []string {
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "TERM="); ok && v != "" {
			return env
		}
	}
	return append(env, "TERM=xterm-256color")
}

func (u *terminal) Read(b []byte) (int, error)  { return u.ptmx.Read(b) }
func (u *terminal) Write(b []byte) (int, error) { return u.ptmx.Write(b) }
func (u *terminal) Close() error                { return u.ptmx.Close() }
func (u *terminal) Pid() int                    { return u.cmd.Process.Pid }
func (u *terminal) Kill() error                 { return u.cmd.Process.Kill() }

func (u *terminal) Resize(cols, rows uint16) error { return setSize(u.ptmx, cols, rows) }

// setSize is not pty.Setsize, which takes the number of the file: after a Close
// that may be another one's.
func setSize(ptmx *os.File, cols, rows uint16) error {
	conn, err := ptmx.SyscallConn()
	if err != nil {
		return err
	}
	var failed error
	err = conn.Control(func(fd uintptr) {
		failed = unix.IoctlSetWinsize(int(fd), unix.TIOCSWINSZ, &unix.Winsize{Col: cols, Row: rows}) //nolint:gosec // G115: the number of a file
	})
	return errors.Join(err, failed)
}

func (u *terminal) Wait() (int, error) {
	err := u.cmd.Wait()
	if u.cmd.ProcessState == nil {
		return -1, err
	}
	return u.cmd.ProcessState.ExitCode(), err
}
