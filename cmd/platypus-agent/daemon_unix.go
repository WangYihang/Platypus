//go:build unix

package main

import (
	"log/slog"
	"os"
	"os/exec"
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

// upgradeExitFn is what the upgrade runner calls once a new binary is
// installed at bin. A supervised agent (systemd and the like) exits
// with EX_TEMPFAIL and is restarted by its supervisor. A detached
// agent has no supervisor, so it re-executes the new binary in place
// (same pid and session); exiting would leave it offline until the
// next reboot.
func upgradeExitFn(logger *slog.Logger, opts *options.Options, bin string) func(int) {
	if !opts.Detach || bin == "" {
		return os.Exit
	}
	return func(code int) {
		env := append(envWithout(os.Environ(), daemonChildEnv), daemonChildEnv+"=1")
		err := syscall.Exec(bin, reexecArgs(bin, os.Args[1:]), env) //nolint:gosec // G204: our own freshly verified binary
		logger.Error("re-exec of the upgraded agent failed; exiting", slog.String("error", err.Error()))
		os.Exit(code)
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
