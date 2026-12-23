package server

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/objstore/objstoretest"
	"github.com/WangYihang/Platypus/internal/utils/config"
	"github.com/WangYihang/Platypus/pkg/version"
)

func releaseManifest(version string) string {
	return fmt.Sprintf(`{"version":%q,"channel":"stable","artifacts":[{"os":"linux","arch":"amd64","key":"k"}]}`, version)
}

// writeManifest fills dir like the tree of a release; "" leaves it out.
func writeManifest(t *testing.T, dir, manifest string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "manifest"), 0o700); err != nil {
		t.Fatal(err)
	}
	if manifest == "" {
		return
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest", "stable.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
}

// serveAs makes this process a server of the given version, whose image
// holds agents of that version when withImage is set.
func serveAs(t *testing.T, v string, withImage bool) (image string) {
	t.Helper()
	oldVersion, oldDir := version.Version, imageReleasesDir
	t.Cleanup(func() { version.Version, imageReleasesDir = oldVersion, oldDir })
	image = filepath.Join(t.TempDir(), "image")
	version.Version, imageReleasesDir = v, func() string { return image }
	if withImage {
		writeManifest(t, image, releaseManifest(v))
	}
	return image
}

// A data directory outlives the server that filled it. What an older
// server left there must not hide the agents of this one; what the
// operator put there stays in use.
func TestAgentReleaseStoreAfterAnUpgrade(t *testing.T) {
	const server = "v2.0.0-rc.2"
	for _, tc := range []struct {
		name, manifest string
		dataDir        bool // whether <data-dir>/releases is used
	}{
		{"older", releaseManifest("v2.0.0-rc.1"), false},
		{"older, without the v", releaseManifest("1.9.0"), false},
		{"equal", releaseManifest(server), true},
		{"newer", releaseManifest("v2.0.0"), true},
		{"damaged", `{"version":`, true},
		{"no manifest", "", true},
		{"dev", releaseManifest("0.0.0-dev"), true},
		{"dev of a commit", releaseManifest("v0.0.0-dev+0b7fbe69"), true},
		{"not a version", releaseManifest("our-build-7"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			image := serveAs(t, server, true)
			cfg := &config.Options{DataDir: t.TempDir()}
			writeManifest(t, cfg.ReleasesDir(), tc.manifest)
			want := image
			if tc.dataDir {
				want = cfg.ReleasesDir()
			}
			store, source := agentReleaseStore(cfg, localObjects(t, cfg), "stable")
			if source != want {
				t.Fatalf("source = %s; want %s", source, want)
			}
			if !tc.dataDir {
				if got := (&core.Distributor{Store: store}).LivePlatforms(context.Background()).Version; got != server {
					t.Errorf("agents offered: %q; want %s", got, server)
				}
			}
			if _, err := os.Stat(cfg.ReleasesDir()); err != nil {
				t.Errorf("the operator's directory is gone: %v", err)
			}
		})
	}

	t.Run("older, no image", func(t *testing.T) {
		serveAs(t, server, false)
		cfg := &config.Options{DataDir: t.TempDir(), ReleaseURL: "off"}
		writeManifest(t, cfg.ReleasesDir(), releaseManifest("v2.0.0-rc.1"))
		if _, source := agentReleaseStore(cfg, localObjects(t, cfg), "stable"); source != "" {
			t.Errorf("source = %s; want none, with release downloads off", source)
		}
	})
	t.Run("dev server", func(t *testing.T) {
		serveAs(t, version.DevVersion, false)
		cfg := &config.Options{DataDir: t.TempDir()}
		writeManifest(t, cfg.ReleasesDir(), releaseManifest("v2.0.0-rc.1"))
		if _, source := agentReleaseStore(cfg, localObjects(t, cfg), "stable"); source != cfg.ReleasesDir() {
			t.Errorf("source = %s; want %s", source, cfg.ReleasesDir())
		}
	})
}

// `objects migrate` copies the tree into the bucket, where it gets old in
// the same way.
func TestAgentReleaseStoreInBucket(t *testing.T) {
	const server = "v2.0.0-rc.2"
	image := serveAs(t, server, true)
	objects := objstoretest.S3(t)
	for tree, want := range map[string]string{"v2.0.0-rc.1": image, server: "s3:releases/"} {
		if err := objstore.PutBytes(context.Background(), objects, "releases/manifest/stable.json", []byte(releaseManifest(tree)), objstore.PutOptions{}); err != nil {
			t.Fatal(err)
		}
		if _, source := agentReleaseStore(&config.Options{DataDir: t.TempDir()}, objects, "stable"); source != want {
			t.Errorf("bucket with %s: source = %s; want %s", tree, source, want)
		}
	}
}

func localObjects(t *testing.T, cfg *config.Options) objstore.Store {
	t.Helper()
	objects, err := objstore.NewLocal(cfg.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	return objects
}
