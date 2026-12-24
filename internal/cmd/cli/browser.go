package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// openBrowser opens a page in the browser of this computer. It is false where
// nobody would see that: over SSH, or without a desktop.
func openBrowser(page string) bool {
	if os.Getenv("SSH_CONNECTION") != "" {
		return false
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		if _, err := os.Stat(filepath.Join(os.Getenv("SystemRoot"), "System32", "url.dll")); err != nil { //nolint:gosec // G703: a folder of the system
			return false // a Server Core has none, nor a browser, and would show an error
		}
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", page) //nolint:gosec,noctx // G204: no shell; it outlives the command
	case "darwin":
		cmd = exec.Command("open", page) //nolint:gosec,noctx // as above
	default:
		if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
			return false
		}
		cmd = exec.Command("xdg-open", page) //nolint:gosec,noctx // as above
	}
	if cmd.Start() != nil {
		return false
	}
	go func() { _ = cmd.Wait() }()
	return true
}
