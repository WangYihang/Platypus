//go:build !windows

package agent

import (
	"errors"
	"io"

	"github.com/WangYihang/Platypus/pkg/options"
)

func installAgain(*options.Options) error { return nil }

func manageService(*options.Options) error {
	return errors.New("--service is for Windows; elsewhere, let the service manager of the system start the agent (docs/agent-link.md has a systemd unit)")
}

func runAsService(*options.Options) bool { return false }

func warnWindowOnly(*options.Options) {}

func isServiceProgram(string) bool { return false }

// closeLogs is for Windows: elsewhere an open file can be deleted.
func closeLogs(io.Writer) {}
