//go:build !linux

package plugin

import "os"

// takeAttrs: SELinux labels and POSIX ACLs are Linux only.
func takeAttrs(*os.File, string) error { return nil }

func stableInodes(string) bool { return true }
