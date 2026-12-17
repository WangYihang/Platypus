package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"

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

// maxCachedArtefactBytes matches the fetcher's per-artefact cap.
const maxCachedArtefactBytes = 64 << 20

// WithArtefactCache caches marketplace artefacts in store once their
// wasm matched the catalog's sha256, so later installs (from any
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
// a verified copy is there, else from the marketplace (caching them).
func (h *AgentPluginsHandler) loadArtefacts(ctx context.Context, row MarketplaceRow) ([]byte, []byte, []byte, error) {
	dir := ""
	if h.artefacts != nil {
		dir = artefactCacheDir(row)
	}
	if dir != "" {
		if m, w, s, ok := h.cachedArtefacts(ctx, dir, row.WasmSHA256Hex); ok {
			return m, w, s, nil
		}
	}
	m, w, s, err := fetchArtefacts(ctx, h.fetcher, row)
	if err != nil || dir == "" || !wasmMatches(w, row.WasmSHA256Hex) {
		return m, w, s, err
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

func (h *AgentPluginsHandler) cachedArtefacts(ctx context.Context, dir, wantSHA string) ([]byte, []byte, []byte, bool) {
	var out [3][]byte
	for i, name := range artefactNames {
		data, err := objstore.ReadAll(ctx, h.artefacts, dir+name, maxCachedArtefactBytes)
		if err != nil {
			return nil, nil, nil, false
		}
		out[i] = data
	}
	if !wasmMatches(out[1], wantSHA) {
		return nil, nil, nil, false
	}
	return out[0], out[1], out[2], true
}

func wasmMatches(wasm []byte, wantSHA string) bool {
	got := sha256.Sum256(wasm)
	return strings.EqualFold(hex.EncodeToString(got[:]), wantSHA)
}
