//go:build unix

package agent

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/WangYihang/Platypus/internal/agent/lookonly"
	"github.com/WangYihang/Platypus/pkg/options"
)

// signalAgentRestart asks the agent at pid to restart in place, so it re-reads
// the look-only mark. SIGHUP is the restart signal; the agent installs the
// handler with installLookOnlyRestart.
func signalAgentRestart(pid int) error {
	return syscall.Kill(pid, syscall.SIGHUP)
}

// installLookOnlyRestart makes this agent re-exec itself when it receives
// SIGHUP and the mark is not what it runs with, so `platypus-agent look-only
// on|off` can restart it in place. Re-exec keeps the pid and the instance lock;
// open terminals, commands and forwarded ports end, as the design says. If the
// agent noticed the mark by itself (installLookOnlyWatch), the signal comes too
// late and does nothing. When nothing would start a new process (no installed
// binary), the mark still applies the next time the agent starts.
func installLookOnlyRestart(ctx context.Context, logger *slog.Logger, opts *options.Options, identityDir, installedBin string) {
	restart := restartSelf(opts, installedBin)
	if restart == nil {
		return
	}
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGHUP)
	go restartOnSignal(ctx, logger, identityDir, ch, restart)
}

func restartOnSignal(ctx context.Context, logger *slog.Logger, identityDir string, ch chan os.Signal, restart func() error) {
	for {
		select {
		case <-ctx.Done():
			signal.Stop(ch)
			return
		case <-ch:
		}
		if lookonly.Read(identityDir).Set == lookonly.Active() {
			continue
		}
		logger.Info("look-only: restarting in place on SIGHUP to re-read the mark")
		if err := restart(); err != nil {
			logger.Warn("look-only: restart in place failed; the mark still applies on the next start",
				slog.String("error", err.Error()))
		}
	}
}
