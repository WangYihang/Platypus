package server

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/objstore/objstoretest"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

func TestObjectsMigrate(t *testing.T) {
	endpoint, user, secret, bucket := objstoretest.Endpoint(t)
	dataDir := t.TempDir()
	files := map[string]string{
		"recordings/a.cast":                        "cast",
		"release-cache/v2.0.0/agent-manifest.json": "{}",
		"releases/manifest/stable.json":            "{}",
		"plugin-artifacts/p/1/abc/plugin.wasm":     "wasm",
		"platypus.db":                              "not an object",
	}
	for k, v := range files {
		p := filepath.Join(dataDir, filepath.FromSlash(k))
		_ = os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, []byte(v), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// The last part is 001 in every run, and a bucket may outlive one.
	prefix := "migrate-" + filepath.Base(filepath.Dir(dataDir))
	cfg := &config.Options{
		DataDir: dataDir, ObjectsS3Endpoint: endpoint, ObjectsS3Bucket: bucket, ObjectsS3Prefix: prefix,
		ObjectsS3PathStyle: true, ObjectsS3AccessKeyID: user, ObjectsS3SecretAccessKey: secret,
	}
	var out bytes.Buffer
	if code := runObjects(cfg, objectsMigrateCmd{To: "s3", Verify: true}, &out); code != 0 {
		t.Fatalf("migrate exit %d:\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "4 copied") {
		t.Fatalf("output:\n%s", out.String())
	}
	out.Reset()
	if code := runObjects(cfg, objectsMigrateCmd{To: "s3"}, &out); code != 0 || !strings.Contains(out.String(), "0 copied (0 bytes), 4 already in the bucket") {
		t.Fatalf("second run exit %d:\n%s", code, out.String())
	}
	dst, err := objstore.NewS3(cfg.ObjectsS3Config())
	if err != nil {
		t.Fatal(err)
	}
	got, err := objstore.ReadAll(context.Background(), dst, "recordings/a.cast", 100)
	if err != nil || string(got) != "cast" {
		t.Fatalf("bucket copy = %q, %v", got, err)
	}
	if _, err := dst.Stat(context.Background(), "platypus.db"); err == nil {
		t.Fatal("migrated the database")
	}
}

func TestObjectsMigrateNeedsBucket(t *testing.T) {
	var out bytes.Buffer
	if code := runObjects(&config.Options{DataDir: t.TempDir()}, objectsMigrateCmd{To: "s3"}, &out); code == 0 {
		t.Fatal("migrate without a bucket succeeded")
	}
}
