package plugin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jedisct1/go-minisign"
)

// persistInstallBytes writes the three artefacts atomically into
// installed/<id>/<version>/. Any failure rewinds the partial dir so a
// failed install never leaves a stray .tmp tree behind. Operates on
// already-loaded bytes so it's reusable from both the streaming
// install path and the system-plugin bootstrap.
func (r *Registry) persistInstallBytes(pluginID, version string, m *Manifest, manifestBytes, wasmBytes, sigBytes []byte) error {
	dir := r.paths.VersionDir(pluginID, version)
	tmp := dir + ".tmp"
	if err := os.RemoveAll(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("clean tmp: %w", err)
	}
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return fmt.Errorf("mkdir tmp: %w", err)
	}
	files := []struct {
		path string
		data []byte
		mode os.FileMode
	}{
		{filepath.Join(tmp, "plugin.yaml"), manifestBytes, 0o600},
		{filepath.Join(tmp, m.Runtime.Entry), wasmBytes, 0o600},
		{filepath.Join(tmp, m.Runtime.Entry+".minisig"), sigBytes, 0o600},
	}
	for _, f := range files {
		if err := os.WriteFile(f.path, f.data, f.mode); err != nil {
			_ = os.RemoveAll(tmp)
			return fmt.Errorf("write %s: %w", f.path, err)
		}
	}
	// Replace any prior version dir for this exact version. Different
	// versions live in sibling dirs and are pruned on uninstall.
	if err := os.RemoveAll(dir); err != nil && !errors.Is(err, os.ErrNotExist) {
		_ = os.RemoveAll(tmp)
		return fmt.Errorf("remove prior: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		_ = os.RemoveAll(tmp)
		return fmt.Errorf("mkdir parent: %w", err)
	}
	if err := os.Rename(tmp, dir); err != nil {
		_ = os.RemoveAll(tmp)
		return fmt.Errorf("rename: %w", err)
	}
	return nil
}

// persistPublisherKey records the verified publisher public key under
// publishers/<key_id>.pub so plugins installed during a link session
// still resolve their trust anchor after the agent restarts. A key id
// that already has a stored key keeps it: the same key is a no-op, a
// different one is refused (ErrPublisherKeyConflict), never written
// over (see publisher_pin.go).
func (r *Registry) persistPublisherKey(keyID string, pubkeyBytes []byte) error {
	if keyID == "" || len(pubkeyBytes) == 0 {
		return errors.New("empty publisher key")
	}
	pk, gotID, err := LoadPublicKeyFromBytes(pubkeyBytes)
	if err != nil {
		return err
	}
	if gotID != keyID {
		return fmt.Errorf("publisher key id %s does not match %s", gotID, keyID)
	}
	if err := os.MkdirAll(r.paths.PublishersDir(), 0o700); err != nil {
		return fmt.Errorf("mkdir publishers: %w", err)
	}
	dest := r.paths.PublisherKeyFile(keyID)
	if stored, _, err := LoadPublicKey(dest); err == nil {
		if sameMinisignKey(stored, pk) {
			return nil
		}
		return fmt.Errorf("%w: key id %s", ErrPublisherKeyConflict, keyID)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: key id %s: stored key unreadable: %v", ErrPublisherKeyConflict, keyID, err)
	}
	tmp := dest + ".tmp"
	if err := os.WriteFile(tmp, pubkeyBytes, 0o600); err != nil {
		return fmt.Errorf("write publisher key: %w", err)
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("rename publisher key: %w", err)
	}
	return nil
}

// hotLoad builds a *loaded for the freshly-installed plugin without
// writing to the catalog yet. Returning the *loaded lets the caller
// decide whether to commit (catalog upsert + registry insert) or
// rewind (close + remove on-disk state).
func (r *Registry) hotLoad(ctx context.Context, e CatalogEntry, m *Manifest, pk minisign.PublicKey) (*loaded, error) {
	stateDir := r.paths.StateDir(e.ID)
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, fmt.Errorf("mkdir state: %w", err)
	}
	wasmPath := r.paths.WasmFile(e.ID, e.Version, m.Runtime.Entry)
	sigPath := r.paths.SignatureFile(e.ID, e.Version, m.Runtime.Entry)

	opts := r.options
	opts.fillDefaults()

	granted := map[CapabilityID]bool{CapLog: true}
	for _, g := range e.GrantedCapabilities {
		granted[g] = true
	}
	l := &loaded{
		id: e.ID, manifest: m, entry: e, pubKey: pk,
		stateDir: stateDir, wasmPath: wasmPath, sigPath: sigPath,
		logs: newLogBuffer(opts.LogBufferLines),
	}
	l.initRuntime(granted, opts)
	// Smoke-instantiate so a malformed wasm is caught here, not on
	// the first invocation. The instance stays in the pool for the
	// first call.
	inst, err := l.pool.acquire(ctx)
	if err != nil {
		l.close(ctx)
		return nil, err
	}
	l.pool.release(inst, false)
	return l, nil
}
