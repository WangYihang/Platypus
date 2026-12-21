package plugin

import "io"

// ptySession is a child process attached to a pseudo-terminal. The
// relay only needs these few operations, so each platform implements
// them over its native API: creack/pty on Unix (pty_unix.go), ConPTY
// on Windows (pty_windows.go).
//
// Reads return the terminal's output until Close; on Windows the
// output stream stays open after the child exits, so callers must
// Close after Wait to unblock a pending Read.
type ptySession interface {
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
