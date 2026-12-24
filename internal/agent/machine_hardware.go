package agent

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	hostinfo "github.com/shirou/gopsutil/v4/host"

	"github.com/WangYihang/Platypus/internal/hardwareid"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Why there are no values, in MachineHardware.missing.
const (
	hardwareContainer    = "container"
	hardwareNoPermission = "no_permission"
	hardwareNone         = "none"
)

var machineHardware struct {
	sync.Mutex
	known *v2pb.MachineHardware
}

// MachineHardware returns what the firmware tells of the machine, read once.
// The server decides what counts of it.
func MachineHardware(ctx context.Context) *v2pb.MachineHardware {
	machineHardware.Lock()
	defer machineHardware.Unlock()
	if machineHardware.known == nil {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		hw := collectHardware(ctx)
		if ctx.Err() != nil {
			// Perhaps incomplete: next time again.
			return hw
		}
		machineHardware.known = hw
	}
	return machineHardware.known
}

func collectHardware(ctx context.Context) *v2pb.MachineHardware {
	// Root in a container reads the values of the machine below.
	if _, yes := DetectContainer("/"); yes || jailed() {
		return &v2pb.MachineHardware{Missing: hardwareContainer}
	}
	system, role, _ := hostinfo.VirtualizationWithContext(ctx)
	if role == "guest" && classifyVirt(system) == "container" {
		return &v2pb.MachineHardware{Missing: hardwareContainer}
	}
	hw := readHardware(ctx)
	// gopsutil knows no virtual machines on Windows.
	hw.Virtual = hw.Virtual || role == "guest" && classifyVirt(system) == "vm" || hardwareid.IsVirtual(hw.Vendor+" "+hw.Model)
	switch {
	case hw.Uuid != "" || hw.Serial != "":
		hw.Missing = ""
	case hw.Missing == "":
		hw.Missing = hardwareNone
	}
	return hw
}

// sysfsHardware reads what Linux has of the firmware below root, "/" but in
// tests. Only root may read the UUID and the serial number.
func sysfsHardware(root string) *v2pb.MachineHardware {
	hw := &v2pb.MachineHardware{}
	read := func(path string) string {
		b, err := os.ReadFile(filepath.Join(root, "sys", path))
		if errors.Is(err, fs.ErrPermission) {
			hw.Missing = hardwareNoPermission
		}
		return strings.TrimSpace(strings.TrimRight(string(b), "\x00"))
	}
	hw.Uuid, hw.Serial = read("class/dmi/id/product_uuid"), read("class/dmi/id/product_serial")
	hw.Vendor, hw.Model = read("class/dmi/id/sys_vendor"), read("class/dmi/id/product_name")
	if hw.Model == "" && hw.Missing == "" {
		// Boards without SMBIOS, as most with ARM.
		hw.Serial, hw.Model = read("firmware/devicetree/base/serial-number"), read("firmware/devicetree/base/model")
	}
	return hw
}
