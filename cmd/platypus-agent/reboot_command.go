package main

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/pkg/options"
)

const (
	// rebootCommandFile is read by the sys-cron-reboot-linux plugin,
	// which copies it into /etc/cron.d as an @reboot job.
	rebootCommandFile = "reboot-command"
	// legacyRebootCAFile was the --cacert of the old re-download form;
	// removed when the command is rewritten.
	legacyRebootCAFile = "reboot-ca.crt"
	// installedBinDir holds the agent's own copy of its binary when it
	// was started from a bootstrap temp file.
	installedBinDir = "bin"
)

// persistRebootCommand keeps <identity>/reboot-command pointing at a
// local agent binary and returns that binary's path ("" when reboot
// persistence is not in use).
//
// The command re-executes the binary that is already on this host:
// nothing is downloaded at boot, so nothing unverified is ever run.
// An agent started from a bootstrap temp file (which --self-delete
// removes) first copies itself to <identity>/bin/platypus-agent;
// that binary is the one the install script verified, and later the
// one self-upgrade replaces after checking the signed manifest.
//
// Persistence is in use when the bootstrap script started the agent
// (PLATYPUS_ARTIFACT_BASE is set) or a reboot-command file already
// exists. The latter rewrites the curl re-download form older agents
// wrote, on the first start of an agent with this code.
func persistRebootCommand(logger *slog.Logger, opts *options.Options) string {
	identityDir := agent.ResolveIdentityDir(opts.DataDir)
	cmdPath := filepath.Join(identityDir, rebootCommandFile)
	if !rebootPersistenceWanted(cmdPath) {
		return ""
	}
	exe, err := agent.ResolveBinaryPath()
	if err != nil || exe == "" {
		logger.Warn("reboot command: cannot resolve own binary", slog.String("error", fmt.Sprint(err)))
		return ""
	}
	return persistRebootCommandFor(logger, opts, identityDir, exe)
}

// persistRebootCommandFor is persistRebootCommand for the running
// executable exe.
func persistRebootCommandFor(logger *slog.Logger, opts *options.Options, identityDir, exe string) string {
	cmdPath := filepath.Join(identityDir, rebootCommandFile)
	bin, err := installAgentBinary(identityDir, exe)
	if err != nil {
		logger.Warn("reboot command: install local agent binary failed", slog.String("error", err.Error()))
		return ""
	}
	if err := writeRebootCommand(identityDir, bin, opts); err != nil {
		logger.Warn("reboot command: persist failed", slog.String("error", err.Error()))
		return bin
	}
	logger.Info("persisted reboot command", slog.String("path", cmdPath), slog.String("binary", bin))
	return bin
}

// rebootPersistenceWanted reports whether the agent should maintain
// the reboot command.
func rebootPersistenceWanted(cmdPath string) bool {
	if strings.TrimSpace(os.Getenv("PLATYPUS_ARTIFACT_BASE")) != "" {
		return true
	}
	_, err := os.Stat(cmdPath)
	return err == nil
}

// writeRebootCommand writes the reboot command for bin and removes the
// CA file the legacy curl form used.
func writeRebootCommand(identityDir, bin string, opts *options.Options) error {
	cmd, err := rebootCommand(bin, opts)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(identityDir, 0o700); err != nil {
		return err
	}
	if err := writeFileAtomic0600(filepath.Join(identityDir, rebootCommandFile), []byte(cmd)); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(identityDir, legacyRebootCAFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// rebootCommand is the one-line shell command run at boot: start the
// local binary detached. With a persisted identity the agent needs
// neither an install token nor the server key.
func rebootCommand(bin string, opts *options.Options) (string, error) {
	var b strings.Builder
	if opts.RemoteHost != "" && opts.RemotePort != 0 {
		b.WriteString("export PLATYPUS_SERVER=")
		b.WriteString(shellQuoteArg(fmt.Sprintf("%s:%d", opts.RemoteHost, opts.RemotePort)))
		b.WriteString("; ")
	}
	b.WriteString("exec ")
	b.WriteString(shellQuoteArg(bin))
	b.WriteString(" --detach")
	if opts.DataDir != "" {
		b.WriteString(" --data-dir ")
		b.WriteString(shellQuoteArg(opts.DataDir))
	}
	if opts.NoForwarding {
		b.WriteString(" " + noForwardingFlag)
	}
	cmd := b.String()
	// cron treats % specially and a line break would end the job.
	if strings.ContainsAny(cmd, "\r\n\x00%") {
		return "", fmt.Errorf("refusing reboot command with a newline, NUL or %%: %q", cmd)
	}
	return cmd, nil
}

// agentBinaryName is the file name of the installed agent binary.
func agentBinaryName() string {
	if runtime.GOOS == "windows" {
		return "platypus-agent.exe"
	}
	return "platypus-agent"
}

// installAgentBinary returns the path of a persistent agent binary.
// A binary that is not a bootstrap temp file is already installed
// (systemd unit, package, manual copy) and is used where it is.
// A bootstrap temp file is copied to <identity>/bin/ (mode 0700,
// atomically) before --self-delete removes it.
func installAgentBinary(identityDir, exe string) (string, error) {
	if !isBootstrapTempPath(exe) {
		return exe, nil
	}
	dir := filepath.Join(identityDir, installedBinDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	dst := filepath.Join(dir, agentBinaryName())
	return dst, copyRunningBinary(exe, dst)
}

// copyRunningBinary puts a copy of the running executable exe at dst.
func copyRunningBinary(exe, dst string) error {
	src, err := openRunningBinary(exe)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	tmp := dst + ".tmp"
	if err := copyExecutable(src, tmp); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// openRunningBinary opens the running executable, through
// /proc/self/exe when the file was already unlinked.
func openRunningBinary(exe string) (*os.File, error) {
	f, err := os.Open(exe) //nolint:gosec // G304: our own executable
	if err == nil {
		return f, nil
	}
	if runtime.GOOS == "linux" || runtime.GOOS == "android" {
		if pf, perr := os.Open("/proc/self/exe"); perr == nil {
			return pf, nil
		}
	}
	return nil, err
}

func copyExecutable(src io.Reader, path string) error {
	out, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o700) //nolint:gosec // G302: an executable, owner-only
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, src); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chmod(path, 0o700) //nolint:gosec // G302: an executable, owner-only
}

func writeFileAtomic0600(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil { //nolint:gosec // G703: path is the agent's own identity dir, not user input
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func shellQuoteArg(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// rebootWarning tells who runs the install command that the agent will not
// come back after a reboot, or "". The reboot command is run by cron, from
// a file in /etc/cron.d that a plugin writes: only on Linux and only as
// root. root is "/" but in tests.
func rebootWarning(goos string, uid int, root string) string {
	const advice = "the agent will not start again after a reboot; run it as a service of the system"
	switch {
	case goos != "linux":
		return advice
	case uid != 0:
		return "not started as root: " + advice
	}
	if _, err := os.Stat(filepath.Join(root, "etc/cron.d")); err == nil {
		// Not in PATH: sbin is missing from that of many users.
		for _, bin := range []string{"usr/sbin/cron", "usr/sbin/crond", "usr/bin/cron", "usr/bin/crond", "sbin/crond", "bin/crond"} {
			if _, err := os.Stat(filepath.Join(root, bin)); err == nil {
				return ""
			}
		}
	}
	return "this host has no cron with /etc/cron.d: " + advice + ", or install cron"
}
