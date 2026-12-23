package plugin

import "io"

// ptySession is a process on a terminal: creack/pty on Unix, ConPTY on
// Windows. On Windows the output stays open after the exit, so call Close
// after Wait to end a Read.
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
