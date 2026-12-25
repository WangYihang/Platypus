//go:build !linux && !windows

package plugin

import (
	"os"

	"golang.org/x/sys/unix"
)

// linkAt reads the link called name in dirfd, and says whose it is. There is no
// way here to hold a link, so it is an error if the name gets another one.
func linkAt(dirfd int, name string) (st unix.Stat_t, target string, err error) {
	before, err := lstatAt(dirfd, name)
	if err != nil {
		return st, "", err
	}
	if target, err = readlinkAt(dirfd, name); err != nil {
		return st, "", err
	}
	after, err := lstatAt(dirfd, name)
	if err == nil && (before.st.Dev != after.st.Dev || before.st.Ino != after.st.Ino || before.st.Uid != after.st.Uid) {
		err = unix.ELOOP
	}
	return before.st, target, err
}

// chmodAt changes the mode of name in dirfd without following a link.
func chmodAt(dirfd int, name string, mode os.FileMode) error {
	return unix.Fchmodat(dirfd, name, posixMode(mode), unix.AT_SYMLINK_NOFOLLOW)
}
