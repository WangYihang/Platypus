// Package objstore keeps the large files, on the local disk (keys are paths
// under the data directory) or in S3, which several replicas can share.
//
// Reads and writes stream, so no caller holds a whole object in memory.
//
// Keys are written once: they hold a random id or the hash of the content, so
// two replicas that write one key write the same bytes, without a lock. Put is
// atomic: a reader sees the old object, none, or the whole new one.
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
	// PresignGet returns a GET URL for key valid for ttl.
	PresignGet(ctx context.Context, key string, ttl time.Duration, as SentAs) (string, error)
}

// SentAs are the headers that a presigned GET is answered with. An empty field
// leaves that of the object.
type SentAs struct {
	Filename string // for saving it: an attachment
	Type     string
	Encoding string
}

// CheckKey accepts a relative path with slashes, without empty segments,
// backslashes or control characters. No segment may begin with ".": that rules
// out ".." and keeps temporary files and dot-files apart. Both backends
// enforce it, so a key is valid on both or on none.
func CheckKey(key string) error {
	if key == "" || len(key) > 1024 || strings.HasPrefix(key, "/") || strings.ContainsAny(key, "\\\x00") {
		return fmt.Errorf("%w %q", ErrInvalidKey, key)
	}
	for seg := range strings.SplitSeq(key, "/") {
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
