package plugin

import (
	"io"
	"sync"
)

// terminal is a ptyproc.Terminal.
type terminal interface {
	io.ReadWriteCloser
	Resize(cols, rows uint16) error
	Pid() int
	InFront() (pid int, ok bool)
	Kill() error
	Wait() (int, error)
	CloseAfterDrain(readerDone <-chan struct{}) error
}

// terminals are the open terminals by the process that was started in each.
var terminals = struct {
	sync.Mutex
	open map[int]terminal
}{open: map[int]terminal{}}

func noteTerminal(t terminal) {
	terminals.Lock()
	defer terminals.Unlock()
	terminals.open[t.Pid()] = t
}

func forgetTerminal(t terminal) {
	terminals.Lock()
	defer terminals.Unlock()
	if terminals.open[t.Pid()] == t {
		delete(terminals.open, t.Pid())
	}
}

// InFront is the process in front of the terminal that began with the process
// pid: a shell at its prompt, or what runs in it. Where the system does not say,
// it is pid. known is false for a process that has no terminal of this agent.
func InFront(pid int) (front int, known bool) {
	terminals.Lock()
	defer terminals.Unlock()
	t, known := terminals.open[pid]
	if !known {
		return 0, false
	}
	if front, ok := t.InFront(); ok {
		return front, true
	}
	return pid, true
}
