//go:build !unix

package agent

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
