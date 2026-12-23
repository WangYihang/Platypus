package sysplugins

import (
	"errors"
	"io/fs"
	"path"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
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

// resolvedPub returns publisher.pub as Resolve(dir, allow) serves it.
func resolvedPub(t *testing.T, dir string, allow bool) (string, error) {
	t.Helper()
	got, err := Resolve(dir, allow)
	if err != nil {
		return "", err
	}
	pub, err := fs.ReadFile(got, "publisher.pub")
	if err != nil {
		t.Fatalf("ReadFile publisher.pub: %v", err)
	}
	return string(pub), nil
}

// TestResolvePrefersDiskWhenPopulated asserts the resolver picks the
// operator's disk override when publisher.pub is present and holds
// the built-in key. We don't stage a full bundle — Resolve only probes
// the trust-anchor file.
func TestResolvePrefersDiskWhenPopulated(t *testing.T) {
	dir := t.TempDir()
	embedded, err := fs.ReadFile(PrebuiltFS(), "publisher.pub")
	if err != nil {
		t.Fatal(err)
	}
	// Empty mkdir doesn't count — Resolve falls back to embed.
	if pub, err := resolvedPub(t, dir, false); err != nil || pub != string(embedded) {
		t.Fatalf("empty override: pub=%q err=%v, want embedded", pub, err)
	}
	// Same key, different comment: the override is used.
	lines := strings.SplitN(string(embedded), "\n", 2)
	override := "untrusted comment: vendored copy\n" + lines[1]
	if err := writeFile(dir+"/system-plugins/publisher.pub", override); err != nil {
		t.Fatalf("seed publisher.pub: %v", err)
	}
	if pub, err := resolvedPub(t, dir, false); err != nil || pub != override {
		t.Errorf("same-key override not honoured; pub=%q err=%v", pub, err)
	}
}

// An override with a different (or unreadable) publisher key must not
// silently replace the built-in trust anchor: refused unless the
// operator opted in.
func TestResolveRefusesCustomKeyWithoutFlag(t *testing.T) {
	const otherKey = "untrusted comment: someone else\nRWQf6LRCGA9i59SLOFxz6NxvASXDJeRtuZykwQepbDEGt87ig1BNpWaE\n"
	for name, content := range map[string]string{"other key": otherKey, "unreadable": "stub"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := writeFile(dir+"/system-plugins/publisher.pub", content); err != nil {
				t.Fatal(err)
			}
			if _, err := resolvedPub(t, dir, false); !errors.Is(err, ErrCustomPublisherKey) {
				t.Fatalf("Resolve without flag: err=%v, want ErrCustomPublisherKey", err)
			}
			pub, err := resolvedPub(t, dir, true)
			if err != nil || pub != content {
				t.Fatalf("Resolve with flag: pub=%q err=%v, want the override", pub, err)
			}
		})
	}
}

// Every plugin that ships is signed together with its plugin.yaml, by
// the system key; the server leaves out any other (#568).
func TestPrebuiltPackagesVerify(t *testing.T) {
	fsys := PrebuiltFS()
	pub, err := fs.ReadFile(fsys, "publisher.pub")
	if err != nil {
		t.Fatal(err)
	}
	pk, _, err := pluginbundle.LoadPublicKeyFromBytes(pub)
	if err != nil {
		t.Fatal(err)
	}
	manifests, err := fs.Glob(fsys, "*/*/plugin.yaml")
	if err != nil || len(manifests) == 0 {
		t.Fatalf("no plugins: %v", err)
	}
	for _, file := range manifests {
		dir := path.Dir(file)
		raw, err := fs.ReadFile(fsys, file)
		if err != nil {
			t.Fatal(err)
		}
		m, err := pluginbundle.ParseManifest(raw)
		if err != nil {
			t.Errorf("%s: %v", dir, err)
			continue
		}
		wasm, err := fs.ReadFile(fsys, path.Join(dir, m.Runtime.Entry))
		if err != nil {
			t.Fatal(err)
		}
		sig, err := fs.ReadFile(fsys, path.Join(dir, m.Signature.SigFile))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pluginbundle.VerifyPackage(pk, raw, wasm, sig); err != nil {
			t.Errorf("%s: %v (run `task plugins:stage`)", dir, err)
		}
	}
}
