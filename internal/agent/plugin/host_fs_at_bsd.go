//go:build !linux && !windows

package plugin

import (
	"os"

	"golang.org/x/sys/unix"
)

// chmodAt changes the mode of name in dirfd without following a link.
func chmodAt(dirfd int, name string, mode os.FileMode) error {
	return unix.Fchmodat(dirfd, name, posixMode(mode), unix.AT_SYMLINK_NOFOLLOW)
}
