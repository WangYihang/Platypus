//go:build !unix

package agent

import (
	"context"
	"errors"
	"log/slog"

	"github.com/WangYihang/Platypus/pkg/options"
)

// signalAgentRestart cannot signal a restart off Unix; the caller says the
// mark still applies the next time the agent starts. On Windows a restart of
// the service picks it up.
func signalAgentRestart(int) error {
	return errors.New("not possible on this system")
}

// installLookOnlyRestart is a no-op off Unix: there is no SIGHUP. The mark is
// read on every start, so a restart of the service applies it.
func installLookOnlyRestart(context.Context, *slog.Logger, *options.Options, string, string) {}
