package plugin

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

func TestPluginHomeDirUsesEnvironmentHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	got, err := pluginHomeDir()
	if err != nil {
		t.Fatalf("pluginHomeDir: %v", err)
	}
	if got != filepath.Clean(home) {
		t.Fatalf("pluginHomeDir = %q; want %q", got, home)
	}
}

func TestHostHomeDirAdvertised(t *testing.T) {
	for _, n := range HostFunctionNames() {
		if n == "host_home_dir" {
			return
		}
	}
	t.Fatal("host_home_dir is not registered")
}

func TestCheckFSWritePath_HomeRelativeResolvesSymlinkedHome(t *testing.T) {
	base := t.TempDir()
	realHome := filepath.Join(base, "real-home")
	if err := os.MkdirAll(realHome, 0o700); err != nil {
		t.Fatal(err)
	}
	linkHome := filepath.Join(base, "home-link")
	if err := os.Symlink(realHome, linkHome); err != nil {
		t.Skipf("symlink unsupported on this platform: %v", err)
	}
	t.Setenv("HOME", linkHome)
	t.Setenv("USERPROFILE", linkHome)

	pctx := &pluginCtx{manifest: &pluginbundle.Manifest{
		Capabilities: pluginbundle.ManifestCapabilities{FSWrite: &pluginbundle.CapFSWriteSpec{Paths: []string{"~/.platypus"}}},
	}}

	// .platypus does not exist yet; both the home symlink and the
	// missing allowed directory must still resolve to the same tree.
	proof := filepath.Join(linkHome, ".platypus", "proof.json")
	got, err := pctx.checkFSWritePath(proof)
	if err != nil {
		t.Fatalf("checkFSWritePath: %v", err)
	}
	wantPrefix := filepath.Join(mustEval(t, realHome), ".platypus")
	if !pathHasPrefix(got, wantPrefix) {
		t.Fatalf("resolved %q; want under %q", got, wantPrefix)
	}
	// Plain absolute allowlist entries also resolve when missing below
	// a symlinked home.
	pctxAbs := &pluginCtx{manifest: &pluginbundle.Manifest{
		Capabilities: pluginbundle.ManifestCapabilities{FSWrite: &pluginbundle.CapFSWriteSpec{Paths: []string{filepath.Join(linkHome, ".platypus")}}},
	}}
	if _, err := pctxAbs.checkFSWritePath(proof); err != nil {
		t.Fatalf("absolute allowed path under symlinked home: %v", err)
	}

	// Writing inside the allowed directory is fine once it exists.
	if err := os.MkdirAll(filepath.Join(realHome, ".platypus"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := pctx.checkFSWritePath(proof); err != nil {
		t.Fatalf("existing allowed dir: %v", err)
	}

	// proof.json symlinked outside: must be refused rather than
	// overwriting the symlink target.
	other := t.TempDir()
	outside := filepath.Join(other, "victim.json")
	if err := os.WriteFile(outside, []byte("safe"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(realHome, ".platypus", "proof.json")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if _, err := pctx.checkFSWritePath(proof); err == nil {
		t.Fatal("checkFSWritePath allowed writing through a symlink escaping the allowlist")
	}

	// .platypus itself symlinked outside: refused too.
	base2 := t.TempDir()
	home2 := filepath.Join(base2, "home")
	if err := os.MkdirAll(home2, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, filepath.Join(home2, ".platypus")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	t.Setenv("HOME", home2)
	t.Setenv("USERPROFILE", home2)
	if _, err := pctx.checkFSWritePath(filepath.Join(home2, ".platypus", "proof.json")); err == nil {
		t.Fatal("checkFSWritePath followed a symlinked allowed directory outside home")
	}
}
