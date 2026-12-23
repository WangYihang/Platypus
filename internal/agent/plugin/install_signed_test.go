package plugin

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jedisct1/go-minisign"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

const signedID = "com.example.signed"

// scopedManifest is a manifest that asks to read /etc/hosts.
func scopedManifest(pk minisign.PublicKey, version string) []byte {
	return []byte(strings.Replace(installManifestFor(signedID, version, pluginbundle.HumanKeyID(pk)),
		"resources:", "capabilities:\n  fs.read: { paths: [/etc/hosts] }\nresources:", 1))
}

func packageInstall(pk minisign.PublicKey, version string, manifest, sig []byte) InstallParams {
	return InstallParams{
		PluginID: signedID, Version: version, PublisherPubkey: []byte(pluginbundle.EncodePublicKey(pk, "")),
		Manifest: manifest, Wasm: edgeNoopWasm, Signature: sig, GrantedCapabilities: []pluginbundle.CapabilityID{pluginbundle.CapFSRead},
	}
}

// signedOldWay signs the wasm only, as before #568.
func signedOldWay(t *testing.T, sk pluginbundle.SecretKey) []byte {
	t.Helper()
	sig, err := pluginbundle.Sign(sk, edgeNoopWasm, signedID+"@1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	return []byte(pluginbundle.EncodeSignature(sig))
}

// The agent refuses a changed manifest at install and at every load, and
// a refused upgrade leaves the running version alone.
func TestAgentRefusesChangedManifest(t *testing.T) {
	ctx := context.Background()
	paths := NewPaths(t.TempDir())
	reg, err := New(Options{Paths: paths})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close(ctx)
	sk, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	manifest := scopedManifest(pk, "1.0.0")
	sig, err := pluginbundle.SignPackage(sk, manifest, edgeNoopWasm)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.InstallFromBytes(ctx, packageInstall(pk, "1.0.0", manifest, sig), nil); err != nil {
		t.Fatal(err)
	}

	next := scopedManifest(pk, "1.1.0")
	nextSig, err := pluginbundle.SignPackage(sk, next, edgeNoopWasm)
	if err != nil {
		t.Fatal(err)
	}
	wider := bytes.Replace(next, []byte("/etc/hosts"), []byte("/"), 1)
	if err := reg.InstallFromBytes(ctx, packageInstall(pk, "1.1.0", wider, nextSig), nil); err == nil || !strings.HasPrefix(err.Error(), "manifest_changed:") {
		t.Fatalf("changed upgrade: %v", err)
	}
	if err := reg.InstallFromBytes(ctx, packageInstall(pk, "1.1.0", next, signedOldWay(t, sk)), nil); err == nil || !strings.HasPrefix(err.Error(), "manifest_not_signed:") {
		t.Fatalf("upgrade signed the old way: %v", err)
	}
	if l := reg.List(); len(l) != 1 || l[0].GetVersion() != "1.0.0" {
		t.Fatalf("installed = %v", l)
	}

	file := paths.ManifestFile(signedID, "1.0.0")
	load := func() int {
		again, err := New(Options{Paths: paths})
		if err != nil {
			t.Fatal(err)
		}
		defer again.Close(ctx)
		again.Load(ctx)
		return len(again.List())
	}
	if n := load(); n != 1 {
		t.Fatalf("loaded %d", n)
	}
	if err := os.WriteFile(file, bytes.Replace(manifest, []byte("/etc/hosts"), []byte("/"), 1), 0o600); err != nil {
		t.Fatal(err)
	}
	if n := load(); n != 0 {
		t.Fatalf("a plugin with a changed manifest was loaded")
	}
}

// What an agent before #568 has installed, signed over the wasm only and
// with a manifest that may name any key, keeps running, and its next
// version replaces it.
func TestAgentKeepsPluginsSignedTheOldWay(t *testing.T) {
	ctx := context.Background()
	paths := NewPaths(t.TempDir())
	sk, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	_, otherPK, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	dir := paths.VersionDir(signedID, "1.0.0")
	for file, data := range map[string][]byte{
		filepath.Join(dir, "plugin.yaml"):                   scopedManifest(otherPK, "1.0.0"),
		filepath.Join(dir, "noop.wasm"):                     edgeNoopWasm,
		filepath.Join(dir, "noop.wasm.minisig"):             signedOldWay(t, sk),
		paths.PublisherKeyFile(pluginbundle.HumanKeyID(pk)): []byte(pluginbundle.EncodePublicKey(pk, "")),
	} {
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cat, err := LoadCatalog(paths.CatalogFile())
	if err != nil {
		t.Fatal(err)
	}
	if err := cat.Upsert(CatalogEntry{ID: signedID, Version: "1.0.0", Enabled: true, PublisherKeyID: pluginbundle.HumanKeyID(pk)}); err != nil {
		t.Fatal(err)
	}

	reg, err := New(Options{Paths: paths})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close(ctx)
	reg.Load(ctx)
	l := reg.plugins[signedID]
	if l == nil || !l.manifestNotSigned {
		t.Fatalf("loaded = %+v", l)
	}
	inst, err := l.pool.acquire(ctx)
	if err != nil {
		t.Fatalf("does not run: %v", err)
	}
	l.pool.release(inst, false)

	next := scopedManifest(pk, "1.1.0")
	sig, err := pluginbundle.SignPackage(sk, next, edgeNoopWasm)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.InstallFromBytes(ctx, packageInstall(pk, "1.1.0", next, sig), nil); err != nil {
		t.Fatal(err)
	}
	if v := reg.List()[0].GetVersion(); v != "1.1.0" {
		t.Errorf("version = %s", v)
	}
}
