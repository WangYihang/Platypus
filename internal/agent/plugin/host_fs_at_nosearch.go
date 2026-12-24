//go:build !linux && !windows && !darwin && !freebsd

package plugin

import (
	"time"

	"golang.org/x/sys/unix"
)

// dirSearchFlag: x/sys has no O_SEARCH here, so every directory on the
// way to a file must be readable.
const dirSearchFlag = unix.O_RDONLY

// readWait: see host_fs_at_linux.go. kqueue takes every file, and a deadline
// would end long reads of ordinary ones.
const readWait time.Duration = 0
