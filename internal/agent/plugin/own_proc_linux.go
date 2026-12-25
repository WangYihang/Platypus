package plugin

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// inOwnProc says whether path is in the entry of the agent's process, or of one
// of its threads, in a /proc, wherever that is mounted.
func inOwnProc(path string) bool {
	for dir := path; dir != "/" && dir != "."; dir = filepath.Dir(dir) {
		if _, err := strconv.ParseUint(filepath.Base(dir), 10, 32); err != nil {
			continue
		}
		var st unix.Statfs_t
		if unix.Statfs(dir, &st) != nil || uint32(st.Type) != unix.PROC_SUPER_MAGIC { //nolint:gosec,unconvert // the type differs between architectures
			continue
		}
		status, err := os.ReadFile(filepath.Join(dir, "status"))
		if err == nil && processOf(string(status)) == os.Getpid() {
			return true
		}
	}
	return false
}

// processOf is the process of a thread in the words of its status file. NStgid
// has the number in each PID namespace, the thread's own last; kernels before
// 4.1 have only Tgid.
func processOf(status string) int {
	pid := 0
	for line := range strings.Lines(status) {
		name, value, _ := strings.Cut(line, ":")
		if f := strings.Fields(value); len(f) > 0 && (name == "NStgid" || name == "Tgid") {
			if n, err := strconv.Atoi(f[len(f)-1]); err == nil {
				pid = n
			}
		}
	}
	return pid
}
