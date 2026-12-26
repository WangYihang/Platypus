package platypus

import "time"

const (
	// copyTries is how often a copy tries to go on without any progress. With
	// the pauses it is about two minutes: a server may restart meanwhile.
	copyTries    = 8
	copyMaxPause = 30 * time.Second
	// upstreamTries is how often in a row a copy may fail when the last failure is
	// that of the host: its link ends while the server stops, but it may last.
	upstreamTries = 6
)

// CopyOption changes Upload and Download.
type CopyOption func(*copyOptions)

type copyOptions struct {
	replace  bool
	progress func(done, total int64)
}

// Replace replaces the file at the other end if there is one.
func Replace() CopyOption { return func(o *copyOptions) { o.replace = true } }

// OnProgress is called with the bytes that are copied and those of the whole
// file, first with 0.
func OnProgress(f func(done, total int64)) CopyOption {
	return func(o *copyOptions) { o.progress = f }
}

func newCopyOptions(opts []CopyOption) copyOptions {
	o := copyOptions{progress: func(int64, int64) {}}
	for _, opt := range opts {
		opt(&o)
	}
	return o
}
