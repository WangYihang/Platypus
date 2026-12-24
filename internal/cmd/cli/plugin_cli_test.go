package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// Tests exercise each subcommand's Run() method directly. Going
// through kong is unnecessary for exit-code coverage and would force
// us to run the binary in a subprocess.

// writeManifest writes a plugin.yaml for hello.wasm that names no real key.
func writeManifest(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "plugin.yaml")
	if err := os.WriteFile(path, []byte(strings.Replace(installTestManifest, "KEYID", "0000000000000000", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCLI_KeygenSignVerifyHappyPath(t *testing.T) {
	dir := t.TempDir()
	skPath := filepath.Join(dir, "sk")
	pkPath := filepath.Join(dir, "pk")
	wasmPath := filepath.Join(dir, "hello.wasm")
	manifestPath := writeManifest(t, dir)
	if err := os.WriteFile(wasmPath, []byte("not really a wasm but signing is byte-agnostic"), 0o600); err != nil {
		t.Fatalf("seed wasm: %v", err)
	}

	rc := &runContext{Context: context.Background()}

	keygen := pluginKeygenCmd{OutSecret: skPath, OutPublic: pkPath}
	if err := keygen.Run(rc); err != nil {
		t.Fatalf("keygen: %v", err)
	}
	for _, p := range []string{skPath, pkPath} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("expected %s: %v", p, err)
		}
	}

	sign := pluginSignCmd{Key: skPath, Manifest: manifestPath, Wasm: wasmPath, SetKeyID: true}
	if err := sign.Run(rc); err != nil {
		t.Fatalf("sign: %v", err)
	}
	if _, err := os.Stat(wasmPath + ".minisig"); err != nil {
		t.Fatalf("expected sig at %s: %v", wasmPath+".minisig", err)
	}

	verify := pluginVerifyCmd{Pub: pkPath, Manifest: manifestPath, Wasm: wasmPath}
	if err := verify.Run(rc); err != nil {
		t.Fatalf("verify happy path: %v", err)
	}
}

func TestCLI_VerifyRejectsTamperedWasm(t *testing.T) {
	dir := t.TempDir()
	skPath := filepath.Join(dir, "sk")
	pkPath := filepath.Join(dir, "pk")
	wasmPath := filepath.Join(dir, "hello.wasm")
	manifestPath := writeManifest(t, dir)
	if err := os.WriteFile(wasmPath, []byte("original"), 0o600); err != nil {
		t.Fatalf("seed wasm: %v", err)
	}

	rc := &runContext{Context: context.Background()}
	if err := (&pluginKeygenCmd{OutSecret: skPath, OutPublic: pkPath}).Run(rc); err != nil {
		t.Fatalf("keygen: %v", err)
	}
	if err := (&pluginSignCmd{Key: skPath, Manifest: manifestPath, Wasm: wasmPath, SetKeyID: true}).Run(rc); err != nil {
		t.Fatalf("sign: %v", err)
	}

	// Tamper with the wasm AFTER signing — verification must fail.
	if err := os.WriteFile(wasmPath, []byte("tampered"), 0o600); err != nil {
		t.Fatalf("tamper: %v", err)
	}
	err := (&pluginVerifyCmd{Pub: pkPath, Manifest: manifestPath, Wasm: wasmPath}).Run(rc)
	// go-minisign lowercased this message in v0.3; match either.
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "invalid signature") {
		t.Errorf("expected verify failure, got %v", err)
	}
}

// sign refuses a manifest that names another key or another wasm, and
// verify a manifest that changed after signing.
func TestCLI_SignCoversTheManifest(t *testing.T) {
	dir := t.TempDir()
	skPath, pkPath := filepath.Join(dir, "sk"), filepath.Join(dir, "pk")
	manifestPath := writeManifest(t, dir)
	wasmPath, otherPath := filepath.Join(dir, "hello.wasm"), filepath.Join(dir, "other.wasm")
	for _, p := range []string{wasmPath, otherPath} {
		if err := os.WriteFile(p, []byte("wasm"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rc := &runContext{Context: context.Background()}
	if err := (&pluginKeygenCmd{OutSecret: skPath, OutPublic: pkPath}).Run(rc); err != nil {
		t.Fatal(err)
	}
	if err := (&pluginSignCmd{Key: skPath, Manifest: manifestPath, Wasm: wasmPath}).Run(rc); !errors.Is(err, pluginbundle.ErrPublisherKeyIDMismatch) {
		t.Fatalf("other key: %v", err)
	}
	if err := (&pluginSignCmd{Key: skPath, Manifest: manifestPath, Wasm: otherPath, SetKeyID: true}).Run(rc); err == nil || !strings.Contains(err.Error(), "runtime.entry") {
		t.Fatalf("other wasm: %v", err)
	}
	if err := (&pluginSignCmd{Key: skPath, Manifest: manifestPath, Wasm: wasmPath, SetKeyID: true}).Run(rc); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath, []byte(strings.Replace(string(raw), "/etc", "/", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := (&pluginVerifyCmd{Pub: pkPath, Manifest: manifestPath, Wasm: wasmPath}).Run(rc); !errors.Is(err, pluginbundle.ErrManifestChanged) {
		t.Fatalf("changed manifest: %v", err)
	}
	if b, err := resolveBundle([]string{manifestPath, wasmPath, wasmPath + ".minisig"}, pkPath); err != nil {
		t.Fatal(err)
	} else if err := b.verifyLocally(); !errors.Is(err, pluginbundle.ErrManifestChanged) {
		t.Fatalf("install of a changed manifest: %v", err)
	}

	// Signed over the wasm only, as before #568.
	secret, err := os.ReadFile(skPath)
	if err != nil {
		t.Fatal(err)
	}
	sk, err := pluginbundle.DecodeSecretKey(string(secret))
	if err != nil {
		t.Fatal(err)
	}
	sig, err := pluginbundle.Sign(sk, []byte("wasm"), "hello")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wasmPath+".minisig", []byte(pluginbundle.EncodeSignature(sig)), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, err := resolveBundle([]string{manifestPath, wasmPath, wasmPath + ".minisig"}, pkPath); err != nil {
		t.Fatal(err)
	} else if err := b.verifyLocally(); !errors.Is(err, pluginbundle.ErrManifestNotSigned) {
		t.Fatalf("install of an old signature: %v", err)
	}
}

func TestCLI_KeygenRefusesOverwriteWithoutForce(t *testing.T) {
	dir := t.TempDir()
	skPath := filepath.Join(dir, "sk")
	pkPath := filepath.Join(dir, "pk")
	if err := os.WriteFile(skPath, []byte("placeholder"), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	rc := &runContext{Context: context.Background()}
	err := (&pluginKeygenCmd{OutSecret: skPath, OutPublic: pkPath}).Run(rc)
	if err == nil || !strings.Contains(err.Error(), "refusing to overwrite") {
		t.Errorf("expected refuse-overwrite, got %v", err)
	}
	// With --force, succeeds.
	if err := (&pluginKeygenCmd{OutSecret: skPath, OutPublic: pkPath, Force: true}).Run(rc); err != nil {
		t.Errorf("with --force: %v", err)
	}
	if info, err := os.Stat(skPath); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("the secret key: %v, %v", info.Mode(), err)
	}
}

func TestCLI_ValidateManifest(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.yaml")
	if err := os.WriteFile(good, []byte(validManifestForCLI), 0o600); err != nil {
		t.Fatalf("seed: %v", err)
	}
	rc := &runContext{Context: context.Background()}
	if err := (&pluginValidateManifestCmd{File: good}).Run(rc); err != nil {
		t.Errorf("happy: %v", err)
	}

	bad := filepath.Join(dir, "bad.yaml")
	if err := os.WriteFile(bad,
		[]byte(strings.Replace(validManifestForCLI, "version: 1.0.0", "version: 1.0", 1)), 0o600); err != nil {
		t.Fatalf("seed bad: %v", err)
	}
	err := (&pluginValidateManifestCmd{File: bad}).Run(rc)
	if err == nil || !strings.Contains(err.Error(), "strict semver") {
		t.Errorf("expected semver error, got %v", err)
	}

	// Missing file.
	if err := (&pluginValidateManifestCmd{File: filepath.Join(dir, "missing.yaml")}).Run(rc); err == nil {
		t.Errorf("expected error for missing file")
	}
}

const validManifestForCLI = `
api_version: 1
id: com.example.demo
name: Demo
version: 1.0.0
author: { name: Test }
runtime:
  type: wasm
  entry: demo.wasm
  abi: extism/1
rpc:
  - name: ping
    request:  { proto: P }
    response: { proto: R }
capabilities:
  kv: true
resources:
  max_memory_mb: 16
  max_invocation_ms: 5000
signature:
  algo: minisign-ed25519
  key_id: ABC
  sig_file: demo.wasm.minisig
`
