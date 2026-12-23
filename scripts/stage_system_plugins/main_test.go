package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/scripts/systemkey"
)

const manifest = `api_version: 1
id: com.platypus.one
name: One
version: 1.0.0
author: { name: Test }
license: MIT
runtime: { type: wasm, entry: one.wasm, abi: extism/1 }
rpc:
  - name: noop
resources: { max_memory_mb: 16, max_invocation_ms: 1000 }
signature:
  algo: minisign-ed25519
  key_id: 0000000000000000
  sig_file: one.wasm.minisig
`

func write(t *testing.T, file, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func wantError(t *testing.T, err error, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if err == nil || !strings.Contains(err.Error(), text) {
			t.Fatalf("err = %v, want %q", err, text)
		}
	}
}

// Without the system key nothing is signed and nothing is written.
func TestStageNeedsTheSystemKey(t *testing.T) {
	t.Chdir(t.TempDir())
	write(t, pluginsRoot+"/one/plugin.yaml", manifest)
	wantError(t, run(false), "no signing key", pluginbundle.SystemPublisherKeyID(), systemkey.Path, "--new-key")

	write(t, systemkey.Path, "garbage")
	wantError(t, run(false), "unreadable")
	wantError(t, run(true), "unreadable")

	sk, _, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	write(t, systemkey.Path, pluginbundle.EncodeSecretKey(sk))
	wantError(t, run(false), "compiled in", pluginbundle.HumanKeyID(sk.PublicKey()))
	if _, err := os.Stat(stagedRoot); !os.IsNotExist(err) {
		t.Errorf("staged something: %v", err)
	}
}

// A batch signs both files, and fails when a plugin is not built or when
// a staged package, also one it did not write, is not signed the new way.
func TestStageSignsAndVerifies(t *testing.T) {
	t.Chdir(t.TempDir())
	write(t, pluginsRoot+"/one/plugin.yaml", manifest)
	wantError(t, run(true), "one is not built")

	key, err := os.ReadFile(systemkey.Path)
	if err != nil {
		t.Fatal(err)
	}
	write(t, pluginsRoot+"/one/target/wasm32-unknown-unknown/release/one.wasm", "\x00asm")
	if err := run(true); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(systemkey.Path); string(again) != string(key) {
		t.Error("--new-key replaced a key that was there")
	}

	sk, err := pluginbundle.DecodeSecretKey(string(key))
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(stagedRoot, "com.platypus.two", "1.0.0")
	sig, err := pluginbundle.Sign(sk, []byte("\x00asm"), "com.platypus.two@1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	write(t, other+"/plugin.yaml", strings.ReplaceAll(manifest, ".one", ".two"))
	write(t, other+"/one.wasm", "\x00asm")
	write(t, other+"/one.wasm.minisig", pluginbundle.EncodeSignature(sig))
	wantError(t, run(true), other, pluginbundle.ErrManifestNotSigned.Error())
	if n, _ := verifyStaged(stagedRoot, sk.PublicKey()); n != 1 {
		t.Errorf("verified %d", n)
	}
}
