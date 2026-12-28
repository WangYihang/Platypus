package pluginindex

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/website"
)

func newKey(t *testing.T) pluginbundle.SecretKey {
	t.Helper()
	sk, _, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	return sk
}

func sample(sk pluginbundle.SecretKey) *Index {
	pk, sum := sk.PublicKey(), strings.Repeat("ab", 32)
	at := func(v string) Entry {
		dir := "io.github.anna.disk/" + v + "/"
		return Entry{
			PluginID: "io.github.anna.disk", Version: v, LatestVersion: "1.10.0", Name: "Disk",
			PublisherKeyID: pluginbundle.HumanKeyID(pk), PublisherPubkeyB64: base64.StdEncoding.EncodeToString([]byte(pluginbundle.EncodePublicKey(pk, ""))),
			WasmURL: dir + "disk.wasm", ManifestURL: dir + "plugin.yaml", SignatureURL: dir + "disk.wasm.minisig",
			WasmSHA256Hex: sum, ManifestSHA256Hex: sum, SignatureSHA256Hex: sum, Capabilities: []string{},
		}
	}
	return &Index{GeneratedAt: 1, Plugins: []Entry{at("1.10.0"), at("1.9.0")}, Withdrawn: []Withdrawn{{"io.github.anna.disk", "1.8.0", "sends data away"}}}
}

func TestSignAndVerify(t *testing.T) {
	sk := newKey(t)
	data, sig, err := Sign(sk, sample(newKey(t)))
	if err != nil {
		t.Fatal(err)
	}
	idx, err := Verify(sk.PublicKey(), data, sig)
	if err != nil || len(idx.Plugins) != 2 || idx.Withdrawn[0].Reason != "sends data away" {
		t.Fatal(idx, err)
	}

	// Signatures of the same key that are no signature of an index.
	other := func(comment string) []byte {
		s, err := pluginbundle.Sign(sk, data, comment)
		if err != nil {
			t.Fatal(err)
		}
		return []byte(pluginbundle.EncodeSignature(s))
	}
	pk := sk.PublicKey()
	for name, c := range map[string]struct{ data, sig []byte }{
		"changed":           {[]byte(strings.Replace(string(data), "1.9.0", "1.9.1", 1)), sig},
		"no signature":      {data, nil},
		"comment changed":   {data, []byte(strings.Replace(string(sig), "platypus-index:1", "platypus-index:2", 1))},
		"another format":    {data, other("platypus-index:2")},
		"a plugin's":        {data, other("platypus-plugin:1 io.github.anna.disk@1.9.0 manifest-sha256:00")},
		"without a comment": {data, other("")},
	} {
		if _, err := Verify(pk, c.data, c.sig); !errors.Is(err, ErrSignature) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := Verify(newKey(t).PublicKey(), data, sig); !errors.Is(err, ErrSignature) {
		t.Errorf("another key: %v", err)
	}
	if _, err := Verify(SystemKey(), data, sig); !errors.Is(err, ErrSignature) {
		t.Errorf("the system key: %v", err)
	}
}

// The signature of an index is none of a plugin.
func TestIndexSignatureIsNoPluginSignature(t *testing.T) {
	sk := newKey(t)
	manifest := pluginbundle.SetKeyID([]byte(`api_version: 1
id: io.github.anna.disk
name: Disk
version: 1.0.0
author: { name: Anna }
license: MIT
runtime: { type: wasm, entry: disk.wasm, abi: extism/1 }
rpc: [{ name: look }]
resources: { max_memory_mb: 16, max_invocation_ms: 1000 }
signature:
  algo: minisign-ed25519
  key_id: 0000000000000000
  sig_file: disk.wasm.minisig
`), sk.PublicKey())
	data, sig, err := Sign(sk, sample(newKey(t)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pluginbundle.VerifyPackage(sk.PublicKey(), manifest, data, sig); !errors.Is(err, pluginbundle.ErrManifestNotSigned) {
		t.Errorf("as a plugin: %v", err)
	}
}

func TestCheck(t *testing.T) {
	sk := newKey(t)
	systemFile := base64.StdEncoding.EncodeToString([]byte(pluginbundle.SystemPublisherKey))
	for want, change := range map[string]func(*Index){
		"no date":                 func(i *Index) { i.GeneratedAt = 0 },
		"io.github.<account>":     func(i *Index) { i.Plugins[0].PluginID = "com.platypus.sys-disk" },
		"three numbers":           func(i *Index) { i.Plugins[0].Version = "1.10" },
		"no sha256 of the wasm":   func(i *Index) { i.Plugins[1].WasmSHA256Hex = "" },
		"no sha256 of the manife": func(i *Index) { i.Plugins[1].ManifestSHA256Hex = "ab" },
		"has to be io.github.":    func(i *Index) { i.Plugins[1].WasmURL = "https://example.com/disk.wasm" },
		"/<file>":                 func(i *Index) { i.Plugins[1].WasmURL = "io.github.anna.disk/1.9.0/../../x" },
		"built-in plugins":        func(i *Index) { i.Plugins[0].PublisherPubkeyB64 = systemFile },
		"the key is":              func(i *Index) { i.Plugins[0].PublisherKeyID = "0000000000000000" },
		"listed twice":            func(i *Index) { i.Plugins = append(i.Plugins, i.Plugins[0]) },
		"two publisher keys":      func(i *Index) { i.Plugins[1] = sample(newKey(t)).Plugins[1] },
		"the latest version is":   func(i *Index) { i.Plugins[1].LatestVersion = "1.9.0" },
		"listed and withdrawn":    func(i *Index) { i.Withdrawn[0].Version = "1.9.0" },
		"name has invisible":      func(i *Index) { i.Plugins[0].Name = "a\u202eb" },
		"zh.name has invisible": func(i *Index) {
			i.Plugins[0].Translations = map[string]pluginbundle.ManifestText{"zh": {Name: "a\u200bb"}}
		},
		"a reason": func(i *Index) { i.Withdrawn[0].Reason = " " },
	} {
		idx := sample(sk)
		change(idx)
		if err := idx.Check(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want %q", err, want)
		}
		if _, _, err := Sign(sk, idx); err == nil {
			t.Errorf("%s: signed all the same", want)
		}
	}
	if err := sample(sk).Check(); err != nil {
		t.Error(err)
	}
}

func TestResolve(t *testing.T) {
	for base, want := range map[string]string{
		"https://example.org/plugins/index.json": "https://example.org/plugins/io.github.anna.disk/1.10.0/disk.wasm",
		"file:///srv/my plugins/index.json":      "file:///srv/my plugins/io.github.anna.disk/1.10.0/disk.wasm",
	} {
		idx := sample(newKey(t))
		idx.Plugins[1].WasmURL = "https://elsewhere.example/disk.wasm"
		if idx.Resolve(base); idx.Plugins[0].WasmURL != want || idx.Plugins[1].WasmURL != "https://elsewhere.example/disk.wasm" {
			t.Errorf("%s: %s, %s", base, idx.Plugins[0].WasmURL, idx.Plugins[1].WasmURL)
		}
	}
}

func TestSignatureURL(t *testing.T) {
	for u, want := range map[string]string{
		"https://example.org/plugins/index.json": "https://example.org/plugins/index.json.minisig",
		"https://example.org/index.json?token=x": "https://example.org/index.json.minisig?token=x",
		"file:///srv/my plugins/100%/index.json": "file:///srv/my plugins/100%/index.json.minisig",
	} {
		if got, err := SignatureURL(u); err != nil || got != want {
			t.Errorf("%s: %s, %v", u, got, err)
		}
	}
}

func TestAddress(t *testing.T) {
	defer func(was string) { website.Address = was }(website.Address)
	for site, want := range map[string]string{"": "", "https://example.org": "https://example.org/plugins/index.json"} {
		if website.Address = site; Address() != want {
			t.Errorf("%q: %q", site, Address())
		}
	}
}
