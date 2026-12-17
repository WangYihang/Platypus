// Package objstore is the server's object store: the one place large
// files live, so several server replicas can share them.
//
// Two backends implement Store:
//
//   - Local (the default) keeps objects as plain files under a root
//     directory. The server roots it at --data-dir, so object keys are
//     the paths the server always used (recordings/<id>.cast,
//     release-cache/<version>/..., releases/...).
//   - S3 talks to any S3-compatible service (AWS S3, MinIO, Cloudflare
//     R2, ...) through minio-go.
//
// Reads and writes stream: Put consumes an io.Reader (S3 uploads it in
// fixed-size multipart chunks), Get returns an io.ReadCloser, optionally
// for a byte range, so callers never hold a whole object in memory.
//
// Keys are write-once by convention: a caller names an object either
// with a fresh random id (recordings) or with its content hash
// (plugin artefacts, release assets), so two replicas writing the same
// key write the same bytes and no write needs a lock, a rename on the
// store, or a read-modify-write. Put is atomic on both backends: a
// reader sees the old object, no object, or the whole new one.
package objstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"time"
)

// Backend names, as accepted by --objects-backend.
const (
	BackendLocal = "local"
	BackendS3    = "s3"
)

// ErrNotExist is returned (wrapped) for a key with no object. It is
// fs.ErrNotExist, so errors.Is(err, os.ErrNotExist) works too.
var ErrNotExist = fs.ErrNotExist

// ErrInvalidKey is returned for a key Store refuses to address.
var ErrInvalidKey = errors.New("objstore: invalid key")

// Info describes one object.
type Info struct {
	Key     string
	Size    int64
	ModTime time.Time
	// ContentType is what Put was given, when the backend keeps it
	// (S3 does, Local does not).
	ContentType string
	// SHA256 is the lowercase hex sha256 the writer recorded with
	// PutOptions.SHA256, when the backend keeps metadata (S3). It is
	// what the writer claimed, not a fresh hash of the content.
	SHA256 string
}

// PutOptions are optional object attributes.
type PutOptions struct {
	ContentType string
	// SHA256 is the lowercase hex sha256 of the content, stored as
	// object metadata where the backend supports it. objects migrate
	// uses it to skip objects already copied.
	SHA256 string
}

// Range selects bytes [Offset, Offset+Length) of an object. Length < 0
// means "to the end".
type Range struct {
	Offset int64
	Length int64
}

// Store is an object store. Implementations are safe for concurrent
// use.
type Store interface {
	// Put stores the content of r under key, replacing any object
	// there. size is the content length, or -1 when unknown. The
	// object becomes visible only once the whole content is stored.
	Put(ctx context.Context, key string, r io.Reader, size int64, opts PutOptions) (Info, error)
	// Get opens key for streaming. rng nil reads the whole object.
	// The returned Info describes the whole object (Size is its full
	// length, not the range's). The caller closes the reader.
	Get(ctx context.Context, key string, rng *Range) (io.ReadCloser, Info, error)
	// Stat describes key without reading it.
	Stat(ctx context.Context, key string) (Info, error)
	// Delete removes key. A missing key is not an error.
	Delete(ctx context.Context, key string) error
	// List calls fn for every object whose key starts with prefix, in
	// no guaranteed order. An error from fn stops the walk and is
	// returned.
	List(ctx context.Context, prefix string, fn func(Info) error) error
	// Backend names the implementation (BackendLocal, BackendS3).
	Backend() string
}

// Presigner is implemented by backends that can hand out time-limited
// URLs a browser can download an object from directly.
type Presigner interface {
	// PresignGet returns a GET URL for key valid for ttl. filename,
	// when not empty, is sent back as an attachment Content-Disposition.
	PresignGet(ctx context.Context, key string, ttl time.Duration, filename string) (string, error)
}

// CheckKey validates an object key: a relative slash-separated path
// with no empty segments, no segment starting with "." (which also
// rules out "." and "..", and keeps the Local backend's temporary
// files and the data dir's dot-files out of the key space), and no
// backslashes or control characters. Both backends enforce it so a key valid on one is valid
// on the other.
func CheckKey(key string) error {
	if key == "" || len(key) > 1024 || strings.HasPrefix(key, "/") || strings.ContainsAny(key, "\\\x00") {
		return fmt.Errorf("%w %q", ErrInvalidKey, key)
	}
	for _, seg := range strings.Split(key, "/") {
		if seg == "" || strings.HasPrefix(seg, ".") {
			return fmt.Errorf("%w %q", ErrInvalidKey, key)
		}
		for _, r := range seg {
			if r < 0x20 || r == 0x7f {
				return fmt.Errorf("%w %q", ErrInvalidKey, key)
			}
		}
	}
	return nil
}

// checkPrefix validates a List prefix: empty, or a key-shaped string
// that may end in "/".
func checkPrefix(prefix string) error {
	if prefix == "" {
		return nil
	}
	return CheckKey(strings.TrimSuffix(prefix, "/"))
}

// notExist wraps ErrNotExist with the key.
func notExist(key string) error { return fmt.Errorf("objstore: %s: %w", key, ErrNotExist) }

// ReadAll reads a whole (small) object. Callers use it only for
// objects with a known small bound (manifests, signatures).
func ReadAll(ctx context.Context, s Store, key string, limit int64) ([]byte, error) {
	r, _, err := s.Get(ctx, key, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("objstore: %s is larger than %d bytes", key, limit)
	}
	return data, nil
}

// PutBytes stores a small in-memory object.
func PutBytes(ctx context.Context, s Store, key string, data []byte, opts PutOptions) error {
	_, err := s.Put(ctx, key, bytes.NewReader(data), int64(len(data)), opts)
	return err
}
