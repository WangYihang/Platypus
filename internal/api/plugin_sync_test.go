package api

import (
	"context"
	"errors"
	"io"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/agent/lookonly"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/plugincompat/wasmtest"
	"github.com/WangYihang/Platypus/internal/server/sysplugins"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// fakeSession captures every Open call and lets the test script the
// agent-side responses for each. Avoids standing up yamux + WS.
type fakeSession struct {
	// installedVersions is the {id: version} map returned for the
	// first PluginMgmt:list. Empty version means "not installed".
	installedVersions map[string]string
	// publisherKeys is the {id: publisher key id} of installed plugins.
	publisherKeys map[string]string
	// scopes and granted are the declared scopes and grant of
	// installed plugins.
	scopes  map[string][]*v2pb.PluginCapabilityScope
	granted map[string][]string
	// off: the installed plugins are switched off.
	off bool
	// installScript maps "plugin_id" → terminal phase to emit on the
	// install stream. Missing entries default to PHASE_INSTALLED.
	installScript map[string]v2pb.PluginInstallProgress_Phase
	// closesAfter: the link ends when so many streams were opened.
	closesAfter int
	// onInstall, when set, is called before an install is served.
	onInstall func(pluginID string)
	// calls records every Open invocation in order so tests can assert
	// the exact agent-side conversation.
	calls []openCall
}

// specsOf is a tiny test helper that wraps each plugin id into a
// minimal PluginSpec (empty caps, empty config, schema_version=0).
// Tests that exercise the rich-shape path (config_overrides /
// granted_capabilities / schema_version) construct PluginSpec
// literals directly.
func specsOf(ids ...string) []storage.PluginSpec {
	out := make([]storage.PluginSpec, 0, len(ids))
	for _, id := range ids {
		out = append(out, storage.PluginSpec{PluginID: id})
	}
	return out
}

type openCall struct {
	streamType    v2pb.StreamType
	correlationID string
	pluginID      string
	op            string // "list" / "install"
	// What an "install" was sent for the plugin; zero for other calls.
	installConfigJSON    []byte
	installCaps          []string
	installSchemaVersion int32
}

func (f *fakeSession) Closed() bool { return f.closesAfter > 0 && len(f.calls) >= f.closesAfter }

func (f *fakeSession) OpenContext(_ context.Context, t v2pb.StreamType, metadata []byte, correlationID string) (io.ReadWriteCloser, error) {
	var req v2pb.PluginMgmtRequest
	if err := proto.Unmarshal(metadata, &req); err != nil {
		return nil, err
	}
	call := openCall{streamType: t, correlationID: correlationID}
	switch op := req.GetOp().(type) {
	case *v2pb.PluginMgmtRequest_List:
		call.op = "list"
		f.calls = append(f.calls, call)
		return f.serveList(), nil
	case *v2pb.PluginMgmtRequest_Install:
		call.op = "install"
		call.pluginID = op.Install.GetPluginId()
		call.installConfigJSON = op.Install.GetConfigJson()
		call.installCaps = op.Install.GetGrantedCapabilities()
		call.installSchemaVersion = op.Install.GetConfigSchemaVersion()
		f.calls = append(f.calls, call)
		if f.onInstall != nil {
			f.onInstall(call.pluginID)
		}
		return f.serveInstall(op.Install.GetPluginId()), nil
	default:
		return nil, errors.New("fake session: unsupported op")
	}
}

// serveList builds a (server) <-> (test) net.Pipe and writes a list
// response with the configured installed plugin ids. The reconciler
// reads from the server side via the returned ReadWriteCloser.
func (f *fakeSession) serveList() io.ReadWriteCloser {
	a, b := net.Pipe()
	infos := make([]*v2pb.PluginInfo, 0, len(f.installedVersions))
	for id, ver := range f.installedVersions {
		infos = append(infos, &v2pb.PluginInfo{
			Id: id, Version: ver, Enabled: !f.off, PublisherKeyId: f.publisherKeys[id],
			DeclaredScopes: f.scopes[id], Capabilities: f.granted[id],
		})
	}
	resp := &v2pb.PluginMgmtResponse{
		Result: &v2pb.PluginMgmtResponse_List{List: &v2pb.PluginListResponse{Plugins: infos}},
	}
	go func() {
		_ = link.WriteFrame(b, resp)
		// Don't close b yet — the reconciler will Close a, which the
		// pipe propagates as EOF on the b side.
	}()
	return a
}

// serveInstall drains the three install chunks the reconciler pushes
// and writes back a single PluginInstallProgress frame with the
// configured terminal phase.
func (f *fakeSession) serveInstall(pluginID string) io.ReadWriteCloser {
	a, b := net.Pipe()
	phase := v2pb.PluginInstallProgress_PHASE_INSTALLED
	if p, ok := f.installScript[pluginID]; ok {
		phase = p
	}
	go func() {
		// Drain the three install chunks the pusher writes
		// (manifest + wasm + sig).
		for range 3 {
			var c v2pb.PluginInstallChunk
			if err := link.ReadFrame(b, &c); err != nil {
				return
			}
		}
		_ = link.WriteFrame(b, &v2pb.PluginInstallProgress{Phase: phase})
	}()
	return a
}

// stageBundle writes a system-plugins/ tree with one plugin. Its wasm and
// signature are random bytes, which the fake agent does not check.
func stageBundle(t *testing.T, root, pluginID, version string, _capabilities []string) {
	t.Helper()
	dir := filepath.Join(root, pluginID, version)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	// Minimal valid manifest: any single rpc + sysinfo capability is
	// enough to satisfy ParseManifest's "at least one rpc or stream"
	// check. Resources are required + bounded.
	manifest := `api_version: 1
id: ` + pluginID + `
name: ` + pluginID + `
version: ` + version + `
author:
  name: test
license: MIT
runtime:
  type: wasm
  entry: plugin.wasm
  abi: extism/1
rpc:
  - name: ping
capabilities:
  sysinfo: true
resources:
  max_memory_mb: 16
  max_invocation_ms: 1000
signature:
  algo: minisign-ed25519
  key_id: ` + bundlePublisher(t).KeyID + `
  sig_file: plugin.wasm.minisig
`
	if err := os.WriteFile(filepath.Join(dir, "plugin.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	// A valid, import-free module: the reconciler parses imports.
	stageWasm(t, root, pluginID, version, wasmtest.Module())
}

// stageBundlePlatformed is the os_targets/arch_targets-aware sibling
// of stageBundle. Used by the OS-filter tests to check the
// reconciler skips plugins whose manifest's runtime.os_targets
// doesn't match the agent's reported runtime.GOOS.
func stageBundlePlatformed(t *testing.T, root, pluginID, version string, osTargets, archTargets []string) {
	t.Helper()
	dir := filepath.Join(root, pluginID, version)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	osLine, archLine := "", ""
	if len(osTargets) > 0 {
		osLine = "  os_targets: [" + joinQuoted(osTargets) + "]\n"
	}
	if len(archTargets) > 0 {
		archLine = "  arch_targets: [" + joinQuoted(archTargets) + "]\n"
	}
	manifest := `api_version: 1
id: ` + pluginID + `
name: ` + pluginID + `
version: ` + version + `
author:
  name: test
license: MIT
runtime:
  type: wasm
  entry: plugin.wasm
  abi: extism/1
` + osLine + archLine + `rpc:
  - name: ping
capabilities:
  sysinfo: true
resources:
  max_memory_mb: 16
  max_invocation_ms: 1000
signature:
  algo: minisign-ed25519
  key_id: ` + bundlePublisher(t).KeyID + `
  sig_file: plugin.wasm.minisig
`
	if err := os.WriteFile(filepath.Join(dir, "plugin.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	// A valid, import-free module: the reconciler parses imports.
	stageWasm(t, root, pluginID, version, wasmtest.Module())
}

func joinQuoted(xs []string) string {
	out := ""
	for i, s := range xs {
		if i > 0 {
			out += ", "
		}
		out += `"` + s + `"`
	}
	return out
}

// bundlePublisher signs the system bundles of the tests; the system key
// is not here. A manual install from them needs trust, as from any
// bundle with a key of its own.
var bundlePublisher = func() func(*testing.T) testPublisher {
	var once sync.Once
	var p testPublisher
	return func(t *testing.T) testPublisher {
		once.Do(func() { p = newTestPublisher(t) })
		return p
	}
}()

// stageWasm puts wasm into a staged bundle and signs it with its manifest.
func stageWasm(t *testing.T, root, pluginID, version string, wasm []byte) {
	t.Helper()
	dir := filepath.Join(root, pluginID, version)
	manifest, err := os.ReadFile(filepath.Join(dir, "plugin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"plugin.wasm": wasm, "plugin.wasm.minisig": bundlePublisher(t).sign(t, manifest, wasm)} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// stagePublisherKey writes the key of bundlePublisher at root.
func stagePublisherKey(t *testing.T, root string) {
	t.Helper()
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "publisher.pub"),
		[]byte(bundlePublisher(t).Pubkey), 0o644); err != nil {
		t.Fatalf("write publisher.pub: %v", err)
	}
}

func TestReconcileSystemPlugins_MandatoryCoreOnly(t *testing.T) {
	dataDir := t.TempDir()
	root := filepath.Join(dataDir, "system-plugins")
	stagePublisherKey(t, root)
	stageBundle(t, root, "com.platypus.sys-info", "2.0.0", []string{"sysinfo"})

	sess := &fakeSession{installedVersions: nil}
	if err := reconcileSystemPlugins(context.Background(), sess, "agent-1", nil, "linux", "amd64", os.DirFS(filepath.Join(dataDir, "system-plugins")), nil); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	// Expect: 1 list call + 1 install call for sys-info.
	if len(sess.calls) != 2 {
		t.Fatalf("calls = %d (%+v); want 2", len(sess.calls), sess.calls)
	}
	if sess.calls[0].op != "list" {
		t.Errorf("first call op = %q; want list", sess.calls[0].op)
	}
	if sess.calls[1].op != "install" || sess.calls[1].pluginID != "com.platypus.sys-info" {
		t.Errorf("second call = %+v; want install of sys-info", sess.calls[1])
	}
}

func TestReconcileSystemPlugins_BaselinePicksPlusCore(t *testing.T) {
	dataDir := t.TempDir()
	root := filepath.Join(dataDir, "system-plugins")
	stagePublisherKey(t, root)
	stageBundle(t, root, "com.platypus.sys-info", "2.0.0", []string{"sysinfo"})
	stageBundle(t, root, "com.platypus.sys-files-read", "1.0.0", []string{"fs.read"})
	stageBundle(t, root, "com.platypus.sys-process", "1.0.0", []string{"exec", "process"})

	sess := &fakeSession{installedVersions: nil}
	baseline := specsOf("com.platypus.sys-files-read", "com.platypus.sys-process")
	if err := reconcileSystemPlugins(context.Background(), sess, "agent-1", baseline, "linux", "amd64", os.DirFS(filepath.Join(dataDir, "system-plugins")), nil); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	// list + 3 installs (baseline 2 + mandatory 1).
	if len(sess.calls) != 4 {
		t.Fatalf("calls = %d (%+v); want 4", len(sess.calls), sess.calls)
	}
	want := map[string]bool{
		"com.platypus.sys-files-read": false,
		"com.platypus.sys-process":    false,
		"com.platypus.sys-info":       false,
	}
	for _, c := range sess.calls[1:] {
		if c.op != "install" {
			t.Errorf("unexpected non-install call: %+v", c)
			continue
		}
		if _, ok := want[c.pluginID]; !ok {
			t.Errorf("install of unexpected plugin: %s", c.pluginID)
			continue
		}
		want[c.pluginID] = true
	}
	for id, seen := range want {
		if !seen {
			t.Errorf("missing install for %s", id)
		}
	}
}

func TestReconcileSystemPlugins_AlreadyInstalledIsNoOp(t *testing.T) {
	dataDir := t.TempDir()
	root := filepath.Join(dataDir, "system-plugins")
	stagePublisherKey(t, root)
	stageBundle(t, root, "com.platypus.sys-info", "2.0.0", []string{"sysinfo"})

	sess := &fakeSession{installedVersions: map[string]string{"com.platypus.sys-info": "2.0.0"}}
	if err := reconcileSystemPlugins(context.Background(), sess, "agent-1",
		specsOf("com.platypus.sys-info"), "linux", "amd64", os.DirFS(filepath.Join(dataDir, "system-plugins")), nil); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	// list only; nothing missing.
	if len(sess.calls) != 1 || sess.calls[0].op != "list" {
		t.Fatalf("calls = %+v; want only a list", sess.calls)
	}
}

// A plugin under a built-in id counts as the built-in one only when the
// system key, or the key of the bundle, signed it. An agent that names no
// key is taken at its version.
func TestReconcileSystemPlugins_InstalledByAnotherKey(t *testing.T) {
	const id = "com.platypus.sys-info"
	root := t.TempDir()
	stagePublisherKey(t, root)
	stageBundle(t, root, id, "2.0.0", nil)
	for name, tc := range map[string]struct {
		key      string
		installs int
	}{
		"system key":  {pluginbundle.SystemPublisherKeyID(), 0},
		"bundle key":  {bundlePublisher(t).KeyID, 0},
		"no key":      {"", 0},
		"another key": {"1234567890abcdef", 1},
	} {
		t.Run(name, func(t *testing.T) {
			sess := &fakeSession{installedVersions: map[string]string{id: "2.0.0"}, publisherKeys: map[string]string{id: tc.key}}
			if err := reconcileSystemPlugins(t.Context(), sess, "agent-1", nil, "linux", "amd64", os.DirFS(root), nil); err != nil {
				t.Fatal(err)
			}
			if got := len(sess.calls) - 1; got != tc.installs {
				t.Errorf("installs = %d, want %d: %+v", got, tc.installs, sess.calls)
			}
		})
	}
}

// A plugin that not every host gets is never installed by itself. Where
// somebody installed it, a new version comes by itself, with the permissions
// it was given, unless it asks for more or was switched off.
func TestReconcileSystemPlugins_Chosen(t *testing.T) {
	const id = "com.platypus.sys-databases-linux"
	root := t.TempDir()
	stagePublisherKey(t, root)
	stageBundle(t, root, id, "1.0.1", nil) // asks for sysinfo
	scopes := func(family string) []*v2pb.PluginCapabilityScope {
		return []*v2pb.PluginCapabilityScope{{Family: "log"}, {Family: family}}
	}
	for name, tc := range map[string]struct {
		version  string
		declared []*v2pb.PluginCapabilityScope
		granted  []string
		off      bool
		updated  bool
	}{
		"not installed":          {},
		"the same permissions":   {"1.0.0", scopes("sysinfo"), []string{"sysinfo"}, false, true},
		"with less than it asks": {"1.0.0", scopes("sysinfo"), nil, false, true},
		"switched off":           {"1.0.0", scopes("sysinfo"), []string{"sysinfo"}, true, false},
		"asks for more":          {"1.0.0", scopes("fs.read"), []string{"fs.read"}, false, false},
		"agent before v2.0.0":    {"1.0.0", nil, []string{"sysinfo"}, false, true},
		"the same, granted less": {"1.0.0", nil, nil, false, true},
		"has it already":         {"1.0.1", scopes("sysinfo"), []string{"sysinfo"}, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			sess := &fakeSession{
				installedVersions: map[string]string{}, off: tc.off,
				scopes: map[string][]*v2pb.PluginCapabilityScope{id: tc.declared}, granted: map[string][]string{id: tc.granted},
			}
			if tc.version != "" {
				sess.installedVersions[id] = tc.version
			}
			if err := reconcileSystemPlugins(t.Context(), sess, "agent-1", nil, "linux", "amd64", os.DirFS(root), nil); err != nil {
				t.Fatal(err)
			}
			installs := slices.DeleteFunc(sess.calls, func(c openCall) bool { return c.op != "install" })
			if tc.updated != (len(installs) == 1) || tc.updated && !slices.Equal(installs[0].installCaps, tc.granted) {
				t.Fatalf("installs = %+v, want updated = %v with %v", installs, tc.updated, tc.granted)
			}
		})
	}
}

func TestReconcileSystemPlugins_VersionMismatchTriggersUpgrade(t *testing.T) {
	dataDir := t.TempDir()
	root := filepath.Join(dataDir, "system-plugins")
	stagePublisherKey(t, root)
	// Stage v1.0.1 as the latest; agent claims to have v1.0.0.
	stageBundle(t, root, "com.platypus.sys-info", "1.0.1", []string{"sysinfo"})

	sess := &fakeSession{installedVersions: map[string]string{
		"com.platypus.sys-info": "1.0.0",
	}}
	if err := reconcileSystemPlugins(context.Background(), sess, "agent-1",
		specsOf("com.platypus.sys-info"), "linux", "amd64", os.DirFS(filepath.Join(dataDir, "system-plugins")), nil); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	// list + install (the upgrade).
	if len(sess.calls) != 2 {
		t.Fatalf("calls = %+v; want list + install", sess.calls)
	}
	if sess.calls[1].op != "install" || sess.calls[1].pluginID != "com.platypus.sys-info" {
		t.Errorf("second call = %+v; want install of sys-info", sess.calls[1])
	}
}

func TestReconcileSystemPlugins_MissingFromBundleIsLoggedNotFatal(t *testing.T) {
	dataDir := t.TempDir()
	root := filepath.Join(dataDir, "system-plugins")
	stagePublisherKey(t, root)
	// Stage only sys-info; baseline asks for one we don't have.
	stageBundle(t, root, "com.platypus.sys-info", "2.0.0", []string{"sysinfo"})

	sess := &fakeSession{installedVersions: nil}
	baseline := specsOf("com.platypus.sys-files-read") // not staged
	if err := reconcileSystemPlugins(context.Background(), sess, "agent-1", baseline, "linux", "amd64", os.DirFS(filepath.Join(dataDir, "system-plugins")), nil); err != nil {
		t.Fatalf("reconcile should not error on missing bundle entry: %v", err)
	}
	// list + sys-info install only; missing baseline entry is skipped.
	if len(sess.calls) != 2 {
		t.Fatalf("calls = %+v; want 2 (list + sys-info)", sess.calls)
	}
	if sess.calls[1].pluginID != "com.platypus.sys-info" {
		t.Errorf("unexpected install %+v; want sys-info only", sess.calls[1])
	}
}

// TestReconcileSystemPlugins_PrebuiltEmbed installs the plugins embedded in
// the binary, as a new server does: every mandatory one for the agent's
// system, in the order of their list, whatever was chosen for the host. An agent that does not say what it supports gets nothing, as
// sys-info needs newer host functions.
func TestReconcileSystemPlugins_PrebuiltEmbed(t *testing.T) {
	bundle := sysplugins.PrebuiltFS()
	gate := func(adv *plugincompat.Advertisement) *pluginGate {
		return &pluginGate{support: plugincompat.Resolve(adv), now: time.Now, warnf: t.Logf, reqs: plugincompat.NewCache()}
	}
	sess := &fakeSession{installedVersions: nil}
	if err := reconcileSystemPlugins(context.Background(), sess, "agent-1", specsOf("com.platypus.sys-security"), "linux", "amd64", bundle, gate(currentAdvertisement())); err != nil {
		t.Fatalf("reconcile against PrebuiltFS: %v", err)
	}
	// 1 list + the installs (universal + linux-targeted mandatory entries).
	wantIDs := []string{
		"com.platypus.sys-process",
		"com.platypus.sys-files-read",
		"com.platypus.sys-files-write",
		"com.platypus.sys-info",
		"com.platypus.sys-procs-linux",
		"com.platypus.sys-disk-linux",
		"com.platypus.sys-mounts-linux",
		"com.platypus.sys-users-linux",
		"com.platypus.sys-hardware-linux",
		"com.platypus.sys-home-proof",
		"com.platypus.sys-journald-linux",
		"com.platypus.sys-command-history-linux",
		"com.platypus.sys-systemd-linux",
		"com.platypus.sys-cron-linux",
		"com.platypus.sys-cron-reboot-linux",
		"com.platypus.sys-containers-linux",
		"com.platypus.sys-pkg-linux",
		"com.platypus.sys-pkg-audit-linux",
		"com.platypus.sys-devtools-linux",
		"com.platypus.sys-git-repos-linux",
		"com.platypus.sys-env-linux",
		"com.platypus.sys-security",
		"com.platypus.sys-config-audit",
		"com.platypus.sys-ssh-audit-linux",
		"com.platypus.sys-logins-linux",
		"com.platypus.sys-autostart-linux",
		"com.platypus.sys-credential-files-linux",
		"com.platypus.sys-net-security-linux",
		"com.platypus.sys-net-linux",
		"com.platypus.sys-firewall-linux",
		"com.platypus.sys-file-caps-linux",
	}
	// These may wait for their first signed bundle.
	unsigned := []string{
		"com.platypus.sys-credential-files-linux", "com.platypus.sys-net-security-linux", "com.platypus.sys-pkg-audit-linux",
		"com.platypus.sys-hardware-linux", "com.platypus.sys-devtools-linux", "com.platypus.sys-git-repos-linux",
	}
	cat, err := loadSystemPluginCatalog(bundle)
	if err != nil {
		t.Fatal(err)
	}
	wantIDs = slices.DeleteFunc(wantIDs, func(id string) bool {
		_, bundled := cat.latestByID[id]
		return !bundled && slices.Contains(unsigned, id)
	})
	if len(sess.calls) != 1+len(wantIDs) {
		t.Fatalf("calls = %d (%+v); want list + %d mandatory installs", len(sess.calls), sess.calls, len(wantIDs))
	}
	for i, want := range wantIDs {
		call := sess.calls[i+1]
		if call.op != "install" || call.pluginID != want {
			t.Errorf("install call %d = %+v; want install of %s", i, call, want)
		}
	}

	legacy := &fakeSession{installedVersions: nil}
	if err := reconcileSystemPlugins(context.Background(), legacy, "agent-1", nil, "linux", "amd64", bundle, gate(nil)); err != nil {
		t.Fatalf("reconcile (legacy agent): %v", err)
	}
	if len(legacy.calls) == 0 || legacy.calls[0].op != "list" {
		t.Fatalf("legacy agent calls = %+v; want list first", legacy.calls)
	}
	for _, call := range legacy.calls[1:] {
		// Legacy agents lack the host functions these plugins import.
		if call.pluginID == "com.platypus.sys-info" || call.pluginID == "com.platypus.sys-files-read" {
			t.Errorf("legacy agent should not receive %s", call.pluginID)
		}
	}
}

// Plugins that look at Linux paths only do not go to Windows, neither by
// default nor because the host's list names them.
func TestReconcileSystemPlugins_NotOnWindows(t *testing.T) {
	sess := &fakeSession{}
	gate := &pluginGate{support: plugincompat.Resolve(currentAdvertisement()), now: time.Now, warnf: t.Logf, reqs: plugincompat.NewCache()}
	if err := reconcileSystemPlugins(context.Background(), sess, "agent-1", specsOf(notOnWindows...), "windows", "amd64", sysplugins.PrebuiltFS(), gate); err != nil {
		t.Fatal(err)
	}
	if len(sess.calls) < 10 {
		t.Errorf("only %d calls", len(sess.calls))
	}
	for _, call := range sess.calls {
		if slices.Contains(notOnWindows, call.pluginID) {
			t.Errorf("%s was sent to a Windows host", call.pluginID)
		}
	}
}

// When many hosts are new at once, each gets what people wait for first. The
// rest comes in the same round, later.
func TestReconcileSystemPlugins_FirstWhatPeopleWaitFor(t *testing.T) {
	f, host, reconcile := newRounds(t)
	got, round := reconcile(operations.WithFirstPlugins(t.Context()), &fakeSession{})
	if !slices.Equal(got, []string{"sys-process", "sys-files-read"}) || round.EndedAt != 0 || round.Total != 3 || round.Done != 2 {
		t.Fatalf("first: %v, %+v", got, round)
	}
	got, round = reconcile(t.Context(), &fakeSession{
		installedVersions: map[string]string{"com.platypus.sys-process": "1.0.0", "com.platypus.sys-files-read": "1.0.0"},
	})
	if !slices.Equal(got, []string{"sys-info"}) || round.EndedAt == 0 || round.Total != 3 || round.Done != 3 {
		t.Errorf("then: %v, %+v", got, round)
	}
	if kept, _ := f.DB.HostPreparations().List(t.Context(), host.ID); len(kept) != 1 {
		t.Errorf("%d rounds, want one", len(kept))
	}
}

// newRounds are three plugins and a new host, and what reconciles it.
func newRounds(t *testing.T) (f *agentRouteFixture, host *storage.Host, reconcile func(context.Context, *fakeSession) ([]string, *storage.HostPreparation)) {
	t.Helper()
	root := t.TempDir()
	stagePublisherKey(t, root)
	for _, id := range []string{"sys-process", "sys-files-read", "sys-info"} {
		stageBundle(t, root, "com.platypus."+id, "1.0.0", nil)
	}
	f = newAgentRouteFixture(t, "agent-round")
	host, err := f.DB.Hosts().GetByAgentID(t.Context(), f.AgentID)
	if err != nil {
		t.Fatal(err)
	}
	return f, host, func(ctx context.Context, sess *fakeSession) (installs []string, round *storage.HostPreparation) {
		t.Helper()
		gate := newPluginGate(ctx, f.DB, host.AgentID)
		gate.support, gate.warnf = plugincompat.Resolve(currentAdvertisement()), t.Logf
		gate.prepare = func(plan []operations.PlannedPlugin, have map[string]string) *operations.Preparation {
			return operations.BeginPreparation(ctx, f.DB, host, "link", plan, have)
		}
		if err := reconcileSystemPlugins(ctx, sess, host.AgentID, nil, "linux", "amd64", os.DirFS(root), gate); err != nil {
			t.Fatal(err)
		}
		for _, c := range sess.calls {
			if c.op == "install" {
				installs = append(installs, strings.TrimPrefix(c.pluginID, "com.platypus."))
			}
		}
		round, err := f.DB.HostPreparations().Latest(t.Context(), host.ID)
		if err != nil {
			t.Fatal(err)
		}
		return installs, round
	}
}

// A plugin that failed is tried once more after the others, and a link that
// ends, or a server that stops, leaves the rest to the next one. The round says so.
func TestReconcileSystemPlugins_FailedOrCutOff(t *testing.T) {
	f, host, reconcile := newRounds(t)
	ctx := context.Background()
	recorder := activity.New(f.DB)
	activity.SetRecorder(recorder)
	t.Cleanup(func() { activity.SetRecorder(nil) })

	got, round := reconcile(ctx, &fakeSession{closesAfter: 2}) // the list, and one install
	if !slices.Equal(got, []string{"sys-process"}) || round.EndedAt != 0 || round.Total != 3 {
		t.Fatalf("cut off: %v, %+v", got, round)
	}
	// The server stops while the agent, whose link is up, installs one.
	dr := drain.New()
	work, end := dr.UntilBegin(ctx)
	defer end()
	got, round = reconcile(work, &fakeSession{
		installedVersions: map[string]string{"com.platypus.sys-process": "1.0.0"},
		installScript:     map[string]v2pb.PluginInstallProgress_Phase{"com.platypus.sys-files-read": v2pb.PluginInstallProgress_PHASE_VERIFY_SHA},
		onInstall:         func(string) { dr.Begin() },
	})
	if !slices.Equal(got, []string{"sys-files-read"}) || round.EndedAt != 0 || round.Total != 3 || round.Done != 1 || round.Failed != 0 {
		t.Fatalf("the server stopped: %v, %+v", got, round)
	}
	recorder.Close()
	recorder = activity.New(f.DB)
	activity.SetRecorder(recorder)
	if rows, _, err := f.DB.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{TargetID: host.ID}); err != nil || len(rows) != 0 {
		t.Errorf("the timeline tells of it: %+v, %v", rows, err)
	}
	// Nor does one that began too late touch the round.
	if _, late := reconcile(work, &fakeSession{}); late.Total != 3 || late.EndedAt != 0 {
		t.Errorf("after the stop: %+v", late)
	}
	got, round = reconcile(ctx, &fakeSession{
		installedVersions: map[string]string{"com.platypus.sys-process": "1.0.0"},
		installScript:     map[string]v2pb.PluginInstallProgress_Phase{"com.platypus.sys-files-read": v2pb.PluginInstallProgress_PHASE_FAILED},
	})
	if !slices.Equal(got, []string{"sys-files-read", "sys-info", "sys-files-read"}) {
		t.Errorf("installs %v", got)
	}
	if round.EndedAt == 0 || round.Total != 3 || round.Done != 2 || round.Failed != 1 || round.Plugins[0].Bytes == 0 {
		t.Errorf("round %+v", round)
	}
	if kept, _ := f.DB.HostPreparations().List(ctx, host.ID); len(kept) != 1 {
		t.Errorf("%d rounds, want the one that went on", len(kept))
	}
}

// TestMandatorySystemPlugins_Bundled guards against a typo or a
// missing staged bundle silently degrading the default install set.
func TestMandatorySystemPlugins_Bundled(t *testing.T) {
	cat, err := loadSystemPluginCatalog(sysplugins.PrebuiltFS())
	if err != nil {
		t.Fatalf("loadSystemPluginCatalog: %v", err)
	}
	for _, id := range mandatorySystemPlugins {
		if _, ok := cat.latestByID[id]; ok {
			continue
		}
		// Bundles are signed by hand, after the source is merged; until then
		// the hosts go without the plugin.
		source := filepath.Join("..", "..", "plugins", "system", strings.TrimPrefix(id, "com.platypus."), "plugin.yaml")
		if _, err := os.Stat(source); err != nil {
			t.Errorf("mandatory plugin %s is neither in the embedded system bundle nor in the source: %v", id, err)
			continue
		}
		t.Logf("NOT STAGED YET: %s has no signed bundle in the server", id)
	}
}

// Every plugin in the source is on every host, or its platforms.yaml says for
// the website that it is optional.
func TestSystemPluginsAreMandatoryOrOptional(t *testing.T) {
	files, _ := filepath.Glob("../../plugins/system/*/platforms.yaml")
	if len(files) == 0 {
		t.Fatal("no plugins")
	}
	for _, f := range files {
		text, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		id := "com.platypus." + filepath.Base(filepath.Dir(f))
		if optional := strings.Contains(string(text), "\noptional: true\n"); optional == slices.Contains(mandatorySystemPlugins, id) {
			t.Errorf("%s: optional in platforms.yaml and on every host are both %v", id, optional)
		}
	}
}

func TestReconcileSystemPlugins_NoBundleDirShortCircuits(t *testing.T) {
	sess := &fakeSession{}
	if err := reconcileSystemPlugins(context.Background(), sess, "agent-1",
		specsOf("com.platypus.sys-info"), "linux", "amd64", nil, nil); err != nil {
		t.Fatalf("reconcile with nil bundle: %v", err)
	}
	if len(sess.calls) != 0 {
		t.Errorf("calls should be empty when systemBundle is nil, got %+v", sess.calls)
	}
}

func TestDedupeAppend(t *testing.T) {
	cases := []struct {
		name string
		base []string
		add  []string
		want []string
	}{
		{name: "empty + empty", base: nil, add: nil, want: nil},
		{name: "preserves order", base: nil, add: []string{"a", "b", "c"}, want: []string{"a", "b", "c"}},
		{name: "drops empty + dup",
			base: []string{"a"}, add: []string{"", "b", "a", "b", "c"},
			want: []string{"a", "b", "c"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := dedupeAppend(append([]string{}, tc.base...), tc.add)
			if len(got) != len(tc.want) {
				t.Fatalf("got %v; want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("got %v; want %v", got, tc.want)
				}
			}
		})
	}
}

// TestReconcileSystemPlugins_SkipsByOSTarget asserts a plugin whose
// manifest declares os_targets=[linux] is NOT pushed to a darwin
// agent, even though it's in the baseline.
func TestReconcileSystemPlugins_SkipsByOSTarget(t *testing.T) {
	dataDir := t.TempDir()
	root := filepath.Join(dataDir, "system-plugins")
	stagePublisherKey(t, root)
	stageBundlePlatformed(t, root, "com.platypus.sys-info", "2.0.0", nil, nil) // mandatory, all platforms
	stageBundlePlatformed(t, root, "com.platypus.sys-systemd-linux", "1.0.0", []string{"linux"}, nil)

	sess := &fakeSession{installedVersions: nil}
	baseline := specsOf("com.platypus.sys-systemd-linux")
	if err := reconcileSystemPlugins(context.Background(), sess, "agent-1",
		baseline, "darwin", "amd64", os.DirFS(root), nil); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	// Expect: list + 1 install (only sys-info; systemd-linux skipped on darwin).
	if len(sess.calls) != 2 {
		t.Fatalf("calls = %d (%+v); want 2", len(sess.calls), sess.calls)
	}
	if sess.calls[1].pluginID != "com.platypus.sys-info" {
		t.Errorf("install = %q; want sys-info only (linux plugin should skip)", sess.calls[1].pluginID)
	}
}

// TestReconcileSystemPlugins_PushesMatchingOSTarget is the positive
// counterpart: same plugin gets installed on a linux agent.
func TestReconcileSystemPlugins_PushesMatchingOSTarget(t *testing.T) {
	dataDir := t.TempDir()
	root := filepath.Join(dataDir, "system-plugins")
	stagePublisherKey(t, root)
	stageBundlePlatformed(t, root, "com.platypus.sys-info", "2.0.0", nil, nil)
	stageBundlePlatformed(t, root, "com.platypus.sys-systemd-linux", "1.0.0", []string{"linux"}, nil)

	sess := &fakeSession{installedVersions: nil}
	baseline := specsOf("com.platypus.sys-systemd-linux")
	if err := reconcileSystemPlugins(context.Background(), sess, "agent-1",
		baseline, "linux", "amd64", os.DirFS(root), nil); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	// list + 2 installs (sys-info + systemd-linux).
	if len(sess.calls) != 3 {
		t.Fatalf("calls = %d (%+v); want 3", len(sess.calls), sess.calls)
	}
}

// TestReconcileSystemPlugins_SkipsByArchTarget asserts arch filtering
// is independent of OS filtering.
func TestReconcileSystemPlugins_SkipsByArchTarget(t *testing.T) {
	dataDir := t.TempDir()
	root := filepath.Join(dataDir, "system-plugins")
	stagePublisherKey(t, root)
	stageBundlePlatformed(t, root, "com.platypus.sys-info", "2.0.0", nil, nil)
	stageBundlePlatformed(t, root, "com.platypus.amd64-only", "1.0.0", nil, []string{"amd64"})

	sess := &fakeSession{installedVersions: nil}
	baseline := specsOf("com.platypus.amd64-only")
	if err := reconcileSystemPlugins(context.Background(), sess, "agent-1",
		baseline, "linux", "arm64", os.DirFS(root), nil); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	// Only sys-info installs on the arm64 agent.
	if len(sess.calls) != 2 {
		t.Fatalf("calls = %d (%+v); want 2 (list + sys-info)", len(sess.calls), sess.calls)
	}
	if sess.calls[1].pluginID != "com.platypus.sys-info" {
		t.Errorf("install = %q; want sys-info only", sess.calls[1].pluginID)
	}
}

// TestReconcileSystemPlugins_EmptyAgentOSAllowsAll covers the
// "agent didn't report yet" race: empty agentOS means we can't
// filter, so we push everything (better than installing nothing
// during the fresh-enrol gap).
func TestReconcileSystemPlugins_EmptyAgentOSAllowsAll(t *testing.T) {
	dataDir := t.TempDir()
	root := filepath.Join(dataDir, "system-plugins")
	stagePublisherKey(t, root)
	stageBundlePlatformed(t, root, "com.platypus.sys-info", "2.0.0", nil, nil)
	stageBundlePlatformed(t, root, "com.platypus.sys-systemd-linux", "1.0.0", []string{"linux"}, nil)

	sess := &fakeSession{installedVersions: nil}
	baseline := specsOf("com.platypus.sys-systemd-linux")
	if err := reconcileSystemPlugins(context.Background(), sess, "agent-1",
		baseline, "" /*agentOS unknown*/, "" /*agentArch unknown*/, os.DirFS(root), nil); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if len(sess.calls) != 3 {
		t.Fatalf("calls = %d (%+v); want 3 — empty agent OS should not filter", len(sess.calls), sess.calls)
	}
}

// The config, the grants and the schema version that the operator chose for a
// host reach the agent in the install request.
func TestReconcileSystemPlugins_ForwardsConfigJsonFromHostSpecs(t *testing.T) {
	dataDir := t.TempDir()
	root := filepath.Join(dataDir, "system-plugins")
	stagePublisherKey(t, root)
	stageBundle(t, root, "com.platypus.sys-info", "2.0.0", []string{"sysinfo"})
	stageBundle(t, root, "com.platypus.syslog-fwd", "1.0.0", []string{"net.dial"})

	specs := []storage.PluginSpec{
		{
			PluginID:            "com.platypus.syslog-fwd",
			GrantedCapabilities: []pluginbundle.CapabilityID{"net.dial"},
			ConfigOverrides:     []byte(`{"destination":"udp://10.0.0.1:514"}`),
			SchemaVersion:       1,
		},
	}
	sess := &fakeSession{installedVersions: nil}
	if err := reconcileSystemPlugins(
		context.Background(), sess, "agent-1", specs, "linux", "amd64",
		os.DirFS(filepath.Join(dataDir, "system-plugins")), nil,
	); err != nil {
		t.Fatalf("reconcile: %v", err)
	}

	// Find the install call for syslog-fwd and assert the rich
	// fields all flowed through.
	var fwd *openCall
	for i := range sess.calls {
		if sess.calls[i].pluginID == "com.platypus.syslog-fwd" {
			fwd = &sess.calls[i]
			break
		}
	}
	if fwd == nil {
		t.Fatalf("no install call for syslog-fwd; calls=%+v", sess.calls)
	}
	if string(fwd.installConfigJSON) != `{"destination":"udp://10.0.0.1:514"}` {
		t.Fatalf("config_json = %s, want operator's overrides verbatim",
			fwd.installConfigJSON)
	}
	if fwd.installSchemaVersion != 1 {
		t.Fatalf("config_schema_version = %d, want 1", fwd.installSchemaVersion)
	}
	if len(fwd.installCaps) != 1 || fwd.installCaps[0] != "net.dial" {
		t.Fatalf("granted_capabilities = %v, want [net.dial] from spec",
			fwd.installCaps)
	}
}

// TestReconcileSystemPlugins_NoConfigStaysNoConfig: a host whose
// rich specs carry no config_overrides (the most common path —
// today's []string baseline lifted into minimal PluginSpec rows)
// produces install requests with empty config_json. The legacy
// install path stays bit-identical.
func TestReconcileSystemPlugins_NoConfigStaysNoConfig(t *testing.T) {
	dataDir := t.TempDir()
	root := filepath.Join(dataDir, "system-plugins")
	stagePublisherKey(t, root)
	stageBundle(t, root, "com.platypus.sys-info", "2.0.0", []string{"sysinfo"})

	specs := []storage.PluginSpec{
		{PluginID: "com.platypus.sys-info"},
	}
	sess := &fakeSession{installedVersions: nil}
	if err := reconcileSystemPlugins(
		context.Background(), sess, "agent-1", specs, "linux", "amd64",
		os.DirFS(filepath.Join(dataDir, "system-plugins")), nil,
	); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	for _, c := range sess.calls {
		if c.op == "install" && len(c.installConfigJSON) != 0 {
			t.Fatalf("install of %s carried config_json=%q; expected empty",
				c.pluginID, c.installConfigJSON)
		}
	}
}

func TestPlatformMatches(t *testing.T) {
	cases := []struct {
		name    string
		targets []string
		value   string
		want    bool
	}{
		{"empty targets matches anything", nil, "linux", true},
		{"empty value matches anything", []string{"linux"}, "", true},
		{"hit", []string{"linux", "darwin"}, "linux", true},
		{"miss", []string{"linux"}, "darwin", false},
		{"single match", []string{"darwin"}, "darwin", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := platformMatches(c.targets, c.value); got != c.want {
				t.Errorf("got %v; want %v", got, c.want)
			}
		})
	}
}

// The reconciler records the publisher keys of the plugins an agent
// already runs, by id and untrusted, so keys installed before the
// server kept a trust list show up there. The system key is
// not stored.
func TestReconcileSystemPlugins_RecordsInstalledPublisherKeys(t *testing.T) {
	ctx := context.Background()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	root := filepath.Join(t.TempDir(), "system-plugins")
	stagePublisherKey(t, root)
	stageBundle(t, root, "com.platypus.sys-info", "2.0.0", nil)
	sess := &fakeSession{
		installedVersions: map[string]string{"com.platypus.sys-info": "2.0.0", "com.acme.x": "1.0.0"},
		publisherKeys:     map[string]string{"com.platypus.sys-info": pluginbundle.SystemPublisherKeyID(), "com.acme.x": "1234567890abcdef"},
	}
	if err := reconcileSystemPlugins(ctx, sess, "agent-keys", nil, "linux", "amd64", os.DirFS(root), newPluginGate(ctx, db, "agent-keys")); err != nil {
		t.Fatal(err)
	}
	rows, err := db.PluginPublishers().List(ctx)
	if err != nil || len(rows) != 1 || rows[0].KeyID != "1234567890abcdef" || rows[0].Trusted || rows[0].FirstSeenBy != "agent:agent-keys" {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
}

// A system plugin upgrade that widens its scope goes through without
// approval and is logged and recorded as plugin.system.scope_widened;
// one that does not widen records nothing. The snapshot follows the
// agent's list.
func TestReconcileSystemPlugins_RecordsScopeWidening(t *testing.T) {
	ctx := context.Background()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().UTC()
	if err := db.Users().Create(ctx, &user.User{ID: "u1", Username: "u1", PasswordHash: "x", Role: user.RoleAdmin, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := db.Projects().Create(ctx, &storage.Project{ID: "P", Name: "P", Slug: "p", CreatedAt: now, CreatedBy: "u1"}); err != nil {
		t.Fatal(err)
	}
	h, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: "P", MachineID: "m1", Fingerprint: "fp1", Hostname: "web", SeenAt: now, AgentID: "agent-w",
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := activity.New(db)
	activity.SetRecorder(rec)
	defer activity.SetRecorder(nil)

	root := filepath.Join(t.TempDir(), "system-plugins")
	stagePublisherKey(t, root)
	stageBundle(t, root, "com.platypus.sys-info", "2.0.0", nil)
	stageBundle(t, root, "com.platypus.sys-process", "2.0.0", nil)
	stageBundle(t, root, "com.platypus.sys-disk-linux", "2.0.0", nil)
	sysKey := pluginbundle.SystemPublisherKeyID()
	logOnly := []*v2pb.PluginCapabilityScope{{Family: "log"}}
	withSysinfo := []*v2pb.PluginCapabilityScope{{Family: "log"}, {Family: "sysinfo"}}
	sess := &fakeSession{
		// sys-info 1.0.0 declared only log: 2.0.0 adds sysinfo, granted
		// by the reconcile. sys-process already had it. The agent has
		// the same of sys-disk-linux, but did not tell its scopes.
		installedVersions: map[string]string{"com.platypus.sys-info": "1.0.0", "com.platypus.sys-process": "1.0.0", "com.platypus.sys-disk-linux": "1.0.0"},
		publisherKeys:     map[string]string{"com.platypus.sys-info": sysKey, "com.platypus.sys-process": sysKey, "com.platypus.sys-disk-linux": sysKey},
		scopes:            map[string][]*v2pb.PluginCapabilityScope{"com.platypus.sys-info": logOnly, "com.platypus.sys-process": withSysinfo},
		granted:           map[string][]string{"com.platypus.sys-process": {"log", "sysinfo"}, "com.platypus.sys-disk-linux": {"log", "sysinfo"}},
	}
	specs := specsOf("com.platypus.sys-info", "com.platypus.sys-process", "com.platypus.sys-disk-linux")
	if err := reconcileSystemPlugins(ctx, sess, "agent-w", specs, "linux", "amd64", os.DirFS(root), newPluginGate(ctx, db, "agent-w")); err != nil {
		t.Fatal(err)
	}
	installs := 0
	for _, c := range sess.calls {
		if c.op == "install" {
			installs++
		}
	}
	if installs != 3 {
		t.Fatalf("calls = %+v, want all upgraded", sess.calls)
	}
	rec.Close()
	rows, _, err := db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{Actions: []string{"plugin.system.scope_widened"}})
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
	r := rows[0]
	if r.TargetID != "agent-w" || r.ProjectID == nil || *r.ProjectID != "P" || !strings.Contains(r.Meta, `"added_families":["sysinfo"]`) ||
		!strings.Contains(r.Meta, `"plugin_id":"com.platypus.sys-info"`) {
		t.Fatalf("row = %+v", r)
	}
	snap, err := db.HostPlugins().ReportedByHost(ctx, h.ID)
	if err != nil || len(snap) != 3 {
		t.Fatalf("snapshot = %+v, %v", snap, err)
	}
}

// A system plugin whose files are not what its signature covers is left
// out of the catalog, and the version before it is used; so is one signed
// the old way, over the wasm only.
func TestSystemCatalogVerifiesPackages(t *testing.T) {
	root := filepath.Join(t.TempDir(), "system-plugins")
	stagePublisherKey(t, root)
	rewrite := func(id, version, from, to string) {
		t.Helper()
		file := filepath.Join(root, id, version, "plugin.yaml")
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(strings.Replace(string(raw), from, to, 1)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	stageBundle(t, root, "com.example.good", "1.0.0", nil)
	stageBundle(t, root, "com.example.good", "1.1.0", nil)
	rewrite("com.example.good", "1.1.0", "sysinfo: true", "sysinfo: true\n  fs.read:\n    paths: [/]")
	stageBundle(t, root, "com.example.bad", "1.0.0", nil)
	rewrite("com.example.bad", "1.0.0", "name: com.example.bad", "name: Another name")
	stageBundle(t, root, "com.example.old", "1.0.0", nil)
	sig, err := pluginbundle.Sign(bundlePublisher(t).sk, wasmtest.Module(), "com.example.old@1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "com.example.old", "1.0.0", "plugin.wasm.minisig"), []byte(pluginbundle.EncodeSignature(sig)), 0o600); err != nil {
		t.Fatal(err)
	}

	cat, err := loadSystemPluginCatalog(os.DirFS(root))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for id, p := range cat.latestByID {
		got[id] = p.Version
	}
	if want := map[string]string{"com.example.good": "1.0.0"}; !maps.Equal(got, want) {
		t.Errorf("catalog = %v, want %v", got, want)
	}
}

// A look-only host gets the plugins it answers, and none that it refuses.
func TestReconcileSystemPlugins_LookOnly(t *testing.T) {
	adv := currentAdvertisement()
	adv.Features = append(slices.Clone(adv.Features), plugincompat.FeatureLookOnly)
	gate := &pluginGate{support: plugincompat.Resolve(adv), now: time.Now, warnf: t.Logf, reqs: plugincompat.NewCache()}
	sess, refused := &fakeSession{}, specsOf("com.platypus.sys-env-linux", "com.platypus.sys-file-caps-linux")
	if err := reconcileSystemPlugins(t.Context(), sess, "agent-1", refused, "linux", "amd64", sysplugins.PrebuiltFS(), gate); err != nil {
		t.Fatal(err)
	}
	var sent []string
	for _, call := range sess.calls {
		if call.pluginID == "" {
			continue
		}
		sent = append(sent, call.pluginID)
		if !lookonly.PluginAllowed(call.pluginID) {
			t.Errorf("%s was sent to a look-only host", call.pluginID)
		}
	}
	if !slices.Contains(sent, "com.platypus.sys-info") || !slices.Contains(sent, "com.platypus.sys-systemd-linux") {
		t.Errorf("sent only %v", sent)
	}
}
