package plugin

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jedisct1/go-minisign"
)

const packageTestID = "com.example.signed"

// signedPackage is a package of edgeNoopWasm and the key that signs it.
func signedPackage(t *testing.T, version string) (sk SecretKey, pk minisign.PublicKey, manifest, sig []byte) {
	t.Helper()
	sk, pk, err := GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	manifest = packageManifest(pk, version)
	if sig, err = SignPackage(sk, manifest, edgeNoopWasm); err != nil {
		t.Fatal(err)
	}
	return sk, pk, manifest, sig
}

func packageManifest(pk minisign.PublicKey, version string) []byte {
	return []byte(`api_version: 1
id: ` + packageTestID + `
name: Signed
version: ` + version + `
author: { name: Test }
license: MIT
runtime: { type: wasm, entry: noop.wasm, abi: extism/1 }
rpc:
  - name: noop
capabilities:
  fs.read:
    paths: [/etc/hosts]
resources: { max_memory_mb: 16, max_invocation_ms: 1000 }
signature:
  algo: minisign-ed25519
  key_id: ` + HumanKeyID(pk) + `
  sig_file: noop.wasm.minisig
`)
}

func oldWay(t *testing.T, sk SecretKey, comment string) []byte {
	t.Helper()
	sig, err := Sign(sk, edgeNoopWasm, comment)
	if err != nil {
		t.Fatal(err)
	}
	return []byte(EncodeSignature(sig))
}

func TestVerifyPackage(t *testing.T) {
	sk, pk, manifest, sig := signedPackage(t, "1.0.0")
	_, otherPK, _, _ := signedPackage(t, "1.0.0")
	swap := func(from, to string) []byte {
		t.Helper()
		out := bytes.Replace(manifest, []byte(from), []byte(to), 1)
		if bytes.Equal(out, manifest) {
			t.Fatalf("%q is not in the manifest", from)
		}
		return out
	}
	comment := func(change func(string) string) []byte {
		lines := strings.Split(string(sig), "\n")
		lines[2] = change(lines[2])
		return []byte(strings.Join(lines, "\n"))
	}
	m, err := ParseManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	right := packageComment(m, manifest)

	cases := map[string]struct {
		pk                  minisign.PublicKey
		manifest, wasm, sig []byte
		want                error
	}{
		"as signed":           {pk, manifest, edgeNoopWasm, sig, nil},
		"permission changed":  {pk, swap("/etc/hosts", "/"), edgeNoopWasm, sig, ErrManifestChanged},
		"id changed":          {pk, swap(packageTestID, "com.example.other"), edgeNoopWasm, sig, ErrManifestChanged},
		"version changed":     {pk, swap("1.0.0", "2.0.0"), edgeNoopWasm, sig, ErrManifestChanged},
		"key id changed":      {pk, swap(HumanKeyID(pk), HumanKeyID(otherPK)), edgeNoopWasm, sig, ErrManifestChanged},
		"only a space more":   {pk, append(bytes.Clone(manifest), ' '), edgeNoopWasm, sig, ErrManifestChanged},
		"wasm changed":        {pk, manifest, append(bytes.Clone(edgeNoopWasm), 0), sig, ErrSignatureMismatch},
		"another key":         {otherPK, manifest, edgeNoopWasm, sig, ErrSignatureMismatch},
		"no signature":        {pk, manifest, edgeNoopWasm, nil, ErrSignatureDecode},
		"hash cut out":        {pk, manifest, edgeNoopWasm, comment(func(string) string { return "trusted comment: x" }), ErrSignatureMismatch},
		"comment empty":       {pk, manifest, edgeNoopWasm, comment(func(string) string { return "trusted comment: " }), ErrSignatureMismatch},
		"hash twice":          {pk, manifest, edgeNoopWasm, comment(func(c string) string { return c + " " + c }), ErrSignatureMismatch},
		"signed the old way":  {pk, manifest, edgeNoopWasm, oldWay(t, sk, packageTestID+"@1.0.0"), ErrManifestNotSigned},
		"a later format":      {pk, manifest, edgeNoopWasm, oldWay(t, sk, strings.Replace(right, ":1 ", ":2 ", 1)), ErrManifestChanged},
		"signed, more behind": {pk, manifest, edgeNoopWasm, oldWay(t, sk, right+" x"), ErrManifestChanged},
		"signed, hash gone":   {pk, manifest, edgeNoopWasm, oldWay(t, sk, "platypus-plugin:1 "+packageTestID+"@1.0.0"), ErrManifestChanged},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			m, err := VerifyPackage(tc.pk, tc.manifest, tc.wasm, tc.sig)
			if !errors.Is(err, tc.want) || (tc.want == nil) != (err == nil) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if usable := tc.want == nil || errors.Is(tc.want, ErrManifestNotSigned); (m != nil) != usable {
				t.Errorf("manifest = %v", m)
			}
		})
	}
}

// A signature over a manifest that names another key is refused, and
// SignPackage does not make one; SetKeyID repairs the manifest.
func TestSignPackageKeyID(t *testing.T) {
	sk, pk, _, _ := signedPackage(t, "1.0.0")
	_, otherPK, _, _ := signedPackage(t, "1.0.0")
	manifest := packageManifest(otherPK, "1.0.0")
	if _, err := SignPackage(sk, manifest, edgeNoopWasm); !errors.Is(err, ErrPublisherKeyIDMismatch) {
		t.Fatalf("err = %v", err)
	}
	fixed := SetKeyID(manifest, pk)
	if _, err := SignPackage(sk, fixed, edgeNoopWasm); err != nil {
		t.Fatal(err)
	}
	if bytes.Count(fixed, []byte("\n")) != bytes.Count(manifest, []byte("\n")) {
		t.Error("SetKeyID changed more than the id")
	}
}

func packageInstall(pk minisign.PublicKey, version string, manifest, sig []byte) InstallParams {
	return InstallParams{
		PluginID: packageTestID, Version: version, PublisherPubkey: []byte(EncodePublicKey(pk, "")),
		Manifest: manifest, Wasm: edgeNoopWasm, Signature: sig, GrantedCapabilities: []CapabilityID{CapFSRead},
	}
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
	sk, pk, manifest, sig := signedPackage(t, "1.0.0")
	if err := reg.InstallFromBytes(ctx, packageInstall(pk, "1.0.0", manifest, sig), nil); err != nil {
		t.Fatal(err)
	}

	next := packageManifest(pk, "1.1.0")
	nextSig, err := SignPackage(sk, next, edgeNoopWasm)
	if err != nil {
		t.Fatal(err)
	}
	wider := bytes.Replace(next, []byte("/etc/hosts"), []byte("/"), 1)
	if err := reg.InstallFromBytes(ctx, packageInstall(pk, "1.1.0", wider, nextSig), nil); err == nil || !strings.HasPrefix(err.Error(), "manifest_changed:") {
		t.Fatalf("changed upgrade: %v", err)
	}
	if err := reg.InstallFromBytes(ctx, packageInstall(pk, "1.1.0", next, oldWay(t, sk, "x")), nil); err == nil || !strings.HasPrefix(err.Error(), "manifest_not_signed:") {
		t.Fatalf("upgrade signed the old way: %v", err)
	}
	if l := reg.List(); len(l) != 1 || l[0].GetVersion() != "1.0.0" {
		t.Fatalf("installed = %v", l)
	}

	file := paths.ManifestFile(packageTestID, "1.0.0")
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
	sk, pk, _, _ := signedPackage(t, "1.0.0")
	_, otherPK, _, _ := signedPackage(t, "1.0.0")
	dir := paths.VersionDir(packageTestID, "1.0.0")
	for file, data := range map[string][]byte{
		filepath.Join(dir, "plugin.yaml"):       packageManifest(otherPK, "1.0.0"),
		filepath.Join(dir, "noop.wasm"):         edgeNoopWasm,
		filepath.Join(dir, "noop.wasm.minisig"): oldWay(t, sk, packageTestID+"@1.0.0"),
		paths.PublisherKeyFile(HumanKeyID(pk)):  []byte(EncodePublicKey(pk, "")),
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
	if err := cat.Upsert(CatalogEntry{ID: packageTestID, Version: "1.0.0", Enabled: true, PublisherKeyID: HumanKeyID(pk)}); err != nil {
		t.Fatal(err)
	}

	reg, err := New(Options{Paths: paths})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close(ctx)
	reg.Load(ctx)
	l := reg.plugins[packageTestID]
	if l == nil || !l.manifestNotSigned {
		t.Fatalf("loaded = %+v", l)
	}
	inst, err := l.pool.acquire(ctx)
	if err != nil {
		t.Fatalf("does not run: %v", err)
	}
	l.pool.release(inst, false)

	next := packageManifest(pk, "1.1.0")
	sig, err := SignPackage(sk, next, edgeNoopWasm)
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

// The upstream minisign tool and ours understand each other.
func TestPackageWithUpstreamMinisign(t *testing.T) {
	tool, err := exec.LookPath("minisign")
	if err != nil {
		t.Skip("minisign is not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(tool, args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("minisign %v: %v\n%s", args, err, out)
		}
	}
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("noop.wasm", edgeNoopWasm)

	// Theirs, ours checks.
	run("-G", "-W", "-p", "theirs.pub", "-s", "theirs.key")
	pk, _, err := LoadPublicKey(filepath.Join(dir, "theirs.pub"))
	if err != nil {
		t.Fatal(err)
	}
	manifest := packageManifest(pk, "1.0.0")
	m, err := ParseManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	run("-S", "-s", "theirs.key", "-m", "noop.wasm", "-t", packageComment(m, manifest))
	sig, err := os.ReadFile(filepath.Join(dir, "noop.wasm.minisig"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyPackage(pk, manifest, edgeNoopWasm, sig); err != nil {
		t.Errorf("signed by minisign: %v", err)
	}

	// Ours, theirs checks.
	_, ours, _, oursSig := signedPackage(t, "1.0.0")
	write("ours.pub", []byte(EncodePublicKey(ours, "")))
	write("noop.wasm.minisig", oursSig)
	run("-V", "-p", "ours.pub", "-m", "noop.wasm")
}

// The format is what website/scripts/plugins.mjs and authors write too.
func TestPackageCommentFormat(t *testing.T) {
	got := packageComment(&Manifest{ID: "a.b", Version: "1.2.3"}, nil)
	want := "platypus-plugin:1 a.b@1.2.3 manifest-sha256:" + hex.EncodeToString([]byte{
		0xe3, 0xb0, 0xc4, 0x42, 0x98, 0xfc, 0x1c, 0x14, 0x9a, 0xfb, 0xf4, 0xc8, 0x99, 0x6f, 0xb9, 0x24,
		0x27, 0xae, 0x41, 0xe4, 0x64, 0x9b, 0x93, 0x4c, 0xa4, 0x95, 0x99, 0x1b, 0x78, 0x52, 0xb8, 0x55,
	})
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
