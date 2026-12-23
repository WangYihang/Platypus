package pluginbundle

import (
	"path/filepath"
	"testing"
)

// What ParseManifest accepts names files inside the plugin's directory only.
func FuzzParseManifest(f *testing.F) {
	f.Add([]byte("api_version: 1\nid: com.example.a\nname: A\nversion: 1.0.0\nruntime:\n  type: wasm\n  entry: a.wasm\n  abi: extism/1\nrpc:\n  - name: ping\n"))
	f.Add([]byte("a: &a [x, x]\nb: &b [*a, *a]\nc: [*b, *b]\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		m, err := ParseManifest(data)
		if err != nil {
			return
		}
		for _, name := range []string{m.ID, m.Version, m.Runtime.Entry} {
			if !filepath.IsLocal(name) || filepath.Base(name) != name {
				t.Fatalf("%q is no plain name", name)
			}
		}
	})
}

// Bytes that nobody signed are no signature and no key.
func FuzzSignature(f *testing.F) {
	f.Add([]byte("untrusted comment: x\nRWQf6LRCGA9i53mlYecO4IzT51TGPpvWucNSCh1CBM0QTaLn73Y7GFO3\n"), []byte("untrusted comment: x\nRUQf6LRCGA9i559r3g7V1qNyJDApGip8MfqcadIgT9CuhV3EMhHoN1mGTkUidF/z7SrlQgXdy8ofjb7bNJJylDOocrCo8KLzZwo=\ntrusted comment: t\ny/rUw2y8/hOUYjZU71eHp/Wo1KZ40fGy2VJEDl34XMJM+TX48Ss/17u3IvIfbVR1FkZZSNCisQbuQY+bHwhEBg==\n"))
	f.Fuzz(func(t *testing.T, key, sig []byte) {
		pk, _, err := LoadPublicKeyFromBytes(key)
		if err != nil {
			return
		}
		s, err := LoadSignatureFromBytes(sig)
		if err != nil {
			return
		}
		_ = VerifyWasm(pk, []byte("module"), s)
	})
}
