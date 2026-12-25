package plugin

import (
	"sync"

	"github.com/WangYihang/Platypus/internal/agent/ptyproc"
)

// terminals are the open terminals by the process that was started in each.
var terminals = struct {
	sync.Mutex
	open map[int]ptyproc.Session
}{open: map[int]ptyproc.Session{}}

func noteTerminal(t ptyproc.Session) {
	terminals.Lock()
	defer terminals.Unlock()
	terminals.open[t.Pid()] = t
}

func forgetTerminal(t ptyproc.Session) {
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
	if f, ok := t.(interface{ InFront() int }); ok {
		return f.InFront(), true
	}
	return pid, true
}
