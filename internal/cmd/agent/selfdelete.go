package agent

import (
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/WangYihang/Platypus/pkg/options"
)

// isBootstrapTempPath reports whether path looks like the temporary
// binary created by the POSIX bootstrap script (`mktemp
// "$TMP_DIR/platypus-agent-XXXXXX"`). It deliberately only accepts the
// script's temp locations so a normal installed binary is never
// unlinked.
func isBootstrapTempPath(path string) bool {
	base := filepath.Base(path)
	if !strings.HasPrefix(base, "platypus-agent-") {
		return false
	}
	dir := filepath.Clean(filepath.Dir(path))
	candidates := []string{os.TempDir(), "/tmp", "/var/tmp"}
	if prefix := os.Getenv("PREFIX"); prefix != "" {
		candidates = append(candidates, filepath.Join(prefix, "tmp"))
	}
	if home := os.Getenv("HOME"); home != "" {
		candidates = append(candidates, home)
	}
	for _, c := range candidates {
		if filepath.Clean(c) == dir {
			return true
		}
	}
	return false
}

// maybeDetach detaches the agent into the background when requested.
// It returns true when the parent process should exit.
func maybeDetach(opts *options.Options) bool {
	if isDaemonChild() {
		_ = os.Unsetenv(daemonChildEnv)
		return false
	}
	if !opts.Detach {
		return false
	}
	if stayStopped(opts) {
		return true
	}
	// Refuse a second agent here, where the user sees it: the child only
	// has the log. The child takes the lock itself.
	lockInstance(slog.New(slog.DiscardHandler), opts).release()
	logPath := daemonLogPath(opts)
	pid, err := spawnDetached(logPath)
	if err != nil {
		printUsage(err)
		os.Exit(1)
	}
	_, _ = os.Stderr.WriteString("platypus-agent: detached pid=" + strconv.Itoa(pid) + " log=" + logPath + "\n")
	if os.Getenv("PLATYPUS_ARTIFACT_BASE") != "" {
		if warning := rebootWarning(runtime.GOOS, os.Getuid(), "/"); warning != "" {
			_, _ = os.Stderr.WriteString("platypus-agent: " + warning + "\n")
		}
	}
	return true
}

// maybeSelfDelete unlinks the temporary bootstrap binary when the
// operator/bootstrap script requested it and the executable is in a
// bootstrap temp location.
func maybeSelfDelete(logger *slog.Logger, enabled bool) {
	if !enabled {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		logger.Warn("self-delete: resolve executable failed", slog.String("error", err.Error()))
		return
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	if !isBootstrapTempPath(exe) {
		logger.Warn("self-delete: refusing to remove non-bootstrap executable", slog.String("path", exe))
		return
	}
	if err := os.Remove(exe); err != nil && !os.IsNotExist(err) {
		logger.Warn("self-delete: remove failed", slog.String("path", exe), slog.String("error", err.Error()))
		return
	}
	logger.Info("removed temporary agent binary", slog.String("path", exe))
}
