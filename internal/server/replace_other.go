//go:build !unix

package server

import (
	"os"
	"os/exec"
)

// replaceProcess starts another one and ends this one.
func replaceProcess(exe string, args, env []string) error {
	cmd := exec.Command(exe, args[1:]...) //nolint:gosec // G204: our own program, as it was started
	cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr = env, os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	os.Exit(0)
	return nil
}
