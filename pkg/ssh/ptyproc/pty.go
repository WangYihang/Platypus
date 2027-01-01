// Package ptyproc runs a program on a terminal of its own: a pseudo-terminal on
// Unix, ConPTY on Windows 10 1809, Server 2019 and newer.
package ptyproc

import (
	"os"
	"os/exec"
	"time"
)

// Options say how Start opens the terminal.
type Options struct {
	// Cols and Rows are its size in characters.
	Cols, Rows uint16
	// Prepare, if not nil, gets the terminal before the program starts on it, for
	// example to give it to the user that the program will run as. An error
	// stops the start. It is not called on Windows, where a terminal is no file.
	Prepare func(tty *os.File) error
}

// Terminal is a terminal and the program that was started on it. Use Read and
// Write for its picture and input, and call Wait once, then Close.
type Terminal struct{ t *terminal }

// Start starts cmd on a new terminal, in a session of its own. cmd must not have
// been started, and the caller uses Wait of the Terminal, not that of cmd. It
// sets TERM to xterm-256color if the environment of cmd has none (Unix). On
// Windows it takes Path, Args, Dir, Env and SysProcAttr.CmdLine of cmd, and
// cmd itself is never started.
func Start(cmd *exec.Cmd, o Options) (*Terminal, error) {
	t, err := start(cmd, o)
	if err != nil {
		return nil, err
	}
	return &Terminal{t}, nil
}

// Read reads what the program shows. On Unix it fails once the program and all
// others on the terminal have ended, on Windows only after Close.
func (t *Terminal) Read(p []byte) (int, error) { return t.t.Read(p) }

// Write types p.
func (t *Terminal) Write(p []byte) (int, error) { return t.t.Write(p) }

// Resize sets the size in characters.
func (t *Terminal) Resize(cols, rows uint16) error { return t.t.Resize(cols, rows) }

// Pid is the process ID of the program.
func (t *Terminal) Pid() int { return t.t.Pid() }

// InFront is the process in front of the terminal: a shell at its prompt, or what
// runs in it. It is 0 if nothing is in front, as while a shell ends. ok is false
// where the system does not say; only Linux does today.
func (t *Terminal) InFront() (pid int, ok bool) { return t.t.inFront() }

// Kill ends the program, on Windows with all that it started.
func (t *Terminal) Kill() error { return t.t.Kill() }

// Wait waits until the program has ended and returns its exit code, or -1 if it
// is unknown, as after a signal.
func (t *Terminal) Wait() (int, error) { return t.t.Wait() }

// Close closes the terminal. Output that was not read is lost on Unix. On
// Windows, what the program started and left behind ends too.
func (t *Terminal) Close() error { return t.t.Close() }

// drainGrace is how long the reader may drain the terminal after the program
// has ended, before that is closed.
const drainGrace = 300 * time.Millisecond

// CloseAfterDrain closes the terminal after the program has ended, and first
// gives its reader up to 300 ms to read the rest: on Unix, Close discards it. On
// Windows the reader ends only after Close, so this waits for the whole moment.
// readerDone is closed when the reader has ended.
func (t *Terminal) CloseAfterDrain(readerDone <-chan struct{}) error {
	select {
	case <-readerDone:
	case <-time.After(drainGrace):
	}
	return t.Close()
}
