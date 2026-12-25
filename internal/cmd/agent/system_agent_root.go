//go:build linux || darwin

package agent

import (
	"fmt"
	"os"
)

// agentOfRoot is the agent pid, seen by this user.
func agentOfRoot(pid int) systemAgent {
	return systemAgent{who: fmt.Sprintf("of root (pid %d)", pid), how: "as root, for example in a shell started with \"sudo -i\""}
}

// agentsOfRoot are those of the processes pids, seen by root, that have a data
// directory. dirOf is that directory, "" if there is none or it is not known.
func agentsOfRoot(pids []int, dirOf func(pid int) string) (all []systemAgent) {
	for _, pid := range pids {
		dir := dirOf(pid)
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() || pid == os.Getpid() || pid == os.Getppid() {
			continue // the parent is this program before --detach
		}
		a := agentOfRoot(pid)
		a.dir = dir
		all = append(all, a)
	}
	return all
}
