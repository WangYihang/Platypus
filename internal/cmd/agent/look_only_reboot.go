package agent

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/agent/lookonly"
)

// keepRebootJob writes the job that starts the agent when the host starts. On
// other hosts the server has the plugin sys-cron-reboot-linux write it, which a
// look-only host refuses. The file is the same, and as there only for the agent
// of root with the default data directory.
func keepRebootJob(logger *slog.Logger, identityDir, cronDir string) {
	if !lookonly.Active() || runtime.GOOS != "linux" || os.Geteuid() != 0 || !sameDir(identityDir, agent.ResolveIdentityDir("")) {
		return
	}
	if err := writeRebootJob(identityDir, cronDir); err != nil {
		logger.Warn("look-only: could not write the job that starts the agent after a reboot", slog.String("error", err.Error()))
	}
}

// writeRebootJob puts the reboot command of identityDir into cronDir. Without
// a command or a cron there is nothing to do.
func writeRebootJob(identityDir, cronDir string) error {
	command, err := os.ReadFile(filepath.Join(identityDir, rebootCommandFile)) //nolint:gosec // G304: the operator's own data dir
	if errors.Is(err, os.ErrNotExist) || err == nil && !fileExists(cronDir) {
		return nil
	}
	if err != nil {
		return err
	}
	line := strings.TrimSpace(string(command))
	if line == "" || strings.ContainsAny(line, "\r\n\x00%") {
		return fmt.Errorf("%s has no command that cron can run", rebootCommandFile)
	}
	job := "# Managed by Platypus: starts the agent when the host starts.\n" +
		"SHELL=/bin/sh\n" +
		"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin\n" +
		"@reboot root " + line + "\n"
	path, tmp := filepath.Join(cronDir, "platypus-agent"), filepath.Join(cronDir, ".platypus-agent.tmp")
	if there, err := os.ReadFile(path); err == nil && string(there) == job { //nolint:gosec // G304: the job itself
		return nil
	}
	if err := os.WriteFile(tmp, []byte(job), 0o644); err != nil { //nolint:gosec // G306: cron and others read it, as every job there
		return err
	}
	// Whatever the umask is.
	if err := os.Chmod(tmp, 0o644); err != nil { //nolint:gosec // G302: as above
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
