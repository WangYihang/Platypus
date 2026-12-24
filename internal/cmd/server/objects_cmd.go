package server

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/server"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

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
	fmt.Fprintf(out, "copying %v from %s to s3://%s/%s\n", server.ObjectPrefixes, cfg.DataDir, cfg.ObjectsS3Bucket, cfg.ObjectsS3Prefix)
	stats, err := objstore.Copy(ctx, src, dst, server.ObjectPrefixes, objstore.CopyOptions{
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
