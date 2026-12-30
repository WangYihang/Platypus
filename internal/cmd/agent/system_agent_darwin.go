package agent

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// agentsOfSystem are the agents of root that run here.
func agentsOfSystem() []systemAgent {
	var pids []int
	procs, _ := unix.SysctlKinfoProcSlice("kern.proc.uid", 0) // needs no rights
	for i := range procs {
		// At most 16 bytes of its name.
		if name := unix.ByteSliceToString(procs[i].Proc.P_comm[:]); strings.HasPrefix(name, "platypus-agent") {
			pids = append(pids, int(procs[i].Proc.P_pid))
		}
	}
	if os.Geteuid() == 0 {
		return agentsOfRoot(pids, runningDataDir)
	}
	if len(pids) == 0 {
		return nil
	}
	return []systemAgent{agentOfRoot(pids[0])}
}

// runningDataDir is the data directory of the agent pid, "" if it is not known.
func runningDataDir(pid int) string {
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return ""
	}
	args, environ, ok := splitProcArgs(raw)
	if !ok {
		return ""
	}
	dir := dataDirOf(args, environ)
	if dir != "" && !filepath.IsAbs(dir) {
		dir = filepath.Join("/", dir) // where launchd starts it
	}
	return dir
}

// dirOfAgent is the data directory of the agent pid, "" if it is another
// program or what it runs with cannot be read.
func dirOfAgent(pid int) string {
	proc, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || !strings.HasPrefix(unix.ByteSliceToString(proc.Proc.P_comm[:]), "platypus-agent") {
		return ""
	}
	return runningDataDir(pid)
}
