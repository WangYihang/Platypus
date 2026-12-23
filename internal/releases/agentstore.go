package releases

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/core/artifact"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/objstore"
)

// After a failure the next fetch waits, so an offline server does not hit
// GitHub on every install-dialog poll: retryFirst, then twice as long each
// time, up to retryMost.
const (
	retryFirst = 5 * time.Second
	retryMost  = 5 * time.Minute
)

// retryDelay is the wait after that many failures in a row, less up to a
// quarter, so that several replicas do not ask at once.
func retryDelay(failures int) time.Duration {
	d := retryFirst
	for i := 1; i < failures && d < retryMost; i++ {
		d *= 2
	}
	d = min(d, retryMost)
	return d - rand.N(d/4) //nolint:gosec // only spreads the retries
}

// How long a fetch may take. Anyone can cause one, and leave.
const (
	manifestFetchTimeout = time.Minute
	assetFetchTimeout    = 10 * time.Minute
)

// fetch is one attempt to get something from the release.
type fetch struct {
	done chan struct{} // closed at the end
	err  error
	// failures counts those in a row, this one included; retryAt is when
	// the next attempt may start, zero while this one runs.
	failures int
	retryAt  time.Time
}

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

	mu       sync.Mutex // guards what follows
	raw, sig []byte
	man      *agentManifest
	// fetches are the running ones, and those that failed lately, by what
	// they fetch.
	fetches map[string]*fetch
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

// once runs get for what, unless that runs already or failed and is not to
// be tried again yet, and waits for its end or that of ctx. get goes on without
// ctx: others wait for it too, and the next one who asks needs its result.
func (s *AgentStore) once(ctx context.Context, what string, limit time.Duration, get func(context.Context) error) error {
	s.mu.Lock()
	f := s.fetches[what]
	if f == nil || !f.retryAt.IsZero() && !time.Now().Before(f.retryAt) {
		failures := 0
		if f != nil {
			failures = f.failures
		}
		f = &fetch{done: make(chan struct{}), failures: failures}
		if s.fetches == nil {
			s.fetches = map[string]*fetch{}
		}
		s.fetches[what] = f
		go func() {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), limit)
			defer cancel()
			err := log.Guard("fetch "+what, func() error { return get(ctx) })
			s.mu.Lock()
			defer s.mu.Unlock()
			if f.err = err; err == nil {
				delete(s.fetches, what)
			} else {
				f.failures++
				f.retryAt = time.Now().Add(retryDelay(f.failures))
			}
			close(f.done)
		}()
	}
	s.mu.Unlock()
	select {
	case <-f.done:
		return f.err
	case <-ctx.Done():
		return fmt.Errorf("still fetching %s: %w", what, ctx.Err())
	}
}

// ensureAsset makes sure key holds art: a copy this process already
// checked, a stored copy whose sha256 matches, or a fresh verified
// download. Replicas racing on the same key write the same bytes.
func (s *AgentStore) ensureAsset(ctx context.Context, art manifestArtifact, key string) error {
	s.mu.Lock()
	verified := s.verified[key]
	s.mu.Unlock()
	if verified {
		return nil
	}
	return s.once(ctx, key, assetFetchTimeout, func(ctx context.Context) error { return s.fetchAsset(ctx, art, key) })
}

func (s *AgentStore) fetchAsset(ctx context.Context, art manifestArtifact, key string) error {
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
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.verified == nil {
		s.verified = map[string]bool{}
	}
	s.verified[key] = true
}

// load makes the verified manifest available: from memory, from the
// on-disk cache (re-verified), or from the release.
func (s *AgentStore) load(ctx context.Context) error {
	s.mu.Lock()
	loaded := s.man != nil
	s.mu.Unlock()
	if loaded {
		return nil
	}
	err := s.once(ctx, AgentManifestAsset, manifestFetchTimeout, func(ctx context.Context) error {
		raw, sig, err := s.readCache(ctx)
		if err != nil {
			raw, sig, err = s.Client.Signed(ctx, AgentManifestAsset)
		}
		if err != nil {
			return err
		}
		return s.accept(ctx, raw, sig)
	})
	if err != nil {
		return unavailable(err)
	}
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
	s.mu.Lock()
	defer s.mu.Unlock()
	s.raw, s.sig, s.man = raw, sig, &m
	return nil
}
