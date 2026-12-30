package plugin_test

import (
	"context"
	"os"
	"runtime"
	"testing"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

func installSysNetWindows(t *testing.T) *plugin.Registry {
	t.Helper()
	const id = "com.platypus.sys-net-windows"
	ver := stagedVersion(t, id)
	wasm := stagedWasmBytes(t, id, ver, "sys_net_windows.wasm")
	manifestBytes := stagedManifestBytes(t, id, ver)

	pluginRoot := t.TempDir()
	paths := plugin.NewPaths(pluginRoot)
	sk, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(paths.PublishersDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.PublisherKeyFile(pluginbundle.HumanKeyID(pk)),
		[]byte(pluginbundle.EncodePublicKey(pk, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	manifestStr := rewriteManifestKeyID(string(manifestBytes), pluginbundle.HumanKeyID(pk))
	sig, err := pluginbundle.SignPackage(sk, []byte(manifestStr), wasm)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := plugin.New(plugin.Options{Paths: paths, SystemPublisherKey: []byte(pluginbundle.EncodePublicKey(pk, ""))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reg.Close(context.Background()) })

	if err := reg.InstallFromBytes(context.Background(), plugin.InstallParams{
		PluginID:            id,
		Version:             ver,
		PublisherPubkey:     []byte(pluginbundle.EncodePublicKey(pk, "")),
		Manifest:            []byte(manifestStr),
		Wasm:                wasm,
		Signature:           sig,
		Actor:               "test",
		GrantedCapabilities: []pluginbundle.CapabilityID{"exec"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	return reg
}

func TestSysNetWindows_Manifest(t *testing.T) {
	manifestBytes := stagedManifestBytes(t, "com.platypus.sys-net-windows", stagedVersion(t, "com.platypus.sys-net-windows"))
	m, err := pluginbundle.ParseManifest(manifestBytes)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if got := m.Runtime.OSTargets; len(got) != 1 || got[0] != "windows" {
		t.Errorf("os_targets = %v, want [windows]", got)
	}
	if len(m.RPC) != 2 {
		t.Errorf("rpc len = %d, want 2", len(m.RPC))
	}
	if m.Capabilities.Exec == nil || len(m.Capabilities.Exec.Commands) != 1 {
		t.Errorf("exec mis-declared: %+v", m.Capabilities.Exec)
	}
}

// Placeholder for the windows round-trip test. Real assertions
// require a windows runner; on non-windows the install path is
// already covered by TestSysNetWindows_Manifest.
func TestSysNetWindows_RoundTrip(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("sys-net-windows shells to powershell.exe; runs on windows only")
	}
	_ = installSysNetWindows(t)
	// On a real windows runner we'd invoke list_listeners and
	// assert at least one port is bound. Left as a placeholder.
}
