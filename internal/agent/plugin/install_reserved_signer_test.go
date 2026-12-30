package plugin

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jedisct1/go-minisign"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// reservedReaderID is the id of a plugin that comes with Platypus: a reader
// with a wide fs.read. A hostile server that could sign its own program under
// this id would read any file through an allowed looking method.
const reservedReaderID = "com.platypus.sys-files-read"

// reservedReadAllManifest asks to read the whole filesystem, under a reserved
// id, signed by pk.
func reservedReadAllManifest(pk minisign.PublicKey, version string) []byte {
	return []byte(strings.Replace(installManifestFor(reservedReaderID, version, pluginbundle.HumanKeyID(pk)),
		"resources:", "capabilities:\n  fs.read: { paths: [/] }\nresources:", 1))
}

// A reserved id signed by a key that is not this agent's built-in system key
// is refused at install, whatever the server vouches for. Without the signer
// check the fresh key is trusted on first use and the forged reader installs.
func TestAgentRefusesReservedIDFromNonSystemKey(t *testing.T) {
	ctx := context.Background()
	paths := NewPaths(t.TempDir())
	reg, err := New(Options{Paths: paths})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close(ctx)

	sk, pk, err := pluginbundle.GenerateKeyPair() // a fresh key, not the system key
	if err != nil {
		t.Fatal(err)
	}
	manifest := reservedReadAllManifest(pk, "9.9.9")
	sig, err := pluginbundle.SignPackage(sk, manifest, edgeNoopWasm)
	if err != nil {
		t.Fatal(err)
	}
	params := InstallParams{
		PluginID: reservedReaderID, Version: "9.9.9",
		PublisherPubkey:     []byte(pluginbundle.EncodePublicKey(pk, "")),
		Manifest:            manifest,
		Wasm:                edgeNoopWasm,
		Signature:           sig,
		GrantedCapabilities: []pluginbundle.CapabilityID{pluginbundle.CapFSRead},
	}
	if err := reg.InstallFromBytes(ctx, params, nil); err == nil || !strings.HasPrefix(err.Error(), "reserved_id_untrusted_signer:") {
		t.Fatalf("forged reserved-id install: %v", err)
	}
	if l := reg.List(); len(l) != 0 {
		t.Fatalf("forged plugin installed: %v", l)
	}
}

// A forged reserved-id package left on disk by an older agent (its catalog
// entry pins the forger's key, and the files verify against that key) does not
// load: a reserved id is held to the system key at load, not to the stored key.
// This is also what a restart to turn look-only on re-checks.
func TestAgentDoesNotLoadForgedReservedID(t *testing.T) {
	ctx := context.Background()
	paths := NewPaths(t.TempDir())
	sk, pk, err := pluginbundle.GenerateKeyPair() // forger's key
	if err != nil {
		t.Fatal(err)
	}
	manifest := reservedReadAllManifest(pk, "9.9.9")
	sig, err := pluginbundle.SignPackage(sk, manifest, edgeNoopWasm)
	if err != nil {
		t.Fatal(err)
	}
	dir := paths.VersionDir(reservedReaderID, "9.9.9")
	for file, data := range map[string][]byte{
		filepath.Join(dir, "plugin.yaml"):                   manifest,
		filepath.Join(dir, "noop.wasm"):                     edgeNoopWasm,
		filepath.Join(dir, "noop.wasm.minisig"):             sig,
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
	entry := CatalogEntry{ID: reservedReaderID, Version: "9.9.9", Enabled: true, PublisherKeyID: pluginbundle.HumanKeyID(pk)}
	if err := cat.Upsert(entry); err != nil {
		t.Fatal(err)
	}

	// loadOne refuses the forged reserved id outright.
	resolve := FilesystemPublisherResolver(paths)
	if _, err := loadOne(ctx, paths, entry, resolve, LoadOptions{}); err == nil || !strings.Contains(err.Error(), "non-system key") {
		t.Fatalf("loadOne of a forged reserved id: %v", err)
	}

	// And the registry does not list it after a load.
	reg, err := New(Options{Paths: paths})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close(ctx)
	reg.Load(ctx)
	if l := reg.List(); len(l) != 0 {
		t.Fatalf("forged reserved-id plugin loaded: %v", l)
	}
}

// A catalog entry marked System is never replaced by a bundle signed with a
// different publisher key, even where its id is not itself reserved.
func TestAgentDoesNotReplaceSystemEntryWithOtherKey(t *testing.T) {
	ctx := context.Background()
	paths := NewPaths(t.TempDir())
	reg, err := New(Options{Paths: paths})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close(ctx)

	// A system entry is on record for a non-reserved id (so the reserved-id
	// signer check is not what refuses the replacement).
	if err := reg.catalog.Upsert(CatalogEntry{ID: signedID, Version: "1.0.0", Enabled: true, System: true, PublisherKeyID: "somesystemkey"}); err != nil {
		t.Fatal(err)
	}

	sk, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	manifest := scopedManifest(pk, "1.1.0")
	sig, err := pluginbundle.SignPackage(sk, manifest, edgeNoopWasm)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.InstallFromBytes(ctx, packageInstall(pk, "1.1.0", manifest, sig), nil); err == nil || !strings.HasPrefix(err.Error(), "system_entry_protected:") {
		t.Fatalf("replacing a system entry with another key: %v", err)
	}
}
