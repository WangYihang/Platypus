package main

import (
	"context"
	"errors"
	"fmt"
	"io"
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

// objectPrefixes is everything objects migrate copies.
var objectPrefixes = []string{recordingsPrefix, releasesPrefix, releaseCachePrefix, pluginsPrefix, operations.BuildsPrefix}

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

// objectsCmd is `platypus-server objects ...`.
type objectsCmd struct {
	Migrate objectsMigrateCmd `cmd:"" help:"Copy the large files under --data-dir (recordings, releases, release cache, plugin artefacts, plugin builds of bulk tasks) to the S3 bucket configured by --objects-s3-*. Idempotent: objects already there with the same sha256 are skipped, so an interrupted run can be repeated. Run it before switching --objects-backend to s3."`
}

type objectsMigrateCmd struct {
	To     string `name:"to" enum:"s3" default:"s3" help:"Destination backend (s3)."`
	DryRun bool   `name:"dry-run" help:"List what would be copied without writing."`
	Verify bool   `name:"verify" default:"true" negatable:"" help:"Re-read every copied object from the bucket and compare its sha256 with the local file (--no-verify trusts sizes and the client's transfer checksums)."`
}

// runObjects implements `platypus-server objects migrate`.
func runObjects(cfg *config.Options, c objectsMigrateCmd, out io.Writer) int {
	if err := cfg.ValidateS3(); err != nil {
		fmt.Fprintln(os.Stderr, "platypus-server: error:", err)
		return 1
	}
	ctx := context.Background()
	src, err := objstore.NewLocal(cfg.DataDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "platypus-server: error:", err)
		return 1
	}
	dst, err := objstore.Open(ctx, objstore.Config{Backend: c.To, S3: cfg.ObjectsS3Config()})
	if err != nil {
		fmt.Fprintln(os.Stderr, "platypus-server: error:", err)
		return 1
	}
	fmt.Fprintf(out, "copying %v from %s to s3://%s/%s\n", objectPrefixes, cfg.DataDir, cfg.ObjectsS3Bucket, cfg.ObjectsS3Prefix)
	stats, err := objstore.Copy(ctx, src, dst, objectPrefixes, objstore.CopyOptions{
		Verify: c.Verify, DryRun: c.DryRun,
		Progress: func(key string, size int64, action objstore.CopyAction) {
			fmt.Fprintf(out, "%-10s %12d  %s\n", action, size, key)
		},
	})
	verb := "copied"
	if c.DryRun {
		verb = "to copy"
	}
	fmt.Fprintf(out, "%d %s (%d bytes), %d already in the bucket\n", stats.Copied, verb, stats.Bytes, stats.Skipped)
	if err != nil {
		fmt.Fprintln(os.Stderr, "platypus-server: error:", err)
		return 1
	}
	if !c.DryRun {
		fmt.Fprintln(out, "done; set --objects-backend s3 (PLATYPUS_OBJECTS_BACKEND=s3) and restart. The local files are left in place.")
	}
	return 0
}
