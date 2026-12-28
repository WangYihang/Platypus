package plugin

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// A name that shows as something else is refused at install, but a plugin that
// is installed goes on.
func TestTextsAreCheckedOnlyAtInstall(t *testing.T) {
	ctx := context.Background()
	paths := NewPaths(t.TempDir())
	sk, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	reg, err := New(Options{Paths: paths})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close(ctx)
	good := scopedManifest(pk, "1.0.0")
	sig, err := pluginbundle.SignPackage(sk, good, edgeNoopWasm)
	if err != nil {
		t.Fatal(err)
	}
	bad := regexp.MustCompile(`(?m)^name: .*$`).ReplaceAll(good, []byte(`name: "a\u202Eb"`))
	badSig, err := pluginbundle.Sign(sk, edgeNoopWasm, fmt.Sprintf("platypus-plugin:1 %s@1.0.0 manifest-sha256:%x", signedID, sha256.Sum256(bad)))
	if err != nil {
		t.Fatal(err)
	}
	signature := []byte(pluginbundle.EncodeSignature(badSig))
	if err := reg.InstallFromBytes(ctx, packageInstall(pk, "1.0.0", bad, signature), nil); err == nil || !strings.HasPrefix(err.Error(), "manifest_invalid: name has invisible") {
		t.Fatalf("install: %v", err)
	}
	if err := reg.InstallFromBytes(ctx, packageInstall(pk, "1.0.0", good, sig), nil); err != nil {
		t.Fatal(err)
	}
	dir := paths.VersionDir(signedID, "1.0.0")
	for name, data := range map[string][]byte{"plugin.yaml": bad, "noop.wasm.minisig": signature} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	again, err := New(Options{Paths: paths})
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close(ctx)
	again.Load(ctx)
	if l := again.List(); len(l) != 1 || l[0].GetName() != "a\u202eb" {
		t.Fatalf("loaded = %v", l)
	}
}
