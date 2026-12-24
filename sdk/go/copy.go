package platypus

import "time"

const (
	// copyTries is how often a copy tries to go on without any progress. With
	// the pauses it is about two minutes: a server may restart meanwhile.
	copyTries    = 8
	copyMaxPause = 30 * time.Second
)

// CopyOption changes Upload and Download.
type CopyOption func(*copyOptions)

type copyOptions struct{ replace bool }

// Replace replaces the file at the other end if there is one.
func Replace() CopyOption { return func(o *copyOptions) { o.replace = true } }

func newCopyOptions(opts []CopyOption) copyOptions {
	var o copyOptions
	for _, opt := range opts {
		opt(&o)
	}
	return o
}
