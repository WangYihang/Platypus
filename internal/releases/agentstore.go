package releases

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/core/artifact"
)

// retryAfter throttles refetching the manifest after a failure, so an
// offline server does not hit GitHub on every install-dialog poll.
const retryAfter = time.Minute

// manifestArtifact is the slice of core.ManifestArtifact this store
// needs (core imports artifact, so the type cannot be shared).
type manifestArtifact struct {
	OS     string `json:"os"`
	Arch   string `json:"arch"`
	Key    string `json:"key"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type agentManifest struct {
	Version   string             `json:"version"`
	Artifacts []manifestArtifact `json:"artifacts"`
}

// AgentStore is an artifact.Store backed by a GitHub Release. The
// signed agent manifest is fetched on first use and served, unchanged,
// for every channel (agents verify the same signature again before
// self-upgrading). An agent binary is downloaded the first time it is
// asked for, checked against the manifest's sha256, and cached under
// Dir; later requests are served from disk.
type AgentStore struct {
	Client *Client
	// Dir caches the manifest and binaries of this one release,
	// e.g. <data-dir>/release-cache/v2.0.0.
	Dir string

	mu       sync.Mutex // guards the manifest state below
	dlMu     sync.Mutex // serialises binary downloads
	raw, sig []byte
	man      *agentManifest
	failedAt time.Time
	lastErr  error
}

var _ artifact.Store = (*AgentStore)(nil)

// Prefix is empty.
func (s *AgentStore) Prefix() string { return "" }

// unavailable wraps err so the Distributor answers 503 with it.
func unavailable(err error) error {
	return fmt.Errorf("%w: official release: %w", artifact.ErrUnavailable, err)
}

// GetObject serves manifest/<channel>.json and its .sig.
func (s *AgentStore) GetObject(ctx context.Context, key string) ([]byte, error) {
	if !strings.HasPrefix(key, "manifest/") {
		return nil, fmt.Errorf("artifact: %s: %w", key, os.ErrNotExist)
	}
	if err := s.load(ctx); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.HasSuffix(key, ".json"+SignatureSuffix) {
		return s.sig, nil
	}
	return s.raw, nil
}

// GetObjectReader serves an agent binary named in the manifest,
// downloading and verifying it on first use.
func (s *AgentStore) GetObjectReader(ctx context.Context, key string) (io.ReadCloser, int64, string, error) {
	art, err := s.artifactFor(ctx, key)
	if err != nil {
		return nil, 0, "", err
	}
	dst := filepath.Join(s.Dir, "assets", path.Base(art.Key))
	if err := s.ensureAsset(ctx, art, dst); err != nil {
		return nil, 0, "", unavailable(err)
	}
	f, err := os.Open(dst) //nolint:gosec // G304: name comes from the verified manifest
	if err != nil {
		return nil, 0, "", err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, 0, "", err
	}
	return f, info.Size(), "", nil
}

func (s *AgentStore) artifactFor(ctx context.Context, key string) (manifestArtifact, error) {
	if err := s.load(ctx); err != nil {
		return manifestArtifact{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.man.Artifacts {
		if a.Key == key {
			return a, nil
		}
	}
	return manifestArtifact{}, fmt.Errorf("artifact: %s not in the release manifest: %w", key, os.ErrNotExist)
}

// ensureAsset downloads art to dst unless a verified copy is there.
// Serialised so two installs don't download the same binary twice.
func (s *AgentStore) ensureAsset(ctx context.Context, art manifestArtifact, dst string) error {
	s.dlMu.Lock()
	defer s.dlMu.Unlock()
	if fileSHA256(dst) == strings.ToLower(art.SHA256) {
		return nil
	}
	return s.Client.Download(ctx, art.Key, art.SHA256, dst)
}

// load makes the verified manifest available: from memory, from the
// on-disk cache (re-verified), or from the release.
func (s *AgentStore) load(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.man != nil {
		return nil
	}
	if s.lastErr != nil && time.Since(s.failedAt) < retryAfter {
		return unavailable(s.lastErr)
	}
	raw, sig, err := s.readCache()
	if err != nil {
		raw, sig, err = s.Client.Signed(ctx, AgentManifestAsset)
	}
	if err == nil {
		err = s.accept(raw, sig)
	}
	if err != nil {
		s.lastErr, s.failedAt = err, time.Now()
		return unavailable(err)
	}
	s.lastErr = nil
	return nil
}

func (s *AgentStore) cachePath() string { return filepath.Join(s.Dir, AgentManifestAsset) }

func (s *AgentStore) readCache() (raw, sig []byte, err error) {
	if raw, err = os.ReadFile(s.cachePath()); err != nil {
		return nil, nil, err
	}
	if sig, err = os.ReadFile(s.cachePath() + SignatureSuffix); err != nil {
		return nil, nil, err
	}
	if err := Verify(s.Client.Key, raw, sig); err != nil {
		return nil, nil, err
	}
	return raw, sig, nil
}

// accept parses a verified manifest and writes it to the cache.
func (s *AgentStore) accept(raw, sig []byte) error {
	var m agentManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return fmt.Errorf("parse %s: %w", AgentManifestAsset, err)
	}
	if len(m.Artifacts) == 0 {
		return errors.New(AgentManifestAsset + " lists no artifacts")
	}
	if err := os.MkdirAll(s.Dir, 0o700); err == nil {
		_ = os.WriteFile(s.cachePath(), raw, 0o600)
		_ = os.WriteFile(s.cachePath()+SignatureSuffix, sig, 0o600)
	}
	s.raw, s.sig, s.man = raw, sig, &m
	return nil
}
