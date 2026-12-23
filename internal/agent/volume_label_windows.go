package agent

import (
	"strings"

	"golang.org/x/sys/windows"
)

// volumeLabel is the name of the volume at a mount point, "" without one.
func volumeLabel(mountpoint string) string {
	root, err := windows.UTF16PtrFromString(strings.TrimSuffix(mountpoint, `\`) + `\`)
	if err != nil {
		return ""
	}
	name := make([]uint16, windows.MAX_PATH+1)
	if err := windows.GetVolumeInformation(root, &name[0], uint32(len(name)), nil, nil, nil, nil, 0); err != nil {
		return ""
	}
	return windows.UTF16ToString(name)
}
