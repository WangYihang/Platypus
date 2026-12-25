// Package diskfree is how much room the server's own disks have.
package diskfree

import (
	"errors"
	"io/fs"
	"path/filepath"

	"github.com/shirou/gopsutil/v4/disk"
)

// Room is of the file system that a directory is on.
type Room struct {
	Free, Total uint64
	// Device is the same for directories on the same file system.
	Device string
}

// Of is for dir, or the nearest directory above it that exists.
func Of(dir string) (Room, error) {
	for {
		u, err := disk.Usage(dir)
		if err == nil {
			return Room{Free: u.Free, Total: u.Total, Device: device(dir)}, nil
		}
		up := filepath.Dir(dir)
		if !errors.Is(err, fs.ErrNotExist) || up == dir {
			return Room{}, err
		}
		dir = up
	}
}
