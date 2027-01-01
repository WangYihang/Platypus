package ptyproc

import "golang.org/x/sys/unix"

func (u *terminal) inFront() (front int, ok bool) {
	conn, err := u.ptmx.SyscallConn()
	if err != nil {
		return 0, true
	}
	// Not after a Close: the number of the file may be another one's then.
	_ = conn.Control(func(fd uintptr) {
		if n, err := unix.IoctlGetInt(int(fd), unix.TIOCGPGRP); err == nil {
			front = n
		}
	})
	return front, true
}
