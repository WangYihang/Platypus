package plugin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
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

// What an agent of v2.0.0-rc.1 installed, signed over the wasm only, does not
// run any more, and the agent does not name it as installed. So the server
// sends it again, and the same version, signed with its manifest, takes its
// place and finds its data.
func TestAgentRefusesInstalledPluginsSignedTheOldWay(t *testing.T) {
	ctx := context.Background()
	paths := NewPaths(t.TempDir())
	sk, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	dir := paths.VersionDir(signedID, "1.0.0")
	for file, data := range map[string][]byte{
		filepath.Join(dir, "plugin.yaml"):                   scopedManifest(pk, "1.0.0"),
		filepath.Join(dir, "noop.wasm"):                     edgeNoopWasm,
		filepath.Join(dir, "noop.wasm.minisig"):             signedOldWay(t, sk),
		filepath.Join(paths.StateDir(signedID), "mine"):     []byte("kept"),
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
	entry := CatalogEntry{ID: signedID, Version: "1.0.0", Enabled: true, PublisherKeyID: pluginbundle.HumanKeyID(pk)}
	if err := cat.Upsert(entry); err != nil {
		t.Fatal(err)
	}
	resolve := func(string) (minisign.PublicKey, error) { return pk, nil }
	if _, err := loadOne(ctx, paths, entry, resolve, LoadOptions{}); !errors.Is(err, pluginbundle.ErrManifestNotSigned) || !strings.Contains(err.Error(), "has to sign the plugin again") {
		t.Fatalf("err = %v", err)
	}

	reg, err := New(Options{Paths: paths})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close(ctx)
	reg.Load(ctx)
	if l := reg.List(); len(l) != 0 {
		t.Fatalf("installed = %v", l)
	}

	manifest := scopedManifest(pk, "1.0.0")
	sig, err := pluginbundle.SignPackage(sk, manifest, edgeNoopWasm)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.InstallFromBytes(ctx, packageInstall(pk, "1.0.0", manifest, sig), nil); err != nil {
		t.Fatal(err)
	}
	again, err := New(Options{Paths: paths})
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close(ctx)
	again.Load(ctx)
	l := again.plugins[signedID]
	if l == nil {
		t.Fatal("not loaded after a restart")
	}
	inst, err := l.pool.acquire(ctx)
	if err != nil {
		t.Fatalf("does not run: %v", err)
	}
	l.pool.release(inst, false)
	if data, err := os.ReadFile(filepath.Join(paths.StateDir(signedID), "mine")); err != nil || string(data) != "kept" {
		t.Fatalf("its data: %q, %v", data, err)
	}
}

// A plugin of somebody else that an earlier agent installed does not serve
// the host's terminals any more: it is not loaded.
func TestAgentDoesNotLoadForeignHostStreams(t *testing.T) {
	ctx := context.Background()
	sk, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	for stream, want := range map[string]int{"PLUGIN_STREAM": 1, "PROCESS_OPEN": 0} {
		paths := NewPaths(t.TempDir())
		manifest := append(scopedManifest(pk, "1.0.0"), "\nstreams:\n  - {name: s, stream_type: STREAM_TYPE_"+stream+", host_handler: \"wasm:s\"}\n"...)
		// SignPackage refuses it now, so this is what it made before.
		sig, err := pluginbundle.Sign(sk, edgeNoopWasm, fmt.Sprintf("platypus-plugin:1 %s@1.0.0 manifest-sha256:%x", signedID, sha256.Sum256(manifest)))
		if err != nil {
			t.Fatal(err)
		}
		dir := paths.VersionDir(signedID, "1.0.0")
		for file, data := range map[string][]byte{
			filepath.Join(dir, "plugin.yaml"):                   manifest,
			filepath.Join(dir, "noop.wasm"):                     edgeNoopWasm,
			filepath.Join(dir, "noop.wasm.minisig"):             []byte(pluginbundle.EncodeSignature(sig)),
			paths.PublisherKeyFile(pluginbundle.HumanKeyID(pk)): []byte(pluginbundle.EncodePublicKey(pk, "")),
		} {
			if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o700), os.WriteFile(file, data, 0o600)); err != nil {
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
		reg.Load(ctx)
		if n := len(reg.List()); n != want || reg.HasTerminals() {
			t.Errorf("%s: loaded %d, terminals %v", stream, n, reg.HasTerminals())
		}
		reg.Close(ctx)
	}
}
