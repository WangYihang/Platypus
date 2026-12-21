//go:build windows

package plugin

import "io/fs"

// fileOwner: Windows files have no POSIX owner; host_fs_stat and
// listdir entries omit uid and gid there.
func fileOwner(fs.FileInfo) (uid, gid uint32, ok bool) { return 0, 0, false }
