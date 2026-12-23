//go:build !linux

package plugin

import "os"

// takeAttrs: SELinux labels and POSIX ACLs are Linux only.
func takeAttrs(*os.File, *uploadDir, string) error { return nil }

func (*uploadDir) stableInodes() bool { return true }
