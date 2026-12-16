package plugincompat

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sync"
)

// Cache memoises RequirementsOf(ParseImports(wasm)) per plugin build.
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
func (c *Cache) ForVersion(source, pluginID, version string, load func() ([]byte, error)) (Requirements, error) {
	return c.get(source+":"+pluginID+"@"+version, load)
}

// ForBytes returns the requirements of wasm, keyed by (pluginID,
// version, sha256(wasm)). Use it for bytes that arrive with a request
// (manual or marketplace install): two uploads claiming the same
// version must not share an entry unless they are the same build.
func (c *Cache) ForBytes(pluginID, version string, wasm []byte) (Requirements, error) {
	sum := sha256.Sum256(wasm)
	return c.get("bytes:"+pluginID+"@"+version+"#"+hex.EncodeToString(sum[:]), func() ([]byte, error) { return wasm, nil })
}

func (c *Cache) get(key string, load func() ([]byte, error)) (Requirements, error) {
	c.mu.Lock()
	r, ok := c.m[key]
	c.mu.Unlock()
	if ok {
		return r, nil
	}
	wasm, err := load()
	if err != nil {
		return Requirements{}, err
	}
	imports, err := ParseImports(wasm)
	if err != nil {
		return Requirements{}, fmt.Errorf("parse wasm imports of %s: %w", key, err)
	}
	r = RequirementsOf(imports)
	c.mu.Lock()
	c.m[key] = r
	c.mu.Unlock()
	return r, nil
}
