package plugin

import "sync"

// terminals are the open terminals by the process that was started in each.
var terminals = struct {
	sync.Mutex
	open map[int]ptySession
}{open: map[int]ptySession{}}

func noteTerminal(t ptySession) {
	terminals.Lock()
	defer terminals.Unlock()
	terminals.open[t.Pid()] = t
}

func forgetTerminal(t ptySession) {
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
	if f, ok := t.(interface{ inFront() int }); ok {
		return f.inFront(), true
	}
	return pid, true
}
