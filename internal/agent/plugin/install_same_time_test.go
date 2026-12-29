package plugin

import (
	"context"
	"os"
	"sync"
	"testing"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// The server installs a system plugin by itself, and an administrator may
// install the same one in that moment. Both succeed, and its files are there.
func TestInstallsOfOnePluginAtTheSameTime(t *testing.T) {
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

	var installs sync.WaitGroup
	for range 16 {
		installs.Go(func() {
			if err := reg.InstallFromBytes(ctx, packageInstall(pk, "1.0.0", manifest, sig), nil); err != nil {
				t.Error(err)
			}
		})
	}
	installs.Wait()
	if _, err := os.Stat(paths.ManifestFile(signedID, "1.0.0")); err != nil {
		t.Error(err)
	}
	if v, ok := reg.LoadedVersion(signedID); !ok || v != "1.0.0" {
		t.Errorf("loaded %q, %v", v, ok)
	}
}
