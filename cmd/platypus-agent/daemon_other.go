//go:build !unix

package main

import (
	"errors"

	"github.com/WangYihang/Platypus/pkg/options"
)

const daemonChildEnv = "PLATYPUS_DAEMON_CHILD"

func isDaemonChild() bool { return false }

func daemonLogPath(_ *options.Options) string { return "" }

func spawnDetached(_ string) (int, error) {
	return 0, errors.New("detach is only supported on Unix platforms")
}

// restartFn: a process cannot replace itself off Unix, and nothing that
// the install command sets up would start the new one.
func restartFn(_ *options.Options, _ string) func() error { return nil }
