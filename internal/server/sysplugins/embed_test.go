package sysplugins

import (
	"io/fs"
	"strings"
	"testing"
)

// TestPrebuiltFSContainsExpectedShape asserts the staged tree
// embedded by go:embed has the publisher.pub trust anchor and the
// mandatory system bundles (sys-info, sys-env-linux,
// sys-command-history-linux, sys-home-proof). If this fails the binary either ships
// an empty system-plugins set (operator dropped a binary on a fresh
// box → no plugins → broken UI) or scripts/stage_system_plugins
// produced a malformed tree.
func TestPrebuiltFSContainsExpectedShape(t *testing.T) {
	fsys := PrebuiltFS()

	pub, err := fs.ReadFile(fsys, "publisher.pub")
	if err != nil {
		t.Fatalf("publisher.pub: %v", err)
	}
	if !strings.Contains(string(pub), "untrusted comment:") {
		t.Errorf("publisher.pub missing minisign comment header")
	}

	// These are the mandatory plugins per
	// internal/api/plugin_sync.go:mandatorySystemPlugins. Their
	// absence is a release blocker. The staging helper keeps only
	// the current version, so read it from the tree rather than
	// pinning it here.
	for _, tc := range []struct {
		id   string
		wasm string
	}{
		{"com.platypus.sys-info", "sys_info_plugin.wasm"},
		{"com.platypus.sys-env-linux", "sys_env_linux.wasm"},
		{"com.platypus.sys-command-history-linux", "sys_command_history_linux.wasm"},
		{"com.platypus.sys-home-proof", "sys_home_proof.wasm"},
	} {
		versions, err := fs.ReadDir(fsys, tc.id)
		if err != nil {
			t.Fatalf("read %s dir: %v", tc.id, err)
		}
		if len(versions) != 1 || !versions[0].IsDir() {
			t.Fatalf("%s should have exactly one staged version, got %d entries", tc.id, len(versions))
		}
		version := versions[0].Name()
		manifestPath := tc.id + "/" + version + "/plugin.yaml"
		manifest, err := fs.ReadFile(fsys, manifestPath)
		if err != nil {
			t.Fatalf("read %s: %v", manifestPath, err)
		}
		if !strings.Contains(string(manifest), "id: "+tc.id) {
			t.Errorf("manifest missing expected id %s: %s", tc.id, manifest)
		}

		// The wasm + sig must be present too, otherwise reconcile
		// would hand the agent a manifest with no payload.
		wasmPath := tc.id + "/" + version + "/" + tc.wasm
		wasm, err := fs.ReadFile(fsys, wasmPath)
		if err != nil {
			t.Fatalf("read %s: %v", wasmPath, err)
		}
		if len(wasm) < 1024 {
			t.Errorf("%s wasm suspiciously small: %d bytes", tc.id, len(wasm))
		}
		if _, err := fs.ReadFile(fsys, wasmPath+".minisig"); err != nil {
			t.Fatalf("read %s sig: %v", wasmPath, err)
		}
	}
}

// TestResolvePrefersDiskWhenPopulated asserts the resolver picks the
// operator's disk override when publisher.pub is present at the
// expected path. We don't stage a full bundle — Resolve only probes
// for the trust-anchor file.
func TestResolvePrefersDiskWhenPopulated(t *testing.T) {
	dir := t.TempDir()
	// Empty mkdir doesn't count — Resolve falls back to embed.
	if got := Resolve(dir); got == nil {
		t.Fatal("Resolve returned nil")
	}
	// Now seed publisher.pub. Resolve should switch to the disk fs.
	{
		// Need to avoid filepath here for windows? The resolver
		// uses filepath.Join internally, this test is unix-shaped
		// but t.TempDir produces os-native paths and filepath
		// handles them.
		if err := writeFile(dir+"/system-plugins/publisher.pub", "stub"); err != nil {
			t.Fatalf("seed publisher.pub: %v", err)
		}
	}
	got := Resolve(dir)
	if got == nil {
		t.Fatal("Resolve returned nil with populated dir")
	}
	pub, err := fs.ReadFile(got, "publisher.pub")
	if err != nil {
		t.Fatalf("ReadFile from disk override: %v", err)
	}
	if string(pub) != "stub" {
		t.Errorf("disk override not honoured; got %q", pub)
	}
}
