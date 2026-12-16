package log

import (
	"fmt"
	"os"
	"sync"
)

// Defaults for the server's log file rotation.
const (
	DefaultMaxBytes   = 100 << 20
	DefaultMaxBackups = 5
)

// RotatingFile is an append-only log file that rotates by size: when a
// write would take it past maxBytes, path is renamed to path.1 (path.1
// to path.2, and so on, keeping maxBackups files) and a fresh file is
// opened. It is the whole of what the server needs from a rotation
// library (no time-based rotation, no compression), so it is kept here
// rather than adding a dependency.
type RotatingFile struct {
	mu         sync.Mutex
	path       string
	maxBytes   int64
	maxBackups int
	f          *os.File
	size       int64
}

// OpenRotating opens (creating, mode 0600) path for appending.
// maxBytes <= 0 selects DefaultMaxBytes; maxBackups < 0 selects
// DefaultMaxBackups (0 keeps no backups: the file is truncated).
func OpenRotating(path string, maxBytes int64, maxBackups int) (*RotatingFile, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	if maxBackups < 0 {
		maxBackups = DefaultMaxBackups
	}
	r := &RotatingFile{path: path, maxBytes: maxBytes, maxBackups: maxBackups}
	if err := r.open(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *RotatingFile) open() error {
	// 0600, not 0644: this file carries whatever the server logs, and
	// SECURITY.md counts secret disclosure through logs as in scope.
	f, err := os.OpenFile(r.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open log file: %w", err)
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("stat log file: %w", err)
	}
	r.f, r.size = f, st.Size()
	return nil
}

// Write appends p, rotating first when p would not fit. A single
// write larger than maxBytes still lands whole in a fresh file.
func (r *RotatingFile) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil {
		return 0, os.ErrClosed
	}
	if r.size > 0 && r.size+int64(len(p)) > r.maxBytes {
		if err := r.rotate(); err != nil {
			return 0, err
		}
	}
	n, err := r.f.Write(p)
	r.size += int64(n)
	return n, err
}

// rotate closes the file, shifts the backups and reopens. Shifting is
// best effort: if a rename fails the file is reopened and keeps
// growing rather than logging stopping.
func (r *RotatingFile) rotate() error {
	if err := r.f.Close(); err != nil {
		return err
	}
	r.f = nil
	r.shift()
	return r.open()
}

func (r *RotatingFile) shift() {
	if r.maxBackups == 0 {
		_ = os.Remove(r.path)
		return
	}
	for i := r.maxBackups - 1; i >= 1; i-- {
		_ = os.Rename(backupName(r.path, i), backupName(r.path, i+1))
	}
	_ = os.Rename(r.path, backupName(r.path, 1))
}

func backupName(path string, i int) string { return fmt.Sprintf("%s.%d", path, i) }

// Close closes the current file.
func (r *RotatingFile) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil {
		return nil
	}
	err := r.f.Close()
	r.f = nil
	return err
}
