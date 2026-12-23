package plugin_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/agent/plugin/bridge"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const shortIdle = 100 * time.Millisecond

func waitUnloaded(t *testing.T, reg *plugin.Registry) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		st, _ := poolOf(reg, filesReadID)
		if st.Instances == 0 && !reg.CompiledForTest(filesReadID) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the plugin was not unloaded: %+v", st)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// Installing checks the plugin and does not leave it loaded; it loads
// on the first call and unloads after the last.
func TestIdle_InstallCallUnloadCall(t *testing.T) {
	reg := installSysFilesRead(t)
	if st, _ := poolOf(reg, filesReadID); st.Instances != 0 || reg.CompiledForTest(filesReadID) {
		t.Errorf("loaded after the installation: %+v", st)
	}
	reg.SetIdleUnloadForTest(filesReadID, shortIdle)
	for range 3 {
		statOK(t, reg, t.TempDir(), 20*time.Second)
		if !reg.CompiledForTest(filesReadID) {
			t.Error("unloaded right after a call")
		}
		waitUnloaded(t, reg)
	}
}

// A stream that lasts longer than the limit is not cut off, though
// other calls came and went.
func TestIdle_StreamOutlivesTheLimit(t *testing.T) {
	reg := installSysFilesRead(t)
	reg.SetIdleUnloadForTest(filesReadID, shortIdle)
	drain := stallFileRead(t, reg)
	statOK(t, reg, t.TempDir(), 20*time.Second)
	time.Sleep(5 * shortIdle)
	if st, _ := poolOf(reg, filesReadID); st.InUse != 1 {
		t.Fatalf("pool = %+v; want the stream", st)
	}
	if err := drain(); err != nil {
		t.Fatalf("stream: %v", err)
	}
	waitUnloaded(t, reg)
}

// Real calls that begin while the plugin is unloaded, over and over.
func TestIdle_CallsRaceWithUnload(t *testing.T) {
	reg := installSysFilesRead(t)
	reg.SetIdleUnloadForTest(filesReadID, time.Millisecond)
	dir := t.TempDir()
	var wg sync.WaitGroup
	for n := range 4 {
		wg.Go(func() {
			for i := range 12 {
				resp := bridge.Stat(reg)(context.Background(), &v2pb.StatRequest{Path: dir})
				if resp.GetError() != "" {
					t.Errorf("stat: %s", resp.GetError())
				}
				time.Sleep(time.Duration((n+i)%4) * time.Millisecond)
			}
		})
	}
	wg.Wait()
	waitUnloaded(t, reg)
}

// Disable, enable, upgrade and uninstall work on an unloaded plugin.
func TestIdle_LifecycleWhileUnloaded(t *testing.T) {
	reg := installSysFilesRead(t)
	reg.SetIdleUnloadForTest(filesReadID, shortIdle)
	statOK(t, reg, t.TempDir(), 20*time.Second)
	waitUnloaded(t, reg)

	if err := reg.SetEnabled(filesReadID, false); err != nil {
		t.Fatal(err)
	}
	resp := bridge.Stat(reg)(context.Background(), &v2pb.StatRequest{Path: "/"})
	if !strings.Contains(resp.GetError(), "plugin_disabled") || reg.CompiledForTest(filesReadID) {
		t.Errorf("disabled: error = %q, loaded = %v", resp.GetError(), reg.CompiledForTest(filesReadID))
	}
	if err := reg.SetEnabled(filesReadID, true); err != nil {
		t.Fatal(err)
	}
	statOK(t, reg, t.TempDir(), 20*time.Second)
	waitUnloaded(t, reg)

	upgradeSysFilesRead(t, reg, "99.0.0")
	if v, _ := reg.LoadedVersion(filesReadID); v != "99.0.0" {
		t.Errorf("version after the upgrade = %s", v)
	}
	statOK(t, reg, t.TempDir(), 20*time.Second)
	waitUnloaded(t, reg)

	if err := reg.Remove(context.Background(), filesReadID, false); err != nil {
		t.Fatal(err)
	}
	resp = bridge.Stat(reg)(context.Background(), &v2pb.StatRequest{Path: "/"})
	if !strings.Contains(resp.GetError(), "plugin_not_installed") {
		t.Errorf("after uninstall: %q", resp.GetError())
	}
}

// upgradeSysFilesRead installs the same build as another version, signed
// with a new key as installSysFilesRead does.
func upgradeSysFilesRead(t *testing.T, reg *plugin.Registry, version string) {
	t.Helper()
	old := stagedVersion(t, filesReadID)
	wasm := stagedWasmBytes(t, filesReadID, old, "sys_files_read.wasm")
	sk, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	manifest := rewriteManifestKeyID(string(stagedManifestBytes(t, filesReadID, old)), pluginbundle.HumanKeyID(pk))
	manifest = strings.Replace(manifest, "\nversion: "+old, "\nversion: "+version, 1)
	sig, err := pluginbundle.SignPackage(sk, []byte(manifest), wasm)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.InstallFromBytes(context.Background(), plugin.InstallParams{
		PluginID: filesReadID, Version: version, PublisherPubkey: []byte(pluginbundle.EncodePublicKey(pk, "")),
		Manifest: []byte(manifest), Wasm: wasm, Signature: sig,
		Actor: "test", GrantedCapabilities: []pluginbundle.CapabilityID{"fs.read"},
	}, nil); err != nil {
		t.Fatal(err)
	}
}
