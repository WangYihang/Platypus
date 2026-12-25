package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/ops"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// Object-store key prefixes of the server's large files. On the local
// backend each is the same-named directory under --data-dir.
const (
	recordingsPrefix   = "recordings/"
	releasesPrefix     = "releases/"
	releaseCachePrefix = "release-cache/"
	pluginsPrefix      = "plugin-artifacts/"
)

// ObjectPrefixes is everything objects migrate copies.
var ObjectPrefixes = []string{recordingsPrefix, releasesPrefix, releaseCachePrefix, pluginsPrefix, operations.BuildsPrefix, operations.HeldFilesPrefix}

// objectsProbeTTL caches the /readyz object-store check.
const objectsProbeTTL = 10 * time.Second

// openObjects opens the configured object store, exiting when a
// remote one is unreachable: recordings and agent downloads would fail
// later otherwise.
func openObjects(ctx context.Context, cfg *config.Options) objstore.Store {
	store, err := objstore.Open(ctx, cfg.ObjectsConfig())
	if err != nil {
		log.Error("object store: %v", err)
		os.Exit(1)
	}
	attrs := []any{"backend", store.Backend()}
	if cfg.ObjectsBackend == objstore.BackendS3 {
		attrs = append(attrs, "bucket", cfg.ObjectsS3Bucket, "prefix", cfg.ObjectsS3Prefix, "endpoint", cfg.ObjectsS3Endpoint)
	} else {
		attrs = append(attrs, "root", cfg.DataDir)
	}
	log.L.Info("object_store_ready", attrs...)
	return store
}

// recordingSpoolDir holds live terminal recordings until they finish
// and are uploaded. Always local, per replica.
func recordingSpoolDir(cfg *config.Options) string {
	return filepath.Join(cfg.DataDir, "spool", "recordings")
}

// objectsCheck is the /readyz check of a remote object store: a Stat
// of a key that need not exist proves the bucket answers and the
// credentials work. The local backend is covered by data_dir.
func objectsCheck(store objstore.Store) (ops.Check, bool) {
	if store == nil || store.Backend() == objstore.BackendLocal {
		return ops.Check{}, false
	}
	return ops.Check{Name: "objects", Fn: ops.Cached(objectsProbeTTL, func(ctx context.Context) error {
		_, err := store.Stat(ctx, "readyz-probe")
		if err == nil || errors.Is(err, objstore.ErrNotExist) {
			return nil
		}
		log.L.Debug("readyz.objects_failed", "error", err.Error())
		return errors.New("object store unreachable")
	})}, true
}
