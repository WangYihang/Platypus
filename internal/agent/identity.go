package agent

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// Identity bundles what a v2 agent needs to dial the server: its
// private key, its client certificate (signed by the project CA
// during enrollment and presented inside the Noise handshake), the
// project CA (hosts can verify each other against it), and the
// server trust it pinned at install time.
type Identity struct {
	PrivateKey ed25519.PrivateKey
	CertPEM    []byte
	CAPEM      []byte

	// ServerKeys are the server's Noise static public keys the agent
	// accepts, encoded with link.EncodeServerKey, primary first. The
	// install command seeds the list; the server's link welcome keeps
	// it current across key rotations.
	ServerKeys []string
	// TLSCAPEM is an optional extra trust anchor for the outer HTTPS
	// hop (system roots are always trusted).
	TLSCAPEM []byte

	// Dir is the directory the identity was loaded from or saved to.
	// Not persisted.
	Dir string
}

// PinsServerKey reports whether key is one of the pinned server keys.
func (id *Identity) PinsServerKey(key string) bool {
	return slices.Contains(id.ServerKeys, strings.TrimSpace(key))
}

// ErrIdentityNotFound is returned by LoadIdentity when any of the
// three persisted files (private key, client cert, project CA) is
// missing. Callers treat this as "not enrolled yet" and kick off
// the enrollment flow.
var ErrIdentityNotFound = errors.New("agent: identity not found on disk")

const (
	keyFileName = "client.key"
	crtFileName = "client.crt"
	caFileName  = "project_ca.crt"

	serverKeysFileName = "server_keys"
	tlsCAFileName      = "tls_ca.crt"
)

// SaveIdentity writes the private key as a PKCS#8 PEM block plus the
// two certificate PEMs into dir. All three files land with mode
// 0600; the directory is created with 0700 if it doesn't exist (see
// RestrictState for Windows).
func SaveIdentity(dir string, priv ed25519.PrivateKey, certPEM, caPEM []byte) error {
	if len(priv) != ed25519.PrivateKeySize {
		return fmt.Errorf("agent: SaveIdentity: private key wrong length %d", len(priv))
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("agent: SaveIdentity mkdir %s: %w", dir, err)
	}
	if err := restrictTree(dir); err != nil {
		slog.Warn("cannot restrict the identity to the agent's user and the administrators", "dir", dir, "error", err)
	}

	// Marshal the Ed25519 key through PKCS#8 so the on-disk format
	// matches what `openssl` and friends expect; round-tripping via
	// a raw 64-byte blob works but produces files nothing else can
	// read.
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return fmt.Errorf("agent: SaveIdentity marshal key: %w", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})

	for _, e := range []struct {
		name  string
		bytes []byte
	}{
		{keyFileName, keyPEM},
		{crtFileName, certPEM},
		{caFileName, caPEM},
	} {
		if err := os.WriteFile(filepath.Join(dir, e.name), e.bytes, 0o600); err != nil {
			return fmt.Errorf("agent: SaveIdentity write %s: %w", e.name, err)
		}
	}
	return nil
}

// LoadIdentity reads the three files back. Returns ErrIdentityNotFound
// when any of them are missing; returns a wrapped parse error for
// malformed contents.
func LoadIdentity(dir string) (*Identity, error) {
	keyPath := filepath.Join(dir, keyFileName)
	crtPath := filepath.Join(dir, crtFileName)
	caPath := filepath.Join(dir, caFileName)

	keyBytes, err := os.ReadFile(keyPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrIdentityNotFound
		}
		return nil, fmt.Errorf("agent: LoadIdentity read key: %w", err)
	}
	crtBytes, err := os.ReadFile(crtPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrIdentityNotFound
		}
		return nil, fmt.Errorf("agent: LoadIdentity read cert: %w", err)
	}
	caBytes, err := os.ReadFile(caPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrIdentityNotFound
		}
		return nil, fmt.Errorf("agent: LoadIdentity read ca: %w", err)
	}

	block, _ := pem.Decode(keyBytes)
	if block == nil {
		return nil, fmt.Errorf("agent: LoadIdentity: private key PEM decode failed")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("agent: LoadIdentity parse key: %w", err)
	}
	priv, ok := parsed.(ed25519.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("agent: LoadIdentity: private key type %T is not Ed25519", parsed)
	}

	id := &Identity{
		PrivateKey: priv,
		CertPEM:    crtBytes,
		CAPEM:      caBytes,
		Dir:        dir,
	}
	if err := loadServerTrust(dir, id); err != nil {
		return nil, err
	}
	return id, nil
}

// SaveServerTrust persists the pinned server keys (one per line,
// primary first) and, when non-empty, the extra outer-TLS CA into
// dir. An empty tlsCAPEM leaves any existing CA file alone.
func SaveServerTrust(dir string, keys []string, tlsCAPEM []byte) error {
	if len(keys) == 0 {
		return errors.New("agent: SaveServerTrust: no server keys")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("agent: SaveServerTrust mkdir %s: %w", dir, err)
	}
	body := []byte(strings.Join(keys, "\n") + "\n")
	if err := writeFileAtomic(filepath.Join(dir, serverKeysFileName), body); err != nil {
		return fmt.Errorf("agent: SaveServerTrust write keys: %w", err)
	}
	if len(tlsCAPEM) == 0 {
		return nil
	}
	if err := writeFileAtomic(filepath.Join(dir, tlsCAFileName), tlsCAPEM); err != nil {
		return fmt.Errorf("agent: SaveServerTrust write TLS CA: %w", err)
	}
	return nil
}

// AddTLSCA adds caPEM to the extra CAs of the active identity under root.
func AddTLSCA(root string, caPEM []byte) error {
	id, err := LoadActiveIdentity(root)
	if err != nil || len(caPEM) == 0 || bytes.Contains(id.TLSCAPEM, bytes.TrimSpace(caPEM)) {
		return err
	}
	if _, err := OuterTLSConfig(caPEM); err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(id.Dir, tlsCAFileName), slices.Concat(bytes.TrimSpace(id.TLSCAPEM), []byte("\n"), caPEM))
}

// SaveCertificate replaces the certificate in dir after a renewal, by one
// rename, so a reader finds the old or the new one. If the key on disk is
// another, because the host was enrolled again meanwhile, it writes nothing
// and returns ErrIdentityReplaced.
func SaveCertificate(dir string, certPEM []byte) error {
	leaf, err := parseCertPEM(certPEM)
	if err != nil {
		return fmt.Errorf("agent: SaveCertificate: %w", err)
	}
	id, err := LoadIdentity(dir)
	if err != nil {
		return fmt.Errorf("agent: SaveCertificate: %w", err)
	}
	if pub, ok := leaf.PublicKey.(ed25519.PublicKey); !ok || !pub.Equal(id.PrivateKey.Public()) {
		return fmt.Errorf("agent: SaveCertificate: certificate is not for the key in %s: %w", dir, ErrIdentityReplaced)
	}
	if err := writeFileAtomic(filepath.Join(dir, crtFileName), certPEM); err != nil {
		return fmt.Errorf("agent: SaveCertificate: %w", err)
	}
	return nil
}

// writeFileAtomic writes via a temp file + rename so a crash never
// leaves a truncated file behind: the temp file is flushed to disk
// before the rename, and the directory after it where the platform
// allows (best effort).
func writeFileAtomic(path string, body []byte) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600) //nolint:gosec // path is under the agent's own state dir
	if err != nil {
		return err
	}
	_, err = f.Write(body)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	syncDir(filepath.Dir(path))
	return nil
}

// syncDir flushes a directory entry change (a rename) to disk. Best
// effort: Windows cannot open a directory for this, and some
// filesystems refuse to sync one.
func syncDir(dir string) {
	if runtime.GOOS == "windows" {
		return
	}
	d, err := os.Open(dir) //nolint:gosec // the agent's own state dir
	if err != nil {
		return
	}
	_ = d.Sync()
	_ = d.Close()
}

// loadServerTrust fills id.ServerKeys / id.TLSCAPEM from dir. Both
// files are optional here; BootstrapV2 refuses to dial without keys.
func loadServerTrust(dir string, id *Identity) error {
	keys, err := readOptional(filepath.Join(dir, serverKeysFileName))
	if err != nil {
		return fmt.Errorf("agent: LoadIdentity read server keys: %w", err)
	}
	for line := range strings.SplitSeq(string(keys), "\n") {
		if k := strings.TrimSpace(line); k != "" {
			id.ServerKeys = append(id.ServerKeys, k)
		}
	}
	id.TLSCAPEM, err = readOptional(filepath.Join(dir, tlsCAFileName))
	if err != nil {
		return fmt.Errorf("agent: LoadIdentity read TLS CA: %w", err)
	}
	return nil
}

// readOptional reads path, mapping "does not exist" to (nil, nil).
func readOptional(path string) ([]byte, error) {
	b, err := os.ReadFile(path) //nolint:gosec // path is under the agent's own state dir
	if os.IsNotExist(err) {
		return nil, nil
	}
	return b, err
}
