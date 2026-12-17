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
	"github.com/WangYihang/Platypus/internal/objstore"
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
// asked for, checked against the manifest's sha256, and cached in the
// object store; later requests (from any replica) stream from there.
type AgentStore struct {
	Client *Client
	// Objects caches the manifest and binaries of this one release
	// under KeyPrefix, e.g. "release-cache/v2.0.0/" (on the local backend
	// that is <data-dir>/release-cache/v2.0.0).
	Objects   objstore.Store
	KeyPrefix string

	mu       sync.Mutex // guards the manifest state below
	dlMu     sync.Mutex // serialises binary downloads
	raw, sig []byte
	man      *agentManifest
	failedAt time.Time
	lastErr  error
	// verified holds the asset keys whose stored content this process
	// has hashed (or written) and found to match the manifest.
	verified map[string]bool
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
	objKey := s.KeyPrefix + "assets/" + path.Base(art.Key)
	if err := s.ensureAsset(ctx, art, objKey); err != nil {
		return nil, 0, "", unavailable(err)
	}
	r, info, err := s.Objects.Get(ctx, objKey, nil)
	if err != nil {
		return nil, 0, "", err
	}
	return r, info.Size, "", nil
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

// ensureAsset makes sure key holds art: a copy this process already
// checked, a stored copy whose sha256 matches, or a fresh verified
// download. Serialised so two installs don't download the same binary
// twice; replicas racing on the same key write the same bytes.
func (s *AgentStore) ensureAsset(ctx context.Context, art manifestArtifact, key string) error {
	s.dlMu.Lock()
	defer s.dlMu.Unlock()
	if s.verified[key] {
		return nil
	}
	if sum, err := objstore.HashObject(ctx, s.Objects, key); err == nil && strings.EqualFold(sum, art.SHA256) {
		s.markVerified(key)
		return nil
	}
	tmpDir, err := os.MkdirTemp("", "platypus-agent-download-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()
	tmp := filepath.Join(tmpDir, path.Base(art.Key))
	if err := s.Client.Download(ctx, art.Key, art.SHA256, tmp); err != nil {
		return err
	}
	f, err := os.Open(tmp) //nolint:gosec // G304: our own temp file
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if _, err := s.Objects.Put(ctx, key, f, st.Size(), objstore.PutOptions{SHA256: strings.ToLower(art.SHA256)}); err != nil {
		return err
	}
	s.markVerified(key)
	return nil
}

func (s *AgentStore) markVerified(key string) {
	if s.verified == nil {
		s.verified = map[string]bool{}
	}
	s.verified[key] = true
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
	raw, sig, err := s.readCache(ctx)
	if err != nil {
		raw, sig, err = s.Client.Signed(ctx, AgentManifestAsset)
	}
	if err == nil {
		err = s.accept(ctx, raw, sig)
	}
	if err != nil {
		s.lastErr, s.failedAt = err, time.Now()
		return unavailable(err)
	}
	s.lastErr = nil
	return nil
}

func (s *AgentStore) cacheKey() string { return s.KeyPrefix + AgentManifestAsset }

// maxManifestBytes bounds the cached manifest and signature reads.
const maxManifestBytes = 4 << 20

func (s *AgentStore) readCache(ctx context.Context) (raw, sig []byte, err error) {
	if raw, err = objstore.ReadAll(ctx, s.Objects, s.cacheKey(), maxManifestBytes); err != nil {
		return nil, nil, err
	}
	if sig, err = objstore.ReadAll(ctx, s.Objects, s.cacheKey()+SignatureSuffix, maxManifestBytes); err != nil {
		return nil, nil, err
	}
	if err := Verify(s.Client.Key, raw, sig); err != nil {
		return nil, nil, err
	}
	return raw, sig, nil
}

// accept parses a verified manifest and writes it to the cache.
func (s *AgentStore) accept(ctx context.Context, raw, sig []byte) error {
	var m agentManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return fmt.Errorf("parse %s: %w", AgentManifestAsset, err)
	}
	if len(m.Artifacts) == 0 {
		return errors.New(AgentManifestAsset + " lists no artifacts")
	}
	// Signature first: a reader needs both, and the manifest without
	// its signature is ignored.
	if err := objstore.PutBytes(ctx, s.Objects, s.cacheKey()+SignatureSuffix, sig, objstore.PutOptions{}); err == nil {
		_ = objstore.PutBytes(ctx, s.Objects, s.cacheKey(), raw, objstore.PutOptions{ContentType: "application/json"})
	}
	s.raw, s.sig, s.man = raw, sig, &m
	return nil
}
