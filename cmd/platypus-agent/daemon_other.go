//go:build !unix

package main

import (
	"errors"
	"log/slog"
	"os"

	"github.com/WangYihang/Platypus/pkg/options"
)

const daemonChildEnv = "PLATYPUS_DAEMON_CHILD"

func isDaemonChild() bool { return false }

func daemonLogPath(_ *options.Options) string { return "" }

func spawnDetached(_ string) (int, error) {
	return 0, errors.New("detach is only supported on Unix platforms")
}

// upgradeExitFn: no in-place re-exec off Unix; exit for the supervisor.
func upgradeExitFn(_ *slog.Logger, _ *options.Options, _ string) func(int) {
	return os.Exit
}
