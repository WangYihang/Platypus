package objstore

import (
	"context"
	"fmt"
	"time"
)

// Config selects and configures a backend.
type Config struct {
	// Backend is BackendLocal (default when empty) or BackendS3.
	Backend string
	// LocalRoot is the Local backend's directory (the server's
	// --data-dir).
	LocalRoot string
	// S3 configures the S3 backend.
	S3 S3Config
}

// checkTimeout bounds the startup reachability check of a remote
// backend.
const checkTimeout = 15 * time.Second

// Open builds the configured backend, checks a remote one is
// reachable, and wraps it with Instrument.
func Open(ctx context.Context, cfg Config) (Store, error) {
	switch cfg.Backend {
	case "", BackendLocal:
		l, err := NewLocal(cfg.LocalRoot)
		if err != nil {
			return nil, err
		}
		return Instrument(l), nil
	case BackendS3:
		s, err := NewS3(cfg.S3)
		if err != nil {
			return nil, err
		}
		cctx, cancel := context.WithTimeout(ctx, checkTimeout)
		defer cancel()
		if err := s.Check(cctx); err != nil {
			return nil, err
		}
		return Instrument(s), nil
	}
	return nil, fmt.Errorf("objstore: unknown backend %q (want %s or %s)", cfg.Backend, BackendLocal, BackendS3)
}
