package ptyproc

import "golang.org/x/sys/unix"

// InFront is the process in front of the terminal, 0 if nothing is in front, as while a shell ends.
func (u *unixPTY) InFront() (front int) {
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
