//go:build darwin || freebsd

package plugin

import "golang.org/x/sys/unix"

// dirSearchFlag opens a directory for lookups below it only, which needs
// no read permission on it.
const dirSearchFlag = unix.O_SEARCH
