package artifact

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
)

// ErrUnavailable marks a store that cannot serve agent binaries at
// all right now (none published locally, none embedded, the official
// release unreachable). The Distributor answers 503 with the wrapped
// reason so install links fail with a message, not a bare 404.
var ErrUnavailable = errors.New("agent binaries unavailable")

// FSStore is a read-only Store over an fs.FS with the same layout as
// LocalStore. A "full" server build serves its embedded agent binaries
// through it.
type FSStore struct {
	fsys fs.FS
}

// NewFSStore returns a Store reading from fsys.
func NewFSStore(fsys fs.FS) *FSStore { return &FSStore{fsys: fsys} }

// Prefix is empty: fsys is the distribution root.
func (s *FSStore) Prefix() string { return "" }

// GetObject reads a whole object.
func (s *FSStore) GetObject(_ context.Context, key string) ([]byte, error) {
	if !fs.ValidPath(key) {
		return nil, fmt.Errorf("artifact: invalid key %q", key)
	}
	data, err := fs.ReadFile(s.fsys, key)
	if err != nil {
		return nil, fmt.Errorf("artifact: read %s: %w", key, err)
	}
	return data, nil
}

// GetObjectReader opens an object for streaming. Caller closes.
func (s *FSStore) GetObjectReader(_ context.Context, key string) (io.ReadCloser, int64, string, error) {
	if !fs.ValidPath(key) {
		return nil, 0, "", fmt.Errorf("artifact: invalid key %q", key)
	}
	f, err := s.fsys.Open(key)
	if err != nil {
		return nil, 0, "", fmt.Errorf("artifact: open %s: %w", key, err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, 0, "", fmt.Errorf("artifact: stat %s: %w", key, err)
	}
	return f, info.Size(), "", nil
}

// Unavailable is the Store used when the server has no source of agent
// binaries. Every call fails with ErrUnavailable and Reason.
type Unavailable struct {
	Reason string
}

// Prefix is empty.
func (Unavailable) Prefix() string { return "" }

func (u Unavailable) err() error { return fmt.Errorf("%w: %s", ErrUnavailable, u.Reason) }

// GetObject always fails with ErrUnavailable.
func (u Unavailable) GetObject(context.Context, string) ([]byte, error) { return nil, u.err() }

// GetObjectReader always fails with ErrUnavailable.
func (u Unavailable) GetObjectReader(context.Context, string) (io.ReadCloser, int64, string, error) {
	return nil, 0, "", u.err()
}
