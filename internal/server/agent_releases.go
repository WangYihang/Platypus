package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/bundled"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/core/artifact"
	"github.com/WangYihang/Platypus/internal/ipinfo"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/releases"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/utils/config"
	"github.com/WangYihang/Platypus/pkg/version"
)

// registerDistributor mounts the manifest / artifact / install routes
// over the first source of agent binaries that exists:
//
//  1. <data-dir>/releases, published by an operator or `task release:dev`
//  2. the tree of the container image (imageReleasesDir)
//  3. the tree embedded in a "full" build
//  4. the official GitHub Release of this version, fetched lazily,
//     verified and cached in the object store under
//     release-cache/<version>/ (<data-dir>/release-cache/<version> on
//     the local backend)
//
// With the S3 object backend, releases/ in the bucket comes first. A
// tree in the bucket or in the data directory outlives an upgrade of the
// server; one that is older than the server is passed over (outdated).
//
// The image has the agents for the most common platforms only. The others
// come from source 4 beside it, with a manifest and signature of their own.
//
// With none of them the routes still answer, with 503 and the reason.
func registerDistributor(rest *gin.Engine, cfg *config.Options, settingsReg *settings.Registry, objects objstore.Store) *core.Distributor {
	store, source := agentReleaseStore(cfg, objects, settingsReg.DistributorChannel())
	args := core.DistributorArgs{Settings: settingsReg, Store: store}
	if source == imageReleasesDir() {
		args.Fallback, _ = officialRelease(cfg, objects)
	}
	dist := core.RegisterDistributorRoutes(rest, args)
	if u, ok := store.(artifact.Unavailable); ok {
		log.L.Warn("distributor_no_agent_binaries", "reason", u.Reason)
		return dist
	}
	log.L.Info("distributor_enabled", "source", source)
	return dist
}

func agentReleaseStore(cfg *config.Options, objects objstore.Store, channel string) (artifact.Store, string) {
	if objects.Backend() != objstore.BackendLocal {
		bucket := &artifact.ObjectStore{Objects: objects, Root: releasesPrefix}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		where := objects.Backend() + ":" + releasesPrefix
		if bucket.HasReleases(ctx) && !outdated(ctx, bucket, channel, where) {
			return bucket, where
		}
	}
	for _, dir := range []string{cfg.ReleasesDir(), imageReleasesDir()} {
		if !fileExistsDir(dir) {
			continue
		}
		store, err := artifact.NewLocalStore(dir)
		if err != nil {
			log.L.Warn("distributor_local_store_failed", "root", dir, "error", err.Error())
			continue
		}
		if !outdated(context.Background(), store, channel, dir) {
			return store, dir
		}
	}
	if fsys := bundled.Sub("releases"); fsys != nil {
		return artifact.NewFSStore(fsys), "embedded"
	}
	return officialRelease(cfg, objects)
}

// officialRelease is the GitHub Release of this version and its URL, or a
// store that says why there is none, and "".
func officialRelease(cfg *config.Options, objects objstore.Store) (artifact.Store, string) {
	client, reason := releaseClient(cfg)
	if client == nil {
		return artifact.Unavailable{Reason: reason}, ""
	}
	return &releases.AgentStore{
		Client:    client,
		Objects:   objects,
		KeyPrefix: releaseCachePrefix + version.Version + "/",
	}, client.URL
}

// imageReleasesDir is where the container image has its agents: under the
// prefix of the binary (/usr/local), outside the data volume, so that a
// new image brings its own.
var imageReleasesDir = func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(exe), "..", "share", "platypus", "releases")
}

// outdated reports whether the tree in store is of a release before this
// server's: one left by an earlier server, such as the image of
// v2.0.0-rc.1, which put its agents into the data volume. Serving it
// would offer no upgrade and install the old agent on new hosts. A dev
// tree, or one whose manifest cannot be read, is the operator's own and
// stays in use. Nothing is deleted.
func outdated(ctx context.Context, store artifact.Store, channel, where string) bool {
	var manifest struct {
		Version string `json:"version"`
	}
	raw, err := store.GetObject(ctx, fmt.Sprintf(artifact.ManifestKeyFmt, channel))
	if err == nil {
		err = json.Unmarshal(raw, &manifest)
	}
	if err != nil {
		log.L.Warn("agent_releases_unreadable", "source", where, "channel", channel, "error", err.Error())
		return false
	}
	if !version.OlderRelease(manifest.Version, version.Version) {
		return false
	}
	log.L.Warn("agent_releases_outdated", "source", where, "agent_version", manifest.Version, "server_version", version.Version,
		"hint", "not used, because these agents are older than this server; delete "+where+" to end this warning, or publish newer agents there")
	return true
}

// releaseClient returns a client for this version's GitHub Release, or
// nil and why downloads are not possible.
func releaseClient(cfg *config.Options) (*releases.Client, string) {
	hint := "publish agent binaries under " + cfg.ReleasesDir() + " (task release:dev) and restart the server"
	if cfg.ReleaseURL == "" || cfg.ReleaseURL == "off" {
		return nil, "release downloads are off (--release-url); " + hint
	}
	if version.IsDev(version.Version) {
		return nil, "dev build " + version.Version + " has no GitHub Release to download from; " + hint
	}
	key, err := releases.ParsePublicKey(releases.PublicKey)
	if err != nil {
		return nil, "this build has no release signing key to verify downloads with; " + hint
	}
	return &releases.Client{
		URL: releases.ReleaseURL(cfg.ReleaseURL, version.Repo, version.Version),
		Key: key,
	}, ""
}

// startGeo points the ip2region lookup at <data-dir>/geo and fills it:
// from a full build's embedded copy, else in the background from the
// release. Geo data is optional; failures only log.
func startGeo(ctx context.Context, cfg *config.Options) {
	dir := filepath.Join(cfg.DataDir, "geo")
	unpackBundledGeo(dir)
	ipinfo.SetDataDir(dir)
	var missing []string
	haveV4, haveV6 := ipinfo.Available()
	for i, have := range []bool{haveV4, haveV6} {
		if !have {
			missing = append(missing, ipinfo.Filenames()[i])
		}
	}
	if len(missing) == 0 {
		return
	}
	client, reason := releaseClient(cfg)
	if client == nil {
		log.L.Info("geo_download_skipped", "missing", missing, "reason", reason)
		return
	}
	go func() {
		wrote, err := client.FetchFiles(ctx, dir, missing...)
		if len(wrote) > 0 {
			ipinfo.SetDataDir(dir)
			log.L.Info("geo_downloaded", "files", wrote, "dir", dir)
		}
		if err != nil {
			log.L.Warn("geo_download_failed", "error", err.Error(),
				"hint", "geo / ISP columns stay empty; place the ip2region xdb files in "+dir)
		}
	}()
}

// unpackBundledGeo copies a full build's embedded xdb files into dir
// (once), so ipinfo can open them like any other file.
func unpackBundledGeo(dir string) {
	fsys := bundled.Sub("geo")
	if fsys == nil {
		return
	}
	for _, name := range ipinfo.Filenames() {
		dst := filepath.Join(dir, name)
		if fileExists(dst) {
			continue
		}
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			continue
		}
		if err := writeFileMkdir(dst, data); err != nil {
			log.L.Warn("geo_unpack_failed", "file", dst, "error", err.Error())
		}
	}
}

func writeFileMkdir(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// fileExistsDir returns true when path is a directory. Used to gate
// the distributor wiring on the presence of a populated
// <data_dir>/releases tree.
func fileExistsDir(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.IsDir()
}
