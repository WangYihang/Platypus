//go:build !windows

package plugin

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"syscall"
)

// openNoFollow makes an open fail when the last component is a symlink.
const openNoFollow = syscall.O_NOFOLLOW

// fileID names the file itself, whatever its path: its inode. Without
// the device, whose number can change when the host restarts. "" where
// the number says nothing.
func fileID(path string, info fs.FileInfo) string {
	if st, ok := info.Sys().(*syscall.Stat_t); ok && stableInodes(path) {
		return fmt.Sprint(st.Ino)
	}
	return ""
}

// diskOf names the file system that dir is on.
func diskOf(dir string) string {
	info, err := os.Stat(dir)
	if err != nil {
		return ""
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return fmt.Sprint(st.Dev)
	}
	return ""
}

func isDiskFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT)
}

// syncDir makes a rename in dir last through a power loss. Best effort:
// some file systems cannot flush a directory.
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}
