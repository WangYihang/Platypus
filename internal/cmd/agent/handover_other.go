//go:build !linux

package agent

// startedDetached: only Linux tells how another process was started.
func startedDetached(int) bool { return false }
