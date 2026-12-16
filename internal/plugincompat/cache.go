package plugincompat

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sync"
)

// Cache memoises a plugin build's Requirements: RequirementsOf its
// wasm imports plus its manifest's requires_features.
// Safe for concurrent use. The zero value is not usable; call NewCache.
type Cache struct {
	mu sync.Mutex
	m  map[string]Requirements
}

// NewCache returns an empty cache.
func NewCache() *Cache { return &Cache{m: map[string]Requirements{}} }

// ForVersion returns the requirements of (pluginID, version) from the
// given source (e.g. "system"), calling load for the wasm bytes only on
// a miss. Use it for sources whose bytes are fixed per version, such as
// the staged system bundle, so a steady reconcile never re-reads the
// wasm. Errors are not cached.
//
// load returns the build's wasm and its plugin.yaml; the manifest's
// requires_features join the wasm-derived requirements.
func (c *Cache) ForVersion(source, pluginID, version string, load func() (wasm, manifest []byte, err error)) (Requirements, error) {
	return c.get(source+":"+pluginID+"@"+version, load)
}

// ForBytes returns the requirements of wasm, keyed by (pluginID,
// version, sha256(wasm)). Use it for bytes that arrive with a request
// (manual or marketplace install): two uploads claiming the same
// version must not share an entry unless they are the same build.
func (c *Cache) ForBytes(pluginID, version string, wasm, manifest []byte) (Requirements, error) {
	h := sha256.New()
	h.Write(wasm)
	h.Write([]byte{0})
	h.Write(manifest)
	return c.get("bytes:"+pluginID+"@"+version+"#"+hex.EncodeToString(h.Sum(nil)), func() ([]byte, []byte, error) { return wasm, manifest, nil })
}

func (c *Cache) get(key string, load func() (wasm, manifest []byte, err error)) (Requirements, error) {
	c.mu.Lock()
	r, ok := c.m[key]
	c.mu.Unlock()
	if ok {
		return r, nil
	}
	wasm, manifest, err := load()
	if err != nil {
		return Requirements{}, err
	}
	imports, err := ParseImports(wasm)
	if err != nil {
		return Requirements{}, fmt.Errorf("parse wasm imports of %s: %w", key, err)
	}
	r = RequirementsOf(imports)
	// A manifest that does not parse declares no features. It must not
	// fail the whole lookup: callers treat an error as "leave the check
	// to the agent", which would drop the import check too, and the
	// agent rejects an unparseable manifest on its own.
	if features, ferr := ManifestFeatures(manifest); ferr == nil {
		r.Features = features
	}
	c.mu.Lock()
	c.m[key] = r
	c.mu.Unlock()
	return r, nil
}
