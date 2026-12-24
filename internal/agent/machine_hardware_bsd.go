//go:build freebsd || openbsd || netbsd

package agent

import (
	"context"
	"os/exec"
	"runtime"
	"strings"

	"golang.org/x/sys/unix"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Where the systems keep the UUID, the serial number, the vendor and the model.
var hardwareNames = map[string][4]string{
	"freebsd": {"smbios.system.uuid", "smbios.system.serial", "smbios.system.maker", "smbios.system.product"},
	"openbsd": {"hw.uuid", "hw.serialno", "hw.vendor", "hw.product"},
	"netbsd":  {"machdep.dmi.system-uuid", "machdep.dmi.system-serial", "machdep.dmi.system-vendor", "machdep.dmi.system-product"},
}

func readHardware(ctx context.Context) *v2pb.MachineHardware {
	read := func(name string) string {
		if runtime.GOOS == "freebsd" {
			out, _ := exec.CommandContext(ctx, "/bin/kenv", "-q", name).Output() //nolint:gosec // G204: a name from above
			return strings.TrimSpace(string(out))
		}
		v, _ := unix.Sysctl(name)
		return v
	}
	n := hardwareNames[runtime.GOOS]
	return &v2pb.MachineHardware{Uuid: read(n[0]), Serial: read(n[1]), Vendor: read(n[2]), Model: read(n[3])}
}

// jailed: a jail of FreeBSD reads the values of the machine below.
func jailed() bool {
	if runtime.GOOS != "freebsd" {
		return false
	}
	n, err := unix.SysctlUint32("security.jail.jailed")
	return err == nil && n != 0
}
