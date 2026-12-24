package plugin

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Freeze lets the install that writes end first, and no other one starts.
func TestFreeze(t *testing.T) {
	paths := NewPaths(t.TempDir())
	reg, err := New(Options{Paths: paths})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close(context.Background())
	sk, pk, _ := pluginbundle.GenerateKeyPair()
	manifest := scopedManifest(pk, "1.0.0")
	sig, err := pluginbundle.SignPackage(sk, manifest, edgeNoopWasm)
	if err != nil {
		t.Fatal(err)
	}
	pkg := packageInstall(pk, "1.0.0", manifest, sig)

	frozen := make(chan struct{})
	err = reg.InstallFromBytes(context.Background(), pkg, func(p *v2pb.PluginInstallProgress) {
		if p.GetPhase() != v2pb.PluginInstallProgress_PHASE_LOAD {
			return
		}
		go func() { reg.Freeze(); close(frozen) }()
		for reg.changes.TryRLock() { // until Freeze waits
			reg.changes.RUnlock()
		}
		select {
		case <-frozen:
			t.Error("did not wait for the install")
		default:
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	<-frozen
	if err := os.RemoveAll(paths.InstalledDir()); err != nil {
		t.Fatal(err)
	}
	if err := reg.InstallFromBytes(context.Background(), pkg, nil); !errors.Is(err, ErrFrozen) {
		t.Fatalf("install: %v", err)
	}
	if err := reg.Remove(context.Background(), signedID, false); !errors.Is(err, ErrFrozen) {
		t.Fatalf("remove: %v", err)
	}
	if _, err := os.Stat(paths.InstalledDir()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the folder is back: %v", err)
	}
}
