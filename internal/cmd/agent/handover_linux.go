package agent

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
)

// startedDetached reports whether the process pid is an agent that --detach put
// into the background. Only its own user and root can read that.
func startedDetached(pid int) bool {
	env, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "environ"))
	return err == nil && bytes.Contains(append([]byte{0}, env...), []byte("\x00"+daemonChildEnv+"=1\x00"))
}
