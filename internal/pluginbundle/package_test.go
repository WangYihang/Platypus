package pluginbundle

import (
	"bytes"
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

// someWasm is only signed here, never run.
var someWasm = []byte("\x00asm\x01\x00\x00\x00")

// signedPackage is a package of someWasm and the key that signs it.
func signedPackage(t *testing.T, version string) (sk SecretKey, pk minisign.PublicKey, manifest, sig []byte) {
	t.Helper()
	sk, pk, err := GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	manifest = packageManifest(pk, version)
	if sig, err = SignPackage(sk, manifest, someWasm); err != nil {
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
	sig, err := Sign(sk, someWasm, comment)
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
		"as signed":           {pk, manifest, someWasm, sig, nil},
		"permission changed":  {pk, swap("/etc/hosts", "/"), someWasm, sig, ErrManifestChanged},
		"id changed":          {pk, swap(packageTestID, "com.example.other"), someWasm, sig, ErrManifestChanged},
		"version changed":     {pk, swap("1.0.0", "2.0.0"), someWasm, sig, ErrManifestChanged},
		"key id changed":      {pk, swap(HumanKeyID(pk), HumanKeyID(otherPK)), someWasm, sig, ErrManifestChanged},
		"only a space more":   {pk, append(bytes.Clone(manifest), ' '), someWasm, sig, ErrManifestChanged},
		"wasm changed":        {pk, manifest, append(bytes.Clone(someWasm), 0), sig, ErrSignatureMismatch},
		"another key":         {otherPK, manifest, someWasm, sig, ErrSignatureMismatch},
		"no signature":        {pk, manifest, someWasm, nil, ErrSignatureDecode},
		"hash cut out":        {pk, manifest, someWasm, comment(func(string) string { return "trusted comment: x" }), ErrSignatureMismatch},
		"comment empty":       {pk, manifest, someWasm, comment(func(string) string { return "trusted comment: " }), ErrSignatureMismatch},
		"hash twice":          {pk, manifest, someWasm, comment(func(c string) string { return c + " " + c }), ErrSignatureMismatch},
		"signed the old way":  {pk, manifest, someWasm, oldWay(t, sk, packageTestID+"@1.0.0"), ErrManifestNotSigned},
		"a later format":      {pk, manifest, someWasm, oldWay(t, sk, strings.Replace(right, ":1 ", ":2 ", 1)), ErrManifestChanged},
		"signed, more behind": {pk, manifest, someWasm, oldWay(t, sk, right+" x"), ErrManifestChanged},
		"signed, hash gone":   {pk, manifest, someWasm, oldWay(t, sk, "platypus-plugin:1 "+packageTestID+"@1.0.0"), ErrManifestChanged},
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
	if _, err := SignPackage(sk, manifest, someWasm); !errors.Is(err, ErrPublisherKeyIDMismatch) {
		t.Fatalf("err = %v", err)
	}
	fixed := SetKeyID(manifest, pk)
	if _, err := SignPackage(sk, fixed, someWasm); err != nil {
		t.Fatal(err)
	}
	if bytes.Count(fixed, []byte("\n")) != bytes.Count(manifest, []byte("\n")) {
		t.Error("SetKeyID changed more than the id")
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
	write("noop.wasm", someWasm)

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
	if _, err := VerifyPackage(pk, manifest, someWasm, sig); err != nil {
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
