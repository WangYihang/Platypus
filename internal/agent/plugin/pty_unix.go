//go:build !windows

package plugin

import (
	"os"
	"os/exec"
	"strings"

	"github.com/creack/pty"
)

// unixPTY wraps a creack/pty master and the exec.Cmd it started.
type unixPTY struct {
	cmd  *exec.Cmd
	ptmx *os.File
}

// startPTY starts cmd attached to a new pseudo-terminal of the given size.
func startPTY(cmd *exec.Cmd, cols, rows uint16) (ptySession, error) {
	cmd.Env = withTerm(cmd.Environ())
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: cols, Rows: rows})
	if err != nil {
		return nil, err
	}
	return &unixPTY{cmd: cmd, ptmx: ptmx}, nil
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
	return waitInfoFor(u.cmd, err).GetCode(), err
}
