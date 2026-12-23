//go:build !linux && !windows && !darwin && !freebsd

package plugin

import "golang.org/x/sys/unix"

// dirSearchFlag: x/sys has no O_SEARCH here, so every directory on the
// way to a file must be readable.
const dirSearchFlag = unix.O_RDONLY
