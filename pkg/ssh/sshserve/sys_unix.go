//go:build !windows

package sshserve

import (
	"cmp"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

// surroundings are the home, the shell and the environment for what the client
// starts. This process can lack all of it, as under systemd.
func surroundings(o Options) (home, shell string, env []string) {
	home, env = o.Home, o.Env
	if home == "" || env == nil {
		name, own := os.Getenv("USER"), os.Getenv("HOME")
		if me, err := user.Current(); err == nil {
			name, own = cmp.Or(name, me.Username), cmp.Or(own, me.HomeDir)
		}
		name, home = cmp.Or(name, strconv.Itoa(os.Getuid())), cmp.Or(home, own, "/")
		if env == nil {
			env = append(os.Environ(), "USER="+name, "LOGNAME="+name, "HOME="+home)
		}
	}
	if info, err := os.Stat(home); o.Home == "" && (err != nil || !info.IsDir()) { //nolint:gosec // G703: only whether it is there
		home = "/"
	}
	if shell = o.Shell; shell == "" {
		shell = usualShell(env)
	}
	return home, shell, append(env[:len(env):len(env)], "SHELL="+shell)
}

// usualShell is the one of the environment. An account that has none to log in
// with, such as nologin, gets the usual one: who may use the account is asked
// elsewhere.
func usualShell(env []string) string {
	own := ""
	for _, v := range env {
		if s, ok := strings.CutPrefix(v, "SHELL="); ok {
			own = s
		}
	}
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
func shellCommand(shell string, r Request) (*exec.Cmd, error) {
	if r.Kind == Command {
		return exec.Command(shell, "-c", r.Text), nil //nolint:gosec // G204: Options.Allow was asked before
	}
	cmd := exec.Command(shell) //nolint:gosec // G204: the shell of the caller
	cmd.Args[0] = "-" + filepath.Base(shell)
	return cmd, nil
}

// tree has nothing to do here: each program has a process group.
type tree struct{}

func newTree() (tree, error) { return tree{}, nil }

// start gives cmd a session and a process group of its own.
func (tree) start(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}

func (tree) end()   {}
func (tree) close() {}

func hangUp(p *program) {
	if p.term != nil {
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

func sendSignal(p *program, name string) bool {
	select {
	case <-p.done: // its number may be another one's now
		return false
	default:
	}
	sig, ok := signals[name]
	return ok && syscall.Kill(-p.cmd.Process.Pid, sig) == nil
}

// howEnded is the exit code, or the signal that ended the program.
func howEnded(cmd *exec.Cmd, code int) End {
	if st, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && st.Signaled() {
		for name, sig := range signals {
			if sig == st.Signal() {
				return End{Code: -1, Signal: name}
			}
		}
		return End{Code: 128 + int(st.Signal())}
	}
	return End{Code: code}
}
