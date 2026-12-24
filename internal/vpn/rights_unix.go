//go:build unix

package vpn

import (
	"errors"
	"os"
	"strconv"
	"syscall"
)

func checkRights() error {
	if os.Geteuid() != 0 {
		return errors.New("--vpn needs root to make the network card; start the command with: sudo --preserve-env=PLATYPUS_TOKEN,PLATYPUS_SERVER")
	}
	return nil
}

// DropRights makes the process that of the user who called sudo, for good.
// Without sudo it changes nothing.
func DropRights() error {
	uid, err := strconv.Atoi(os.Getenv("SUDO_UID"))
	gid, gidErr := strconv.Atoi(os.Getenv("SUDO_GID"))
	if err != nil || gidErr != nil || uid <= 0 {
		return nil
	}
	return errors.Join(syscall.Setgroups([]int{gid}), syscall.Setgid(gid), syscall.Setuid(uid))
}
