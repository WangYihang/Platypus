package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/WangYihang/Platypus/internal/releases"
	"github.com/WangYihang/Platypus/internal/storage"
)

// describeRelease writes release.json and its signature into dir. images is
// "server=PATH,agent=PATH", the files of `docker buildx build --metadata-file`.
func describeRelease(secretPath, dir, version, secureFromPath, images string) error {
	priv, err := loadSecret(secretPath)
	if err != nil {
		return err
	}
	secureFrom, err := os.ReadFile(secureFromPath) //nolint:gosec // G304: the maintainer's own path
	if err != nil {
		return err
	}
	r := &releases.Release{Version: version, SecureFrom: strings.TrimSpace(string(secureFrom)), Images: map[string]string{}}
	if r.Schema, err = storage.ExpectedSchemaVersion(); err != nil {
		return err
	}
	if r.SchemaRequires, err = storage.ExpectedSchemaRequires(); err != nil {
		return err
	}
	for part := range strings.SplitSeq(images, ",") {
		if name, path, ok := strings.Cut(part, "="); ok {
			if r.Images[name], err = imageDigest(path); err != nil {
				return err
			}
		}
	}
	if err := r.Check(); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(dir, releases.ReleaseAsset)
	if err := os.WriteFile(path, raw, 0o644); err != nil { //nolint:gosec // G306: a release asset
		return err
	}
	return writeSig(priv, path, raw)
}

func imageDigest(path string) (string, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // G304: written by release.sh
	if err != nil {
		return "", err
	}
	var meta struct {
		Digest string `json:"containerimage.digest"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	return meta.Digest, nil
}
