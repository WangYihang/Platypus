// Package sysplugins has the system plugins that the server ships, embedded
// from what scripts/stage_system_plugins writes:
//
//	embedded/system-plugins/
//	  publisher.pub
//	  <plugin-id>/<version>/{plugin.yaml,*.wasm,*.minisig}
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

// Resolve returns the system plugins of <data-dir>/system-plugins/ when it has
// a publisher.pub, else the embedded ones. An empty directory does not count,
// as a playbook may have made it. An empty dataDir means the embedded ones.
//
// publisher.pub is the key that every agent is told to trust, so it must not
// change silently: another key than the embedded one is refused with
// ErrCustomPublisherKey, on which the server does not start, unless
// allowCustomKey (--system-plugins-custom-key) is set.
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
		log.Warn("system plugins: using the override in %s, signed with a CUSTOM publisher key (--system-plugins-custom-key); stock agents refuse reserved com.platypus.* plugins not signed by their built-in key (reserved_id_untrusted_signer), so rebuild the agents with this publisher key", dir)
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
