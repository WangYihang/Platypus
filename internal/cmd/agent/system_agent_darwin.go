package agent

import (
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// agentOfSystem says which agent of root runs here and what to do, "" if none
// does or this process is root's.
func agentOfSystem() (who, how string) {
	if os.Geteuid() == 0 {
		return "", ""
	}
	procs, _ := unix.SysctlKinfoProcSlice("kern.proc.uid", 0) // needs no rights
	for i := range procs {
		// At most 16 bytes of its name.
		if name := unix.ByteSliceToString(procs[i].Proc.P_comm[:]); strings.HasPrefix(name, "platypus-agent") {
			return agentOfRoot(int(procs[i].Proc.P_pid))
		}
	}
	return "", ""
}
