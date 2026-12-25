package plugin

import (
	"os"
	"strconv"
	"time"

	"golang.org/x/sys/unix"
)

// dirSearchFlag opens a directory for lookups below it only, which needs
// no read permission on it.
const dirSearchFlag = unix.O_PATH

// readWait limits the reads of files that make a reader wait for data, though
// they are regular ones: /proc/kmsg, trace_pipe. Others do not know a deadline.
var readWait = 10 * time.Second

// linkAt reads the link called name in dirfd, and says whose it is. Both are of
// the same link, whatever happens to the name.
func linkAt(dirfd int, name string) (st unix.Stat_t, target string, err error) {
	fd, err := openatRetry(dirfd, name, unix.O_PATH|unix.O_NOFOLLOW, 0)
	if err != nil {
		return st, "", err
	}
	defer unix.Close(fd)
	if err = unix.Fstat(fd, &st); err == nil {
		target, err = readlinkAt(fd, "")
	}
	return st, target, err
}

// chmodAt changes the mode of name in dirfd and refuses a link.
// fchmodat takes AT_SYMLINK_NOFOLLOW only from Linux 6.6 on, and
// fchmod needs a file opened for reading or writing, so this goes
// through the /proc link of an O_PATH descriptor.
func chmodAt(dirfd int, name string, mode os.FileMode) error {
	fd, err := openatRetry(dirfd, name, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return err
	}
	if st.Mode&unix.S_IFMT == unix.S_IFLNK {
		return unix.ELOOP
	}
	return unix.Chmod("/proc/self/fd/"+strconv.Itoa(fd), posixMode(mode))
}
