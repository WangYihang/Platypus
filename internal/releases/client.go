// Package releases fetches files of an official release from GitHub and
// verifies them.
//
// checksums.txt (sha256 of each file) and agent-manifest.json have detached
// Ed25519 signatures (<name>.sig, 64 raw bytes) of the release key, whose
// public half is in release builds (PublicKey, from
// scripts/release-signing.pub). A file is used only once its list has verified
// and its sha256 matches.
package releases

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// PublicKey is the release key in base64, set when linking:
//
//	-X github.com/WangYihang/Platypus/internal/releases.PublicKey=<base64>
//
// Dev builds have none and cannot fetch release files.
var PublicKey string

// DefaultBaseURL is where GitHub serves release assets; the tag is
// appended (…/releases/download/<tag>/<asset>).
const DefaultBaseURL = "https://github.com"

// Asset names every release publishes.
const (
	ChecksumsAsset     = "checksums.txt"
	AgentManifestAsset = "agent-manifest.json"
	SignatureSuffix    = ".sig"
)

// Limits for documents read into memory.
const (
	maxDocumentBytes = 4 << 20
	maxAssetBytes    = 512 << 20
)

// Errors callers (and tests) can tell apart.
var (
	ErrNoPublicKey = errors.New("releases: no release public key in this build")
	ErrSignature   = errors.New("releases: signature does not verify against the release public key")
	ErrChecksum    = errors.New("releases: checksum mismatch")
	ErrNotListed   = errors.New("releases: asset not listed in the signed checksums")
)

// ParsePublicKey decodes a base64 Ed25519 public key.
func ParsePublicKey(b64 string) (ed25519.PublicKey, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("releases: public key is not a base64 Ed25519 key")
	}
	return ed25519.PublicKey(raw), nil
}

// Client reads the assets of one release.
type Client struct {
	// URL is the release's asset directory, e.g.
	// https://github.com/WangYihang/Platypus/releases/download/v2.0.0.
	URL string
	// Key verifies signatures. Nil fails every fetch with ErrNoPublicKey.
	Key ed25519.PublicKey
	// HTTP defaults to a client with a 5 minute timeout.
	HTTP *http.Client
}

// ReleaseURL is the asset directory of tag in repo ("owner/name") under
// base (DefaultBaseURL, or a mirror).
func ReleaseURL(base, repo, tag string) string {
	return strings.TrimRight(base, "/") + "/" + repo + "/releases/download/" + tag
}

// ClientFor returns a client for the release tag of repo, or why there can be
// none: base is --release-url, which may be off, and the key is of this build.
func ClientFor(base, repo, tag string) (*Client, error) {
	if base == "" || base == "off" {
		return nil, errors.New("release downloads are off (--release-url)")
	}
	key, err := ParsePublicKey(PublicKey)
	if err != nil {
		return nil, errors.New("this build has no release signing key to verify downloads with")
	}
	return &Client{URL: ReleaseURL(base, repo, tag), Key: key}, nil
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 5 * time.Minute}
}

// open GETs one asset.
func (c *Client) open(ctx context.Context, name string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.URL, "/")+"/"+name, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("releases: fetch %s: %w", name, err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("releases: fetch %s: HTTP %d", name, resp.StatusCode)
	}
	return resp.Body, nil
}

func (c *Client) fetch(ctx context.Context, name string) ([]byte, error) {
	body, err := c.open(ctx, name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()
	data, err := io.ReadAll(io.LimitReader(body, maxDocumentBytes+1))
	if err != nil {
		return nil, fmt.Errorf("releases: read %s: %w", name, err)
	}
	if len(data) > maxDocumentBytes {
		return nil, fmt.Errorf("releases: %s is larger than %d bytes", name, maxDocumentBytes)
	}
	return data, nil
}

// Verify checks a detached signature (raw 64 bytes, or base64 of
// them) over data.
func Verify(key ed25519.PublicKey, data, sig []byte) error {
	if len(key) != ed25519.PublicKeySize {
		return ErrNoPublicKey
	}
	if len(sig) != ed25519.SignatureSize {
		if dec, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig))); err == nil {
			sig = dec
		}
	}
	if len(sig) != ed25519.SignatureSize || !ed25519.Verify(key, data, sig) {
		return ErrSignature
	}
	return nil
}

// Signed fetches name and name.sig and returns both once the signature
// verifies.
func (c *Client) Signed(ctx context.Context, name string) (data, sig []byte, err error) {
	if len(c.Key) == 0 {
		return nil, nil, ErrNoPublicKey
	}
	if data, err = c.fetch(ctx, name); err != nil {
		return nil, nil, err
	}
	if sig, err = c.fetch(ctx, name+SignatureSuffix); err != nil {
		return nil, nil, err
	}
	if err := Verify(c.Key, data, sig); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", name, err)
	}
	return data, sig, nil
}

// Checksums fetches and verifies checksums.txt, returning asset name →
// lowercase hex sha256.
func (c *Client) Checksums(ctx context.Context) (map[string]string, error) {
	data, _, err := c.Signed(ctx, ChecksumsAsset)
	if err != nil {
		return nil, err
	}
	return ParseChecksums(data), nil
}

// ParseChecksums reads goreleaser's "<sha256>  <name>" lines.
func ParseChecksums(data []byte) map[string]string {
	sums := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 2 && len(fields[0]) == 2*sha256.Size {
			sums[strings.TrimPrefix(fields[1], "*")] = strings.ToLower(fields[0])
		}
	}
	return sums
}

// Download streams asset name to dst, which only appears (atomically,
// mode 0600) once its sha256 equals wantSHA.
func (c *Client) Download(ctx context.Context, name, wantSHA, dst string) error {
	body, err := c.open(ctx, name)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+".*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(tmp, h), io.LimitReader(body, maxAssetBytes))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("releases: download %s: %w", name, err)
	}
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, wantSHA) {
		return fmt.Errorf("%w: %s has sha256 %s, want %s", ErrChecksum, name, got, wantSHA)
	}
	return os.Rename(tmp.Name(), dst)
}

// DownloadListed downloads an asset listed in the signed checksums.
func (c *Client) DownloadListed(ctx context.Context, sums map[string]string, name, dst string) error {
	want, ok := sums[name]
	if !ok {
		return fmt.Errorf("%w: %s", ErrNotListed, name)
	}
	return c.Download(ctx, name, want, dst)
}
