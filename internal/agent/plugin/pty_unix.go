//go:build !windows

package plugin

import (
	"os"
	"os/exec"

	"github.com/creack/pty"
)

// unixPTY wraps a creack/pty master and the exec.Cmd it started.
type unixPTY struct {
	cmd  *exec.Cmd
	ptmx *os.File
}

// startPTY starts cmd attached to a new pseudo-terminal of the given size.
func startPTY(cmd *exec.Cmd, cols, rows uint16) (ptySession, error) {
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: cols, Rows: rows})
	if err != nil {
		return nil, err
	}
	return &unixPTY{cmd: cmd, ptmx: ptmx}, nil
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
