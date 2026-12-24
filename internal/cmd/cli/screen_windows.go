package cli

import (
	"context"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// rawOutput has the console understand the control sequences of a host.
func rawOutput(out *os.File) (restore func(), err error) {
	console := windows.Handle(out.Fd())
	var before uint32
	if err := windows.GetConsoleMode(console, &before); err != nil {
		return nil, err
	}
	mode := before | windows.ENABLE_PROCESSED_OUTPUT | windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING | windows.DISABLE_NEWLINE_AUTO_RETURN
	if err := windows.SetConsoleMode(console, mode); err != nil {
		return nil, err
	}
	return func() { _ = windows.SetConsoleMode(console, before) }, nil
}

// resized gets something when the size of the terminal may have changed, and
// is closed with ctx. Windows has no signal for that.
func resized(ctx context.Context) <-chan os.Signal {
	changed := make(chan os.Signal)
	go func() {
		defer close(changed)
		tick := time.NewTicker(250 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			select {
			case changed <- os.Interrupt: // any
			case <-ctx.Done():
				return
			}
		}
	}()
	return changed
}
