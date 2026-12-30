package agent

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// agentsOfSystem are the agents of root that run here.
func agentsOfSystem() []systemAgent {
	pids := rootAgentPIDs("/proc")
	if os.Geteuid() == 0 {
		return agentsOfRoot(pids, func(pid int) string { return runningDataDir("/proc", pid) })
	}
	if len(pids) == 0 {
		return nil
	}
	return []systemAgent{agentOfRoot(pids[0])}
}

// runningDataDir is the data directory of the agent pid, "" if it is not known.
func runningDataDir(procDir string, pid int) string {
	proc := filepath.Join(procDir, strconv.Itoa(pid))
	dir, ok := procDataDir(proc)
	if !ok || dir == "" || filepath.IsAbs(dir) {
		return dir
	}
	cwd, err := os.Readlink(filepath.Join(proc, "cwd"))
	if err != nil {
		return ""
	}
	return filepath.Join(cwd, dir)
}

// rootAgentPIDs finds the agents of root in procDir, none if the system hides
// the processes of others. One in a container is another host.
func rootAgentPIDs(procDir string) (pids []int) {
	procs, _ := os.ReadDir(procDir)
	for _, p := range procs {
		pid, err := strconv.Atoi(p.Name())
		if err != nil {
			continue
		}
		proc := filepath.Join(procDir, p.Name())
		// Not its exe, which others may not read. A dead process has no cmdline.
		args, err := procStrings(proc, "cmdline")
		if err != nil || !strings.HasPrefix(filepath.Base(args[0]), "platypus-agent") {
			continue
		}
		if uid, ok := procUID(proc); ok && uid == "0" && !inContainer(proc) {
			pids = append(pids, pid)
		}
	}
	return pids
}

// inContainer reports whether the process at proc has a pid of its own in a
// namespace below this one.
func inContainer(proc string) bool {
	status, _ := os.ReadFile(filepath.Join(proc, "status"))
	_, rest, _ := strings.Cut(string(status), "\nNSpid:")
	line, _, _ := strings.Cut(rest, "\n")
	return len(strings.Fields(line)) > 1
}

// dirOfAgent is the data directory of the agent pid, "" if it is another
// program or what it runs with cannot be read.
func dirOfAgent(pid int) string {
	exe, err := os.Readlink(filepath.Join("/proc", strconv.Itoa(pid), "exe"))
	if err != nil || !strings.HasPrefix(filepath.Base(exe), "platypus-agent") {
		return ""
	}
	return runningDataDir("/proc", pid)
}
