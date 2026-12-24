package agent

import (
	"os"
	"runtime"
	"strings"

	hostinfo "github.com/shirou/gopsutil/v4/host"
)

// MachineID returns the id that the host's page shows, or "" without one. On
// Linux that is the file the sys-info plugin reads; as root, gopsutil would
// return the id of the hardware.
func MachineID() string {
	if runtime.GOOS != "linux" {
		id, _ := hostinfo.HostID()
		return id
	}
	b, _ := os.ReadFile("/etc/machine-id")
	return strings.TrimSpace(string(b))
}
