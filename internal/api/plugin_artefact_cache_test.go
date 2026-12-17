package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/WangYihang/Platypus/internal/objstore"
)

type countingFetcher struct {
	files map[string][]byte
	n     atomic.Int32
	down  atomic.Bool
}

func (f *countingFetcher) Fetch(_ context.Context, url string) ([]byte, error) {
	f.n.Add(1)
	if f.down.Load() {
		return nil, errors.New("marketplace down")
	}
	return f.files[url], nil
}

func TestPluginArtefactCache(t *testing.T) {
	wasm := []byte("\x00asm-plugin")
	sum := sha256.Sum256(wasm)
	row := MarketplaceRow{
		PluginID: "acme.echo", Version: "1.2.3",
		ManifestURL: "m", WasmURL: "w", SignatureURL: "s",
		WasmSHA256Hex: hex.EncodeToString(sum[:]),
	}
	f := &countingFetcher{files: map[string][]byte{"m": []byte("manifest"), "w": wasm, "s": []byte("sig")}}
	store, err := objstore.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := (&AgentPluginsHandler{fetcher: f}).WithArtefactCache(store)
	ctx := context.Background()

	if _, _, _, err := h.loadArtefacts(ctx, row); err != nil || f.n.Load() != 3 {
		t.Fatalf("first load: %v (fetches %d)", err, f.n.Load())
	}
	f.down.Store(true)
	m, w, s, err := h.loadArtefacts(ctx, row)
	if err != nil || string(m) != "manifest" || string(w) != string(wasm) || string(s) != "sig" || f.n.Load() != 3 {
		t.Fatalf("cached load = %q %q %q, %v (fetches %d)", m, w, s, err, f.n.Load())
	}
	// A tampered cache entry is ignored.
	key := "plugin-artifacts/acme.echo/1.2.3/" + row.WasmSHA256Hex + "/plugin.wasm"
	_ = objstore.PutBytes(ctx, store, key, []byte("evil"), objstore.PutOptions{})
	if _, _, _, err := h.loadArtefacts(ctx, row); err == nil {
		t.Fatal("tampered cache served while the marketplace is down")
	}
	// Rows that cannot be keyed safely are not cached.
	for _, bad := range []MarketplaceRow{{PluginID: "../x", Version: "1", WasmSHA256Hex: row.WasmSHA256Hex}, {PluginID: "a", Version: "1"}} {
		if artefactCacheDir(bad) != "" {
			t.Errorf("cache dir for %+v", bad)
		}
	}
}
