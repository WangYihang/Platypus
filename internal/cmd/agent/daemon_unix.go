//go:build unix

package agent

import (
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/pkg/options"
)

const daemonChildEnv = "PLATYPUS_DAEMON_CHILD"

func isDaemonChild() bool { return os.Getenv(daemonChildEnv) == "1" }

func daemonLogPath(opts *options.Options) string {
	return filepath.Join(agent.ResolveIdentityDir(opts.DataDir), "agent.log")
}

// spawnDetached re-execs the current binary in a new session with stdio
// redirected to the agent log. The caller exits so the child is
// reparented to init/subreaper and is no longer tied to the terminal.
func spawnDetached(logPath string) (int, error) {
	exe, err := os.Executable()
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err != nil {
		return 0, err
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	defer func() { _ = logFile.Close() }()
	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return 0, err
	}
	defer func() { _ = devNull.Close() }()

	cmd := exec.Command(exe, os.Args[1:]...) //nolint:gosec // re-exec of self with original args
	cmd.Env = append(envWithout(os.Environ(), daemonChildEnv), daemonChildEnv+"=1")
	cmd.Stdin = devNull
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	_ = cmd.Process.Release()
	return pid, nil
}

func envWithout(env []string, key string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if len(kv) >= len(prefix) && kv[:len(prefix)] == prefix {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// restartEnv is the environment in which this agent starts itself again. Until
// the host is enrolled it has what takeEnrollEnv took, or the new process
// could not go on enrolling. A join key left by a command since then is newer.
func restartEnv(opts *options.Options) []string {
	env := envWithout(os.Environ(), daemonChildEnv)
	dir := agent.ResolveIdentityDir(opts.DataDir)
	if hasGoodIdentity(dir) || fileExists(filepath.Join(dir, joinKeyFile)) {
		return env
	}
	return append(env, enrollEnv...)
}

// restartFn is how the upgrade runner starts the new binary at bin: in
// place of this process, with the same pid, session and terminal. That is
// right for every way an agent is started. A supervisor and a container
// see no exit, and an agent in the background or in a terminal, which
// nobody would start again, stays up.
func restartFn(opts *options.Options, bin string) func() error {
	return func() error {
		env := restartEnv(opts)
		if opts.Detach {
			env = append(env, daemonChildEnv+"=1")
		}
		// `look-only on|off` sends one to have the agent restart. Until the new
		// program listens for it, it would end the agent.
		signal.Ignore(syscall.SIGHUP)
		if err := stopping.release(); err != nil {
			return err
		}
		err := syscall.Exec(bin, reexecArgs(bin, os.Args[1:]), env) //nolint:gosec // G204: our own freshly verified binary
		if stopping != nil {
			stopping.listen() // it goes on as it is
		}
		return err
	}
}

// reexecArgs is the argv for re-executing bin with the current flags,
// minus --self-delete: bin is the installed binary, not a temp file.
func reexecArgs(bin string, args []string) []string {
	out := []string{bin}
	for _, a := range args {
		if a == "--self-delete" || strings.HasPrefix(a, "--self-delete=") {
			continue
		}
		out = append(out, a)
	}
	return out
}
