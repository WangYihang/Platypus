//go:build !windows

package cli

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

// rawOutput prepares the output for what a host sends. Here it always is.
func rawOutput(*os.File) (restore func(), err error) { return func() {}, nil }

// resized gets something when the size of the terminal may have changed, and
// is closed with ctx.
func resized(ctx context.Context) <-chan os.Signal {
	changed := make(chan os.Signal, 1)
	signal.Notify(changed, syscall.SIGWINCH)
	context.AfterFunc(ctx, func() {
		signal.Stop(changed)
		close(changed)
	})
	return changed
}
