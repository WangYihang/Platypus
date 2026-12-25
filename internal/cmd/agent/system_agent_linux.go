package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// agentOfSystem says which agent of root runs here and what to do, "" if none
// does or this process is root's.
func agentOfSystem() (who, how string) {
	if os.Geteuid() == 0 {
		return "", ""
	}
	pid := rootAgentPID("/proc")
	if pid == 0 {
		return "", ""
	}
	return fmt.Sprintf("of root (pid %d)", pid), "Run a new install command as root, for example in a shell started with \"sudo -i\""
}

// rootAgentPID finds an agent of root in procDir, 0 if there is none or if the
// system hides the processes of others. One in a container is another host.
func rootAgentPID(procDir string) int {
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
			return pid
		}
	}
	return 0
}

// inContainer reports whether the process at proc has a pid of its own in a
// namespace below this one.
func inContainer(proc string) bool {
	status, _ := os.ReadFile(filepath.Join(proc, "status"))
	_, rest, _ := strings.Cut(string(status), "\nNSpid:")
	line, _, _ := strings.Cut(rest, "\n")
	return len(strings.Fields(line)) > 1
}
