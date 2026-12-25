//go:build !windows

package sshserve

import (
	"cmp"
	"errors"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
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
// own can lack all of it, as under systemd.
func surroundings() (name, home string, env []string) {
	name, home = os.Getenv("USER"), os.Getenv("HOME")
	if me, err := user.Current(); err == nil {
		name, home = cmp.Or(name, me.Username), cmp.Or(home, me.HomeDir)
	}
	name, home = cmp.Or(name, strconv.Itoa(os.Getuid())), cmp.Or(home, "/")
	return name, home, append(os.Environ(), "USER="+name, "LOGNAME="+name, "HOME="+home, "SHELL="+shell())
}

// shell is the one of the user. An account that has none to log in with, such
// as nologin, gets the usual one, as in a terminal of Platypus: the role lets
// the person use the account.
func shell() string {
	own := os.Getenv("SHELL")
	if base := filepath.Base(own); base == "nologin" || base == "false" {
		own = ""
	}
	usual := []string{own, "/bin/bash"}
	if runtime.GOOS == "darwin" {
		usual = []string{own, "/bin/zsh", "/bin/bash"}
	}
	for _, s := range usual {
		if _, err := exec.LookPath(s); s != "" && err == nil {
			return s
		}
	}
	return "/bin/sh"
}

// shellCommand is the shell with a command, or a login shell.
func shellCommand(command string) (*exec.Cmd, error) {
	sh := shell()
	if command != "" {
		return exec.Command(sh, "-c", command), nil //nolint:gosec // G204: what the person may do is asked before
	}
	cmd := exec.Command(sh) //nolint:gosec // G204: the shell of the user
	cmd.Args[0] = "-" + filepath.Base(sh)
	return cmd, nil
}

// detach gives cmd a session and a process group of its own.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// hide is for Windows.
func hide(*exec.Cmd) {}

// ignoreInterrupt is for Windows.
func ignoreInterrupt() {}

// stopSignals are those that end the connection.
var stopSignals = []os.Signal{syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM}

func hangUp(p *program) {
	if p.pty != nil {
		_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGCONT)
	}
	_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGHUP)
}

// kill ends all of the process group, also what holds the output of a program
// that has ended.
func kill(p *program) { _ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL) }

var signals = map[string]syscall.Signal{
	"HUP": syscall.SIGHUP, "INT": syscall.SIGINT, "QUIT": syscall.SIGQUIT, "TERM": syscall.SIGTERM,
	"KILL": syscall.SIGKILL, "USR1": syscall.SIGUSR1, "USR2": syscall.SIGUSR2,
}

func sendSignal(cmd *exec.Cmd, name string) bool {
	sig, ok := signals[name]
	return ok && syscall.Kill(-cmd.Process.Pid, sig) == nil
}

// howEnded is the exit code, or the signal that ended the program.
func howEnded(cmd *exec.Cmd, code int) (exit int, signal string) {
	if st, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && st.Signaled() {
		for name, sig := range signals {
			if sig == st.Signal() {
				return 0, name
			}
		}
		return 128 + int(st.Signal()), ""
	}
	return code, ""
}
