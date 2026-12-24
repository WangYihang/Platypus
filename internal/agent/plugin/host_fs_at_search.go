//go:build darwin || freebsd

package plugin

import (
	"time"

	"golang.org/x/sys/unix"
)

// dirSearchFlag opens a directory for lookups below it only, which needs
// no read permission on it.
const dirSearchFlag = unix.O_SEARCH

// readWait: see host_fs_at_linux.go. kqueue takes every file, and a deadline
// would end long reads of ordinary ones.
const readWait time.Duration = 0
