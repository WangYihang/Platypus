package plugin

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/jedisct1/go-minisign"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// keyPairWithID returns a fresh key pair whose key id is forced to id,
// i.e. a different key claiming an existing key id.
func keyPairWithID(t *testing.T, id [8]byte) (pluginbundle.SecretKey, minisign.PublicKey) {
	t.Helper()
	sk, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	sk.KeyID, pk.KeyId = id, id
	return sk, pk
}

func installSigned(t *testing.T, reg *Registry, id string, sk pluginbundle.SecretKey, pk minisign.PublicKey) (string, error) {
	t.Helper()
	manifest := []byte(installManifestFor(id, "1.2.3", pluginbundle.HumanKeyID(pk)))
	sig, err := pluginbundle.SignPackage(sk, manifest, edgeNoopWasm)
	if err != nil {
		t.Fatal(err)
	}
	code := ""
	err = reg.InstallFromBytes(context.Background(), InstallParams{
		PluginID:        id,
		Version:         "1.2.3",
		PublisherPubkey: []byte(pluginbundle.EncodePublicKey(pk, "")),
		Manifest:        manifest,
		Wasm:            edgeNoopWasm,
		Signature:       sig,
	}, func(p *v2pb.PluginInstallProgress) {
		if p.GetPhase() == v2pb.PluginInstallProgress_PHASE_FAILED {
			code = p.GetErrorCode()
		}
	})
	return code, err
}

func newPinRegistry(t *testing.T) (*Registry, Paths) {
	t.Helper()
	paths := NewPaths(t.TempDir())
	reg, err := New(Options{Paths: paths})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	t.Cleanup(func() { reg.Close(context.Background()) })
	return reg, paths
}

// Trust on first use: the first key for a key id is stored; a later
// install presenting another key for that id is refused and the stored
// key stays.
func TestInstall_RefusesReplacingPinnedPublisherKey(t *testing.T) {
	reg, paths := newPinRegistry(t)
	sk, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	if code, err := installSigned(t, reg, "com.example.first", sk, pk); err != nil {
		t.Fatalf("first install: %v (%s)", err, code)
	}
	keyFile := paths.PublisherKeyFile(pluginbundle.HumanKeyID(pk))
	before, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatalf("publisher key not stored: %v", err)
	}

	// Same key again (another plugin): fine.
	if code, err := installSigned(t, reg, "com.example.second", sk, pk); err != nil {
		t.Fatalf("same-key install: %v (%s)", err, code)
	}

	// A different key under the same id: refused before anything lands.
	sk2, pk2 := keyPairWithID(t, pk.KeyId)
	code, err := installSigned(t, reg, "com.example.impostor", sk2, pk2)
	if err == nil || code != "publisher_key_conflict" {
		t.Fatalf("impostor install: err=%v code=%q, want publisher_key_conflict", err, code)
	}
	if reg.HasInstalledVersion("com.example.impostor", "1.2.3") {
		t.Fatal("impostor plugin was installed")
	}
	if _, statErr := os.Stat(paths.VersionDir("com.example.impostor", "1.2.3")); !os.IsNotExist(statErr) {
		t.Fatalf("impostor plugin left files behind: %v", statErr)
	}
	after, _ := os.ReadFile(keyFile)
	if string(after) != string(before) {
		t.Fatal("pinned publisher key was replaced")
	}
	// Also enforced at the persistence step.
	if err := reg.persistPublisherKey(pluginbundle.HumanKeyID(pk2), []byte(pluginbundle.EncodePublicKey(pk2, ""))); !errors.Is(err, ErrPublisherKeyConflict) {
		t.Fatalf("persistPublisherKey over a pinned key: %v, want ErrPublisherKeyConflict", err)
	}
}

// A key claiming the system publisher's key id must be the compiled-in
// key, even on an agent that has never stored it.
func TestInstall_RefusesForgedSystemPublisherKey(t *testing.T) {
	reg, paths := newPinRegistry(t)
	sys, _ := pluginbundle.SystemPublisher()
	sk, pk := keyPairWithID(t, sys.KeyId)
	code, err := installSigned(t, reg, "com.platypus.sys-forged", sk, pk)
	if err == nil || code != "publisher_key_conflict" {
		t.Fatalf("forged system key install: err=%v code=%q, want publisher_key_conflict", err, code)
	}
	if _, statErr := os.Stat(paths.PublisherKeyFile(pluginbundle.HumanKeyID(pk))); !os.IsNotExist(statErr) {
		t.Fatalf("forged system key was stored: %v", statErr)
	}
}

// At load time the system key id resolves to the compiled-in key, not
// to whatever publishers/<id>.pub holds.
func TestFilesystemResolverPinsSystemKey(t *testing.T) {
	paths := NewPaths(t.TempDir())
	sys, sysID := pluginbundle.SystemPublisher()
	_, forged := keyPairWithID(t, sys.KeyId)
	if err := os.MkdirAll(paths.PublishersDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.PublisherKeyFile(sysID), []byte(pluginbundle.EncodePublicKey(forged, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := FilesystemPublisherResolver(paths)(sysID)
	if err != nil {
		t.Fatal(err)
	}
	if !pluginbundle.IsSystemPublisherKey(got) {
		t.Fatal("resolver returned the on-disk key for the system key id")
	}
}
