package plugin

import "golang.org/x/sys/unix"

// inFront is 0 if nothing is in front, as while a shell ends.
func (u *unixPTY) inFront() (front int) {
	conn, err := u.ptmx.SyscallConn()
	if err != nil {
		return 0
	}
	// Not after a Close: the number of the file may be another one's then.
	_ = conn.Control(func(fd uintptr) {
		if n, err := unix.IoctlGetInt(int(fd), unix.TIOCGPGRP); err == nil {
			front = n
		}
	})
	return front
}
