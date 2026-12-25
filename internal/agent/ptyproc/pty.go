// Package ptyproc runs a program on a terminal of its own, for the terminals of
// plugins and of SSH.
package ptyproc

import (
	"io"
	"time"
)

// Session is a process on a terminal: creack/pty on Unix, ConPTY on
// Windows. On Windows the output stays open after the exit, so call Close
// after Wait to end a Read.
type Session interface {
	io.ReadWriteCloser
	// Resize sets the terminal size in character cells.
	Resize(cols, rows uint16) error
	// Pid is the child's OS process id.
	Pid() int
	// Kill terminates the child (on Windows, its whole process tree).
	Kill() error
	// Wait blocks until the child exits and returns its exit code;
	// -1 when the code is unknown.
	Wait() (int32, error)
}

// drainGrace is how long the reader may drain the terminal after the program
// has ended, before that is closed.
const drainGrace = 300 * time.Millisecond

// CloseAfterDrain closes s once the program has ended, and first gives its
// reader a moment: on Unix, closing the master discards unread output. On
// Windows the reader ends only after Close, so this waits for the whole
// moment.
func CloseAfterDrain(s Session, readerDone <-chan struct{}) error {
	select {
	case <-readerDone:
	case <-time.After(drainGrace):
	}
	return s.Close()
}
