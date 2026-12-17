package artifact

import (
	"context"
	"errors"
	"io"

	"github.com/WangYihang/Platypus/internal/objstore"
)

// maxSmallObject bounds GetObject (manifest + signature).
const maxSmallObject = 4 << 20

// ObjectStore is a Store over the server's object store, with the
// LocalStore layout under Root (e.g. "releases/"). With the S3 object
// backend, operators publish agent releases by uploading that tree to
// the bucket (objects migrate copies an existing <data-dir>/releases).
type ObjectStore struct {
	Objects objstore.Store
	Root    string
}

var _ Store = (*ObjectStore)(nil)

// Prefix is empty: Root is applied to every key internally.
func (s *ObjectStore) Prefix() string { return "" }

// GetObject reads a small object.
func (s *ObjectStore) GetObject(ctx context.Context, key string) ([]byte, error) {
	return objstore.ReadAll(ctx, s.Objects, s.Root+key, maxSmallObject)
}

// GetObjectReader streams an object.
func (s *ObjectStore) GetObjectReader(ctx context.Context, key string) (io.ReadCloser, int64, string, error) {
	r, info, err := s.Objects.Get(ctx, s.Root+key, nil)
	if err != nil {
		return nil, 0, "", err
	}
	return r, info.Size, info.ContentType, nil
}

// HasReleases reports whether Root holds at least one channel manifest.
func (s *ObjectStore) HasReleases(ctx context.Context) bool {
	errFound := errors.New("found")
	err := s.Objects.List(ctx, s.Root+"manifest/", func(objstore.Info) error { return errFound })
	return errors.Is(err, errFound)
}
