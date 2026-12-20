// Package sysplugins owns the system-plugin bundles the server binary
// ships with and the resolver that picks between an operator-staged
// override (<data-dir>/system-plugins/) and the embedded prebuilt
// tree.
//
// The bundles themselves are produced by `go run
// ./scripts/stage_system_plugins` from the rust artefacts under
// examples/plugins/system/; that helper writes
//
//	embedded/system-plugins/
//	  publisher.pub
//	  <plugin-id>/<version>/{plugin.yaml,*.wasm,*.minisig}
//
// which we go:embed below. The reconciler in internal/api consumes
// whatever fs.FS Resolve returns; it doesn't know (and doesn't need
// to know) whether the bytes came from disk or from the binary.
package sysplugins

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/jedisct1/go-minisign"

	"github.com/WangYihang/Platypus/internal/log"
)

//go:embed all:embedded/system-plugins
var fsRoot embed.FS

// PrebuiltFS returns the system-plugins/ tree shipped with the server
// binary, rooted such that fs.ReadFile(returned, "publisher.pub")
// works without prefixing.
func PrebuiltFS() fs.FS {
	sub, err := fs.Sub(fsRoot, "embedded/system-plugins")
	if err != nil {
		// Embed declarations are evaluated at compile time; a wrong
		// path would have failed the build, so this is unreachable
		// outside a go:embed regression. Panic to fail loudly rather
		// than serve an empty catalog.
		panic("sysplugins: embedded tree malformed: " + err.Error())
	}
	return sub
}

// ErrCustomPublisherKey is returned by Resolve for a disk override
// whose publisher.pub is not the embedded system publisher key, when
// the operator did not opt in with --system-plugins-custom-key.
var ErrCustomPublisherKey = errors.New("sysplugins: system-plugins override is signed with a key other than the built-in system publisher key")

// Resolve picks the active system-plugins source. Operators who want
// to override the binary's bundles (e.g. air-gapped environments
// vendoring a custom signing key) drop their tree under
// <data-dir>/system-plugins/ and that wins.
//
// Detection: we look for publisher.pub at the disk root. An empty
// (mkdir-only) system-plugins/ directory does NOT count — a fresh
// install where a playbook ran `mkdir -p data-dir/system-plugins`
// should still get the embedded plugins, not an empty catalog with
// silent reconcile failures.
//
// publisher.pub is the trust anchor the server hands every agent with
// each system plugin, so an override must not swap it silently: one
// signed with the embedded key is used as is; one with any other key
// (or an unreadable one) is refused with ErrCustomPublisherKey unless
// allowCustomKey (--system-plugins-custom-key) is set, and then used
// with a warning. The caller refuses to start on the error.
//
// dataDir == "" disables the disk override entirely; tests use this.
func Resolve(dataDir string, allowCustomKey bool) (fs.FS, error) {
	if dataDir == "" {
		return PrebuiltFS(), nil
	}
	dir := filepath.Join(dataDir, "system-plugins")
	// Only a clean stat selects the disk tree. Every other outcome
	// falls through to the embedded bundles: ErrNotExist on a fresh
	// install, but equally a permission error on a misconfigured
	// mount — serving the embedded catalog beats serving an empty one.
	if _, err := os.Stat(filepath.Join(dir, "publisher.pub")); err != nil {
		return PrebuiltFS(), nil
	}
	disk := os.DirFS(dir)
	same, err := samePublisherKey(disk, PrebuiltFS())
	switch {
	case same:
		log.Info("system plugins: using the override in %s (built-in publisher key)", dir)
		return disk, nil
	case allowCustomKey:
		log.Warn("system plugins: using the override in %s, signed with a CUSTOM publisher key (--system-plugins-custom-key)", dir)
		return disk, nil
	case err != nil:
		return nil, fmt.Errorf("%w: %s/publisher.pub: %v; remove the override or start with --system-plugins-custom-key", ErrCustomPublisherKey, dir, err)
	default:
		return nil, fmt.Errorf("%w: %s/publisher.pub; remove the override or start with --system-plugins-custom-key", ErrCustomPublisherKey, dir)
	}
}

// samePublisherKey reports whether a and b hold the same minisign key
// in publisher.pub (comments aside).
func samePublisherKey(a, b fs.FS) (bool, error) {
	ka, err := readPublisherKey(a)
	if err != nil {
		return false, err
	}
	kb, err := readPublisherKey(b)
	if err != nil {
		return false, err
	}
	return ka.SignatureAlgorithm == kb.SignatureAlgorithm && ka.KeyId == kb.KeyId && ka.PublicKey == kb.PublicKey, nil
}

func readPublisherKey(fsys fs.FS) (minisign.PublicKey, error) {
	raw, err := fs.ReadFile(fsys, "publisher.pub")
	if err != nil {
		return minisign.PublicKey{}, err
	}
	return minisign.DecodePublicKey(string(raw))
}
