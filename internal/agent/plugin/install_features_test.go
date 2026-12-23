package plugin

import (
	"context"
	"testing"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// installWithFeatures installs a noop plugin whose manifest lists
// requires_features, and returns the PHASE_FAILED frame (nil if none)
// and the install error.
func installWithFeatures(t *testing.T, id string, features ...string) (*v2pb.PluginInstallProgress, error) {
	t.Helper()
	sk, pk, _ := pluginbundle.GenerateKeyPair()
	manifest := installManifestFor(id, "1.2.3", pluginbundle.HumanKeyID(pk))
	if len(features) > 0 {
		manifest += "requires_features:\n"
		for _, f := range features {
			manifest += "  - " + f + "\n"
		}
	}
	sig, _ := pluginbundle.SignPackage(sk, []byte(manifest), edgeNoopWasm)
	reg, err := New(Options{Paths: NewPaths(t.TempDir())})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	t.Cleanup(func() { reg.Close(context.Background()) })

	var failed *v2pb.PluginInstallProgress
	err = reg.InstallFromBytes(context.Background(), InstallParams{
		PluginID:        id,
		Version:         "1.2.3",
		PublisherPubkey: []byte(pluginbundle.EncodePublicKey(pk, "")),
		Manifest:        []byte(manifest),
		Wasm:            edgeNoopWasm,
		Signature:       sig,
	}, func(p *v2pb.PluginInstallProgress) {
		if p.GetPhase() == v2pb.PluginInstallProgress_PHASE_FAILED {
			failed = p
		}
	})
	if err == nil && !reg.HasInstalledVersion(id, "1.2.3") {
		t.Fatalf("install of %s returned nil but plugin is not registered", id)
	}
	return failed, err
}

// The agent refuses a plugin whose manifest requires a feature it does
// not implement, even when the server's gate was bypassed (#411).
func TestInstall_RefusesMissingRequiredFeature(t *testing.T) {
	failed, err := installWithFeatures(t, "com.example.future",
		plugincompat.FeatureContinuation, "teleport")
	if err == nil {
		t.Fatal("install succeeded; want needs_agent_upgrade")
	}
	if failed == nil {
		t.Fatal("no PHASE_FAILED frame emitted")
	}
	if failed.GetErrorCode() != "needs_agent_upgrade" {
		t.Errorf("error code = %q, want needs_agent_upgrade", failed.GetErrorCode())
	}
	want := "com.example.future@1.2.3: needs agent upgrade: missing feature teleport"
	if failed.GetErrorMessage() != want {
		t.Errorf("error message = %q, want %q", failed.GetErrorMessage(), want)
	}
}

// Every feature this agent advertises is accepted.
func TestInstall_AcceptsSupportedRequiredFeatures(t *testing.T) {
	failed, err := installWithFeatures(t, "com.example.current", SupportedFeatures()...)
	if err != nil {
		t.Fatalf("install: %v (frame %+v)", err, failed)
	}
}
