package platypus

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
