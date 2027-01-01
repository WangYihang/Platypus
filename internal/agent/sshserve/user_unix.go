//go:build !windows

package sshserve

import (
	"cmp"
	"errors"
	"os"
	"os/user"
	"strconv"
	"syscall"
)

// become makes this process the user with these ids: uid, gid and groups.
// Without any it stays who it is. The program is often root's alone
// (~/.platypus/agent/bin, 0700), so the agent cannot start it as the user.
func become(ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	n := make([]int, len(ids))
	for i, s := range ids {
		id, err := strconv.ParseUint(s, 10, 32)
		if err != nil || uint32(id) == ^uint32(0) {
			return errors.New("not an id: " + s)
		}
		n[i] = int(id)
	}
	if len(n) < 2 || n[0] == 0 {
		return errors.New("not a user")
	}
	uid, gid := n[0], n[1]
	if err := errors.Join(syscall.Setgroups(n[2:]), syscall.Setgid(gid), syscall.Setuid(uid)); err != nil {
		return err
	}
	if os.Getuid() != uid || os.Geteuid() != uid || os.Getgid() != gid || os.Getegid() != gid || syscall.Setuid(0) == nil {
		return errors.New("this process has rights of root left")
	}
	return nil
}

// surroundings are the name, the home and the environment for what the client
// starts. The agent made them for a user of the host (runas.User.Prepare); its
// own can lack all of it, as under systemd. SHELL is there if somebody set it.
func surroundings() (name, home string, env []string) {
	name, home = os.Getenv("USER"), os.Getenv("HOME")
	if me, err := user.Current(); err == nil {
		name, home = cmp.Or(name, me.Username), cmp.Or(home, me.HomeDir)
	}
	name, home = cmp.Or(name, strconv.Itoa(os.Getuid())), cmp.Or(home, "/")
	return name, home, append(os.Environ(), "USER="+name, "LOGNAME="+name, "HOME="+home)
}
