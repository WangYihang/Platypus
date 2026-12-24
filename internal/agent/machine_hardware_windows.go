package agent

import (
	"context"
	"unsafe"

	"golang.org/x/sys/windows"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

var getSystemFirmwareTable = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetSystemFirmwareTable")

// readHardware reads the table of the firmware: WMI has the same values and
// takes seconds.
func readHardware(context.Context) *v2pb.MachineHardware {
	const rsmb = 'R'<<24 | 'S'<<16 | 'M'<<8 | 'B'
	if getSystemFirmwareTable.Find() != nil {
		return &v2pb.MachineHardware{}
	}
	size, _, _ := getSystemFirmwareTable.Call(rsmb, 0, 0, 0)
	if size == 0 || size > 1<<20 {
		return &v2pb.MachineHardware{}
	}
	buf := make([]byte, size)
	n, _, _ := getSystemFirmwareTable.Call(rsmb, 0, uintptr(unsafe.Pointer(&buf[0])), size)
	// In front of the table are its version and length.
	const header = 8
	if n < header || n > size {
		return &v2pb.MachineHardware{}
	}
	return parseSMBIOS(buf[header:n])
}

func jailed() bool { return false }
