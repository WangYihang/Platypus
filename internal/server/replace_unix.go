//go:build unix

package server

import "syscall"

// replaceProcess keeps the process id, which systemd and a container watch.
func replaceProcess(exe string, args, env []string) error {
	return syscall.Exec(exe, args, env) //nolint:gosec // G204: our own program, as it was started
}
