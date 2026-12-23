package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	agentplugin "github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/objstore"
)

// pluginArtefactPrefix is where verified marketplace artefacts are
// cached in the object store:
//
//	plugin-artifacts/<plugin id>/<version>/<wasm sha256>/{manifest,plugin.wasm,signature}
//
// The wasm hash is part of the key, so an entry is write-once: every
// replica caching the same release writes the same bytes.
const pluginArtefactPrefix = "plugin-artifacts/"

// WithArtefactCache caches marketplace artefacts in store once they
// matched the sha256 in the catalog, so later installs (from any
// replica) skip the marketplace and survive it being unreachable.
func (h *AgentPluginsHandler) WithArtefactCache(store objstore.Store) *AgentPluginsHandler {
	h.artefacts = store
	return h
}

var artefactNames = [3]string{"manifest", "plugin.wasm", "signature"}

// artefactCacheDir is the key prefix for row, or "" when row cannot be
// cached (no sha256, or ids that are not key-safe).
func artefactCacheDir(row MarketplaceRow) string {
	sum := strings.ToLower(row.WasmSHA256Hex)
	if _, err := hex.DecodeString(sum); err != nil || len(sum) != 2*sha256.Size {
		return ""
	}
	dir := pluginArtefactPrefix + row.PluginID + "/" + row.Version + "/" + sum + "/"
	if objstore.CheckKey(dir+"x") != nil {
		return ""
	}
	return dir
}

// loadArtefacts returns (manifest, wasm, signature) from the cache when
// a verified copy is there, else from the marketplace (caching them). They
// are those the index lists, or it is an error.
func (h *AgentPluginsHandler) loadArtefacts(ctx context.Context, row MarketplaceRow) ([]byte, []byte, []byte, error) {
	if row.WasmSHA256Hex == "" {
		return nil, nil, nil, fmt.Errorf("the plugin index gives no wasm_sha256_hex for %s@%s", row.PluginID, row.Version)
	}
	dir := ""
	if h.artefacts != nil {
		dir = artefactCacheDir(row)
	}
	if dir != "" {
		if m, w, s, ok := h.cachedArtefacts(ctx, dir, row); ok {
			return m, w, s, nil
		}
	}
	m, w, s, err := fetchArtefacts(ctx, h.fetcher, row)
	if err == nil {
		err = asListed(row, m, w)
	}
	if err != nil {
		return nil, nil, nil, err
	}
	if dir == "" {
		return m, w, s, nil
	}
	// Wasm last: a reader needs all three, so a partial write is just
	// a cache miss.
	for _, a := range []struct {
		name string
		data []byte
	}{{"manifest", m}, {"signature", s}, {"plugin.wasm", w}} {
		if err := objstore.PutBytes(ctx, h.artefacts, dir+a.name, a.data, objstore.PutOptions{}); err != nil {
			log.L.Warn("plugin_artefact_cache_write_failed", "plugin", row.PluginID, "version", row.Version, "error", err.Error())
			break
		}
	}
	return m, w, s, nil
}

func (h *AgentPluginsHandler) cachedArtefacts(ctx context.Context, dir string, row MarketplaceRow) ([]byte, []byte, []byte, bool) {
	var out [3][]byte
	for i, name := range artefactNames {
		data, err := objstore.ReadAll(ctx, h.artefacts, dir+name, agentplugin.MaxWasmBytes)
		if err != nil {
			return nil, nil, nil, false
		}
		out[i] = data
	}
	if asListed(row, out[0], out[1]) != nil {
		return nil, nil, nil, false
	}
	return out[0], out[1], out[2], true
}

// asListed compares the files with the sha256 of the index. Failing here
// gives the operator a clearer error than the agent's.
func asListed(row MarketplaceRow, manifest, wasm []byte) error {
	if !hasSHA256(wasm, row.WasmSHA256Hex) {
		return fmt.Errorf("wasm sha256 mismatch: %s@%s is not the file that the plugin index lists. Sync the index and try again", row.PluginID, row.Version)
	}
	if row.ManifestSHA256Hex != "" && !hasSHA256(manifest, row.ManifestSHA256Hex) {
		return fmt.Errorf("manifest sha256 mismatch: %s@%s is not the file that the plugin index lists. Sync the index and try again", row.PluginID, row.Version)
	}
	return nil
}

func hasSHA256(data []byte, want string) bool {
	got := sha256.Sum256(data)
	return strings.EqualFold(hex.EncodeToString(got[:]), want)
}
