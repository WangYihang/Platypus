//go:build !windows

package plugin

import (
	"io/fs"
	"syscall"

	"golang.org/x/sys/unix"
)

// fileOwner returns info's owner uid and gid from the lstat it came
// from; ok is false when the platform did not report them.
func fileOwner(info fs.FileInfo) (uid, gid uint32, ok bool) {
	switch st := info.Sys().(type) {
	case *syscall.Stat_t:
		if st != nil {
			return st.Uid, st.Gid, true
		}
	case *unix.Stat_t: // from lstatAt
		return st.Uid, st.Gid, true
	}
	return 0, 0, false
}
