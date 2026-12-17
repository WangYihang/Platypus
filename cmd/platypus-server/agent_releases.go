package main

import (
	"context"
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
//  2. the tree embedded in a "full" build
//  3. the official GitHub Release of this version, fetched lazily,
//     verified and cached in the object store under
//     release-cache/<version>/ (<data-dir>/release-cache/<version> on
//     the local backend)
//
// With the S3 object backend, releases/ in the bucket comes first.
//
// With none of them the routes still answer, with 503 and the reason.
func registerDistributor(rest *gin.Engine, cfg *config.Options, settingsReg *settings.Registry, objects objstore.Store) {
	store, source := agentReleaseStore(cfg, objects)
	core.RegisterDistributorRoutes(rest, core.DistributorArgs{
		Settings: settingsReg,
		Store:    store,
	})
	if u, ok := store.(artifact.Unavailable); ok {
		log.L.Warn("distributor_no_agent_binaries", "reason", u.Reason)
		return
	}
	log.L.Info("distributor_enabled", "source", source)
}

func agentReleaseStore(cfg *config.Options, objects objstore.Store) (artifact.Store, string) {
	if objects.Backend() != objstore.BackendLocal {
		bucket := &artifact.ObjectStore{Objects: objects, Root: releasesPrefix}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if bucket.HasReleases(ctx) {
			return bucket, objects.Backend() + ":" + releasesPrefix
		}
	}
	if dir := cfg.ReleasesDir(); fileExistsDir(dir) {
		store, err := artifact.NewLocalStore(dir)
		if err == nil {
			return store, dir
		}
		log.L.Warn("distributor_local_store_failed", "root", dir, "error", err.Error())
	}
	if fsys := bundled.Sub("releases"); fsys != nil {
		return artifact.NewFSStore(fsys), "embedded"
	}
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

// releaseClient returns a client for this version's GitHub Release, or
// nil and why downloads are not possible.
func releaseClient(cfg *config.Options) (*releases.Client, string) {
	hint := "publish agent binaries under " + cfg.ReleasesDir() + " (task release:dev)"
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
