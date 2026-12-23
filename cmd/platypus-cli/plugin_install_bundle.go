package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// pluginBundle is the four files an install from files needs: the
// manifest, the wasm, its detached signature and the publisher's
// public key. The key is not in the manifest (which only names its id
// in signature.key_id), so the operator supplies the .pub that
// `plugin keygen` wrote; the agent verifies the signature with it and
// pins it to its key id on first use.
type pluginBundle struct {
	ManifestPath, WasmPath, SigPath, PubPath string

	Manifest, Wasm, Sig, Pub []byte
	Info                     *pluginbundle.BundleInfo
}

// bundleSlot maps a file to the bundle field it fills, by extension.
func (b *pluginBundle) slot(path string) (*string, error) {
	name := strings.ToLower(filepath.Base(path))
	switch {
	case strings.HasSuffix(name, ".yaml"), strings.HasSuffix(name, ".yml"):
		return &b.ManifestPath, nil
	case strings.HasSuffix(name, ".wasm"):
		return &b.WasmPath, nil
	case strings.HasSuffix(name, ".minisig"):
		return &b.SigPath, nil
	case strings.HasSuffix(name, ".pub"):
		return &b.PubPath, nil
	}
	return nil, fmt.Errorf("%s: not a plugin file (want plugin.yaml, .wasm, .wasm.minisig or .pub)", path)
}

// resolveBundle finds the bundle's files from the command's arguments:
// either one plugin directory (plugin.yaml, then the runtime.entry and
// signature.sig_file it names, and a single *.pub if there is one), or
// the files themselves, recognised by extension. pubkey, when set,
// names the public key and wins over one found in the directory.
func resolveBundle(args []string, pubkey string) (*pluginBundle, error) {
	b := &pluginBundle{}
	if len(args) == 1 {
		if st, err := os.Stat(args[0]); err == nil && st.IsDir() {
			if err := b.fromDir(args[0]); err != nil {
				return nil, err
			}
			return b.finish(pubkey)
		}
	}
	for _, a := range args {
		dst, err := b.slot(a)
		if err != nil {
			return nil, err
		}
		if *dst != "" {
			return nil, fmt.Errorf("two files for one slot: %s and %s", *dst, a)
		}
		*dst = a
	}
	return b.finish(pubkey)
}

// fromDir fills the paths from a plugin directory.
func (b *pluginBundle) fromDir(dir string) error {
	b.ManifestPath = filepath.Join(dir, "plugin.yaml")
	raw, err := os.ReadFile(b.ManifestPath)
	if err != nil {
		return fmt.Errorf("read manifest: %w", err)
	}
	info, err := pluginbundle.InspectBundle(raw, nil)
	if err != nil {
		return fmt.Errorf("%s: %w", b.ManifestPath, err)
	}
	b.WasmPath = filepath.Join(dir, filepath.Base(info.Entry))
	b.SigPath = filepath.Join(dir, filepath.Base(info.SigFile))
	if pubs, _ := filepath.Glob(filepath.Join(dir, "*.pub")); len(pubs) == 1 {
		b.PubPath = pubs[0]
	}
	return nil
}

// finish applies --pubkey, reads the four files and inspects the
// manifest against the key.
func (b *pluginBundle) finish(pubkey string) (*pluginBundle, error) {
	if pubkey != "" {
		b.PubPath = pubkey
	}
	if err := b.read(); err != nil {
		return nil, err
	}
	info, err := pluginbundle.InspectBundle(b.Manifest, b.Pub)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", b.ManifestPath, err)
	}
	b.Info = info
	return b, nil
}

// read loads every file, naming the ones that are missing.
func (b *pluginBundle) read() error {
	files := []struct {
		what, path string
		dst        *[]byte
	}{
		{"manifest (plugin.yaml)", b.ManifestPath, &b.Manifest},
		{"wasm (.wasm)", b.WasmPath, &b.Wasm},
		{"signature (.wasm.minisig)", b.SigPath, &b.Sig},
		{"publisher public key (.pub from `plugin keygen`; pass --pubkey)", b.PubPath, &b.Pub},
	}
	var errs []error
	for _, f := range files {
		if f.path == "" {
			errs = append(errs, fmt.Errorf("missing %s", f.what))
			continue
		}
		data, err := os.ReadFile(f.path)
		if err != nil {
			errs = append(errs, fmt.Errorf("read %s: %w", f.what, err))
			continue
		}
		*f.dst = data
	}
	return errors.Join(errs...)
}

// verifyLocally checks the signature before anything is uploaded, so
// a tampered or mis-signed package fails here with a plain message. The
// agent verifies again; it is the check that counts.
func (b *pluginBundle) verifyLocally() error {
	pk, _, err := pluginbundle.LoadPublicKeyFromBytes(b.Pub)
	if err != nil {
		return err
	}
	_, err = pluginbundle.VerifyPackage(pk, b.Manifest, b.Wasm, b.Sig)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, pluginbundle.ErrManifestNotSigned):
		return fmt.Errorf("signature check failed: %s was signed the old way and does not cover %s; "+
			"sign again with `platypus-cli plugin sign --manifest`: %w", b.SigPath, b.ManifestPath, err)
	case errors.Is(err, pluginbundle.ErrManifestChanged):
		return fmt.Errorf("signature check failed: %s changed after signing: %w", b.ManifestPath, err)
	case errors.Is(err, pluginbundle.ErrSignatureMismatch):
		return fmt.Errorf("signature check failed: %s does not match %s under key %s "+
			"(the wasm changed after signing, or it was signed with another key): %w",
			b.WasmPath, b.SigPath, b.Info.PublisherKeyID, err)
	}
	return fmt.Errorf("signature check failed: %w", err)
}

// parseGrant turns --grant into the capabilities to grant: none when
// empty, every requested one for "all", else the listed ones, each of
// which the manifest must request.
func parseGrant(grant string, requested []pluginbundle.CapabilityScope) ([]string, error) {
	grant = strings.TrimSpace(grant)
	if grant == "" {
		return []string{}, nil
	}
	want := map[string]bool{}
	all := make([]string, 0, len(requested))
	for _, c := range requested {
		want[c.Family] = true
		all = append(all, c.Family)
	}
	if grant == "all" {
		return all, nil
	}
	var out []string
	for _, g := range strings.Split(grant, ",") {
		g = strings.TrimSpace(g)
		if !want[g] {
			return nil, fmt.Errorf("--grant %s: the manifest does not request it (requested: %s)", g, strings.Join(all, ", "))
		}
		out = append(out, g)
	}
	return out, nil
}
