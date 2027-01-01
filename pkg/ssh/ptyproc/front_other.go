//go:build !linux

package ptyproc

func (*terminal) inFront() (int, bool) { return 0, false }
