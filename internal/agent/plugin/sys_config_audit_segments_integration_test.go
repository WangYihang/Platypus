package plugin_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/agent/plugin/bridge"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/resumable"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// sourceSysConfigAudit installs the sys-config-audit built from
// examples/plugins/system/sys-config-audit (3.1.0+: segmented audits,
// coverage), skipping when that build is absent. The manifest's
// fs.read grant is narrowed to root, so the audit sees only the test
// fixture: no host evidence (/etc, /proc) and no clock, which makes
// the entry budget the only one and the run deterministic.
func sourceSysConfigAudit(t *testing.T, root, configJSON string) (*plugin.Registry, plugin.Paths) {
	t.Helper()
	return sourceSysConfigAuditGrant(t, []string{root}, configJSON)
}

// sourceSysConfigAuditGrant is sourceSysConfigAudit with the fs.read
// grant narrowed to the given paths.
func sourceSysConfigAuditGrant(t *testing.T, grantPaths []string, configJSON string) (*plugin.Registry, plugin.Paths) {
	t.Helper()
	src := filepath.Join("..", "..", "..", "examples", "plugins", "system", "sys-config-audit")
	wasm, err := os.ReadFile(filepath.Join(src, "target", "wasm32-unknown-unknown", "release", "sys_config_audit.wasm"))
	if err != nil {
		t.Skipf("sys_config_audit.wasm not built (%v) — run `cargo build --release --target wasm32-unknown-unknown` in %s", err, src)
	}
	manifest, err := os.ReadFile(filepath.Join(src, "plugin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^version:\s*(\S+)`).FindSubmatch(manifest)
	if m == nil {
		t.Fatal("no version in plugin.yaml")
	}
	version := string(m[1])
	grant := regexp.MustCompile(`(?s)fs\.read:\n    paths:\n(      - [^\n]+\n)+`)
	if !grant.Match(manifest) {
		t.Fatal("fs.read block not found in plugin.yaml")
	}
	block := "fs.read:\n    paths:\n"
	for _, p := range grantPaths {
		block += "      - " + p + "\n"
	}
	manifest = grant.ReplaceAll(manifest, []byte(block))

	paths := plugin.NewPaths(t.TempDir())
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
	signed := []byte(rewriteManifestKeyID(string(manifest), pluginbundle.HumanKeyID(pk)))
	sig, err := pluginbundle.SignPackage(sk, signed, wasm)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := plugin.New(plugin.Options{Paths: paths})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reg.Close(context.Background()) })
	if err := reg.InstallFromBytes(context.Background(), plugin.InstallParams{
		PluginID:            "com.platypus.sys-config-audit",
		Version:             version,
		PublisherPubkey:     []byte(pluginbundle.EncodePublicKey(pk, "")),
		Manifest:            signed,
		Wasm:                wasm,
		Signature:           sig,
		Actor:               "test",
		GrantedCapabilities: []pluginbundle.CapabilityID{"fs.read", "kv"},
		ConfigJSON:          []byte(configJSON),
		ConfigSchemaVersion: 1,
	}, nil); err != nil {
		t.Fatal(err)
	}
	return reg, paths
}

// seedAppTree builds root/apps with 30 sites of 150 files each (well
// over the 1,000-entry minimum segment budget), a .env holding an AWS
// key deep in one site, excluded and .git trees that must not be
// walked, and a compose file whose bind mount (root/mounted, outside
// the configured root) becomes a derived app dir.
func seedAppTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	apps := filepath.Join(root, "apps")
	for i := 0; i < 30; i++ {
		site := filepath.Join(apps, fmt.Sprintf("site%02d", i))
		for j := 0; j < 150; j++ {
			mustWrite(t, filepath.Join(site, "public", fmt.Sprintf("asset%03d.js", j)), nil)
		}
		mustWrite(t, filepath.Join(site, ".env"), []byte("APP_ENV=prod\n"))
	}
	mustWrite(t, filepath.Join(apps, "site07", "config", "prod", ".env"),
		[]byte("AWS_ACCESS_KEY_ID=AKIAIOSFODNN7EXAMPLE\n"))
	mustWrite(t, filepath.Join(apps, "site03", "node_modules", "pkg", ".env"), []byte("SHOULD_NOT_BE_READ=1\n"))
	mustWrite(t, filepath.Join(apps, "checkout", ".git", "HEAD"), []byte("ref: refs/heads/main\n"))
	mustWrite(t, filepath.Join(apps, "checkout", "deep", ".env"), []byte("SHOULD_NOT_BE_READ=1\n"))
	mustWrite(t, filepath.Join(apps, "stack", "docker-compose.yml"),
		[]byte("services:\n  web:\n    volumes:\n      - "+filepath.Join(root, "mounted")+":/srv\n"))
	mustWrite(t, filepath.Join(root, "mounted", "settings.py"), []byte("SECRET_KEY = 'x'\n"))
	return root
}

func auditorByID(resp *v2pb.ConfigAuditResponse, id string) *v2pb.AuditorResult {
	for _, a := range resp.GetAuditors() {
		if a.GetId() == id {
			return a
		}
	}
	return nil
}

// A resumable config audit runs in several segments, driven the way
// the server's runner drives it (continuation on every segment, the
// returned token fed back), and ends with full coverage and the
// cumulative result. A one-shot audit of the same tree stops at the
// budget and reports truncation instead of a continuation.
func TestConfigAudit_SourcePluginMultiSegment(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only fixture")
	}
	root := seedAppTree(t)
	// The fixture lives under the temp dir, and /tmp is a default
	// exclude, so replace the defaults with the two names it needs.
	cfg := fmt.Sprintf(`{"webapp":{"extra_roots":[%q],"broad_walk":false,"exclude_mode":"replace","exclude":["node_modules",".git"]},"segment":{"max_entries":1000}}`,
		filepath.Join(root, "apps"))
	reg, paths := sourceSysConfigAudit(t, root, cfg)
	audit := bridge.ConfigAudit(reg)
	ctx := context.Background()

	// One-shot: no continuation object.
	one := audit(ctx, &v2pb.ConfigAuditRequest{AuditorIds: []string{"webapp.config"}})
	if one.GetError() != "" {
		t.Fatalf("one-shot error: %s", one.GetError())
	}
	if one.GetContinuation() != nil {
		t.Fatalf("one-shot audit returned a continuation: %v", one.GetContinuation())
	}
	if a := auditorByID(one, "webapp.config"); a.GetStatus() != "truncated" || a.GetCoverage().GetComplete() {
		t.Fatalf("one-shot over budget: status %q complete %v, want truncated; coverage %v", a.GetStatus(), a.GetCoverage().GetComplete(), a.GetCoverage())
	}

	// Segmented, through the server's typed adapter.
	stored := []byte(`{"auditor_ids":["webapp.config"]}`)
	adapter := resumable.ConfigAuditAdapter{}
	token := ""
	var last *v2pb.ConfigAuditResponse
	segments := 0
	prevDirs := uint32(0)
	for segments < 200 {
		segments++
		rpc, err := adapter.BuildRequest(stored, token)
		if err != nil {
			t.Fatal(err)
		}
		last = audit(ctx, rpc.GetConfigAudit())
		res, err := adapter.ParseResponse(&v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ConfigAudit{ConfigAudit: last}})
		if err != nil {
			t.Fatalf("segment %d: %v", segments, err)
		}
		cov := auditorByID(last, "webapp.config").GetCoverage()
		if cov.GetSegments() != uint32(segments) {
			t.Fatalf("segment %d reports segments=%d", segments, cov.GetSegments())
		}
		if cov.GetDirsScanned() < prevDirs {
			t.Fatalf("segment %d: dirs_scanned went back from %d to %d (result must be cumulative)", segments, prevDirs, cov.GetDirsScanned())
		}
		prevDirs = cov.GetDirsScanned()
		if !res.Continuation.More() {
			break
		}
		if p := res.Continuation.Progress; p == nil || p.Total == 0 || p.Done > p.Total {
			t.Fatalf("segment %d: bad progress %+v", segments, p)
		}
		if a := auditorByID(last, "webapp.config"); a.GetStatus() != "truncated" {
			t.Fatalf("segment %d: in-progress status %q, want truncated", segments, a.GetStatus())
		}
		token = res.Continuation.Token
	}
	t.Logf("resumable audit finished in %d segments", segments)
	if segments < 3 {
		t.Fatalf("audit took %d segments, want several", segments)
	}
	a := auditorByID(last, "webapp.config")
	cov := a.GetCoverage()
	if a.GetStatus() != "ok" || !cov.GetComplete() {
		t.Fatalf("final status %q complete=%v notes=%v", a.GetStatus(), cov.GetComplete(), cov.GetNotes())
	}
	// 30 site .env + site07 config/prod/.env + mounted/settings.py.
	if cov.GetFilesScanned() != 32 {
		t.Fatalf("files_scanned = %d, want 32 (notes %v)", cov.GetFilesScanned(), cov.GetNotes())
	}
	if cov.GetDerivedDirsFound() != 1 || cov.GetDerivedDirsScanned() != 1 {
		t.Fatalf("derived found/scanned = %d/%d, want 1/1", cov.GetDerivedDirsFound(), cov.GetDerivedDirsScanned())
	}
	if cov.GetDirsExcluded() < 2 || cov.GetDirsGitStopped() != 1 {
		t.Fatalf("excluded=%d git_stopped=%d", cov.GetDirsExcluded(), cov.GetDirsGitStopped())
	}
	if cov.GetRootsScanned() != cov.GetRootsTotal() || cov.GetRootsTotal() != 2 {
		t.Fatalf("roots %d/%d, want 2/2", cov.GetRootsScanned(), cov.GetRootsTotal())
	}
	var aws bool
	for _, l := range last.GetLeaks() {
		if strings.Contains(l.GetLocation(), "SHOULD_NOT") || strings.Contains(l.GetLocation(), "node_modules") || strings.Contains(l.GetLocation(), "checkout/deep") {
			t.Fatalf("excluded file scanned: %s", l.GetLocation())
		}
		if strings.HasPrefix(l.GetLocation(), filepath.Join(root, "apps", "site07", "config", "prod", ".env")) && strings.Contains(l.GetMatch(), "****") {
			aws = true
		}
	}
	if !aws {
		t.Fatalf("AWS key leak not in the cumulative result: %v", last.GetLeaks())
	}

	// Resume state stays in two fixed slots plus the round counter.
	kvDir := filepath.Join(paths.StateDir("com.platypus.sys-config-audit"), "kv")
	if entries, err := os.ReadDir(kvDir); err == nil {
		for _, e := range entries {
			if !strings.HasPrefix(e.Name(), "cfgaudit.a.") && !strings.HasPrefix(e.Name(), "cfgaudit.b.") && e.Name() != "cfgaudit.round" {
				t.Fatalf("unexpected kv key %q", e.Name())
			}
		}
	}
}
