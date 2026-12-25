package objstore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// tmpPrefix starts the name of a Local backend file being written.
// CheckKey refuses dot-segments, so no key can name one.
const tmpPrefix = ".tmp-"

// Local is a Store over a directory: key a/b/c is the file <root>/a/b/c. Put
// renames a finished file into place, so readers never see half an object.
// Replicas without a common volume need S3.
type Local struct {
	root string
}

var _ Store = (*Local)(nil)

// NewLocal returns a Local store rooted at root, creating it (0700)
// when missing.
func NewLocal(root string) (*Local, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("objstore: local root is empty")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("objstore: local root %q: %w", root, err)
	}
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return nil, fmt.Errorf("objstore: create local root: %w", err)
	}
	return &Local{root: abs}, nil
}

// Root is the directory objects live under.
func (l *Local) Root() string { return l.root }

// Backend is BackendLocal.
func (l *Local) Backend() string { return BackendLocal }

// Path returns the file that holds key. Callers that must hand a file
// path to a library (and know the store is Local) use it; everything
// else goes through the Store methods.
func (l *Local) Path(key string) (string, error) {
	if err := CheckKey(key); err != nil {
		return "", err
	}
	return filepath.Join(l.root, filepath.FromSlash(key)), nil
}

// Put writes r to a temporary file in the target directory, then
// renames it over key.
func (l *Local) Put(ctx context.Context, key string, r io.Reader, size int64, _ PutOptions) (Info, error) {
	dst, err := l.Path(key)
	if err != nil {
		return Info{}, err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return Info{}, fmt.Errorf("objstore: put %s: %w", key, err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), tmpPrefix+"*")
	if err != nil {
		return Info{}, fmt.Errorf("objstore: put %s: %w", key, err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // no-op after the rename
	n, err := io.Copy(tmp, ctxReader{ctx: ctx, r: r})
	if err == nil && size >= 0 && n != size {
		err = fmt.Errorf("short content: got %d bytes, want %d", n, size)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), dst)
	}
	if err != nil {
		return Info{}, fmt.Errorf("objstore: put %s: %w", key, err)
	}
	return l.Stat(ctx, key)
}

// Get opens key, positioned at rng.Offset.
func (l *Local) Get(ctx context.Context, key string, rng *Range) (io.ReadCloser, Info, error) {
	p, err := l.Path(key)
	if err != nil {
		return nil, Info{}, err
	}
	f, err := os.Open(p) //nolint:gosec // G304: key validated by CheckKey, joined under root
	if err != nil {
		return nil, Info{}, l.wrap(key, err)
	}
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		_ = f.Close()
		if err == nil {
			err = os.ErrNotExist
		}
		return nil, Info{}, l.wrap(key, err)
	}
	info := Info{Key: key, Size: st.Size(), ModTime: st.ModTime()}
	if rng == nil {
		return f, info, nil
	}
	if rng.Offset < 0 || rng.Offset > info.Size {
		_ = f.Close()
		return nil, Info{}, fmt.Errorf("objstore: get %s: range offset %d outside 0..%d", key, rng.Offset, info.Size)
	}
	if _, err := f.Seek(rng.Offset, io.SeekStart); err != nil {
		_ = f.Close()
		return nil, Info{}, l.wrap(key, err)
	}
	if rng.Length < 0 {
		return f, info, nil
	}
	return readCloser{Reader: io.LimitReader(f, rng.Length), Closer: f}, info, nil
}

// Stat describes key.
func (l *Local) Stat(_ context.Context, key string) (Info, error) {
	p, err := l.Path(key)
	if err != nil {
		return Info{}, err
	}
	st, err := os.Stat(p)
	if err == nil && st.IsDir() {
		err = os.ErrNotExist
	}
	if err != nil {
		return Info{}, l.wrap(key, err)
	}
	return Info{Key: key, Size: st.Size(), ModTime: st.ModTime()}, nil
}

// Delete removes key. Emptied directories stay: pruning them would
// race a concurrent Put into the same directory.
func (l *Local) Delete(_ context.Context, key string) error {
	p, err := l.Path(key)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("objstore: delete %s: %w", key, err)
	}
	if strings.Count(key, "/") > 1 {
		_ = os.Remove(filepath.Dir(p)) // the folder of one thing, if it is empty now
	}
	return nil
}

// tmpMaxAge is far longer than any Put takes.
const tmpMaxAge = 24 * time.Hour

// List walks the directory holding prefix. Dot-files (temporary
// uploads, probes) and symlinks are skipped; what a Put left whose server
// stopped is deleted.
func (l *Local) List(ctx context.Context, prefix string, fn func(Info) error) error {
	if err := checkPrefix(prefix); err != nil {
		return err
	}
	base := l.root
	if dir := path.Dir(prefix + "x"); dir != "." {
		base = filepath.Join(l.root, filepath.FromSlash(dir))
	}
	err := filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if p == base {
			return nil
		}
		return l.walkEntry(p, d, prefix, fn)
	})
	if err != nil {
		return fmt.Errorf("objstore: list %q: %w", prefix, err)
	}
	return nil
}

// walkEntry skips dot-files and dot-directories and anything but
// regular files, and reports the rest.
func (l *Local) walkEntry(p string, d fs.DirEntry, prefix string, fn func(Info) error) error {
	if strings.HasPrefix(d.Name(), ".") {
		if d.IsDir() {
			return filepath.SkipDir
		}
		if st, err := d.Info(); err == nil && strings.HasPrefix(d.Name(), tmpPrefix) && time.Since(st.ModTime()) > tmpMaxAge {
			_ = os.Remove(p)
		}
		return nil
	}
	if !d.Type().IsRegular() {
		return nil
	}
	return l.visit(p, d, prefix, fn)
}

func (l *Local) visit(p string, d fs.DirEntry, prefix string, fn func(Info) error) error {
	rel, err := filepath.Rel(l.root, p)
	if err != nil {
		return err
	}
	key := filepath.ToSlash(rel)
	if !strings.HasPrefix(key, prefix) || CheckKey(key) != nil {
		return nil
	}
	st, err := d.Info()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil // deleted while walking
		}
		return err
	}
	return fn(Info{Key: key, Size: st.Size(), ModTime: st.ModTime()})
}

func (l *Local) wrap(key string, err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return notExist(key)
	}
	return fmt.Errorf("objstore: %s: %w", key, err)
}

// ctxReader stops a copy once ctx is done.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

type readCloser struct {
	io.Reader
	io.Closer
}
