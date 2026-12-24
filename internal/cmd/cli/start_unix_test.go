//go:build !windows

package cli

import (
	"os"
	"os/exec"
	"testing"

	"github.com/creack/pty"
)

// A library that asks the terminal something at the start makes every command
// wait where nobody answers, and its answers may be typed on a host.
func TestStartAsksTheTerminalNothing(t *testing.T) {
	if os.Getenv("PLATYPUS_TEST_START") != "" {
		os.Exit(0) // all packages have started
	}
	program := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^"+t.Name()+"$") //nolint:gosec // G204: this test
	program.Env = append(os.Environ(), "PLATYPUS_TEST_START=1", "TERM=xterm-256color")
	screen, err := pty.Start(program)
	if err != nil {
		t.Skipf("no terminal here: %v", err)
	}
	defer func() { _ = screen.Close() }()
	buf := make([]byte, 256)
	if n, _ := screen.Read(buf); n > 0 {
		t.Errorf("it wrote %q", buf[:n])
	}
	if err := program.Wait(); err != nil {
		t.Error(err)
	}
}
