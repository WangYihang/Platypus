package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/objstore/objstoretest"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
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

// Every route that says which agents there are asks the distributor of
// this server.
func TestRoutesKnowTheAgentRelease(t *testing.T) {
	const server = "v2.0.0-rc.2"
	serveAs(t, server, true)
	s := newAccessServer(t)
	_, err := s.db.Hosts().Upsert(t.Context(), &storage.HostIdentity{
		ProjectID: s.here.id, MachineID: "m-old", Hostname: "old", OS: "linux", AgentID: "agent-old", BuildVersion: "v2.0.0-rc.1", SeenAt: time.Now().UTC(),
	})
	must(t, err)
	token, project := s.sessionOf(t, s.root.ID), "/api/v1/projects/"+s.here.id

	var offered struct {
		Version   string
		Platforms []struct{ OS, Arch string }
	}
	s.get(t, "/api/v1/install/platforms", token, &offered)
	if offered.Version != server || len(offered.Platforms) != 1 {
		t.Errorf("install/platforms: %+v; want %s for linux/amd64", offered, server)
	}
	var summary operations.UpgradeSummary
	s.get(t, project+"/agent_upgrades/summary", token, &summary)
	if summary.LatestAgentVersion != server || summary.OutdatedHosts != 1 {
		t.Errorf("agent_upgrades/summary: %+v; want one host older than %s", summary, server)
	}
	var list struct{ Hosts []struct{ Hostname string } }
	s.get(t, project+"/hosts?agent=outdated", token, &list)
	if len(list.Hosts) != 1 || list.Hosts[0].Hostname != "old" {
		t.Errorf("outdated hosts: %+v; want old", list.Hosts)
	}
	w := s.do(http.MethodPost, project+"/enrollment-presets/seed", token, "")
	if !strings.Contains(w.Body.String(), `"target_arch":"amd64"`) {
		t.Errorf("seeded presets: %d %s; want one for linux/amd64", w.Code, w.Body)
	}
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
