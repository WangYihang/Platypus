//go:build !linux

package plugin

// inOwnProc is for runas.User.Do, which works only on Linux.
func inOwnProc(string) bool { return false }
