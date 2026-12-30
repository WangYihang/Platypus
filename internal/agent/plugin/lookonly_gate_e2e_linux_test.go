//go:build linux

package plugin_test

import (
	"bytes"
	"context"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/agent/lookonly"
	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// This is the in-CI end-to-end check for the look-only command gate (#710).
// It installs the real embedded system plugins, turns look-only on, and calls
// every allowed method of every Linux plugin through the registry with an
// empty request. The hard invariant: no allowed method is ever refused with
// host_look_only — a wrong command-table entry (a path or an argument the
// compiled plugin actually emits but the table does not accept) shows up here
// as a self-refusal. Each method is also classified "gate reached" (the tool
// is present and the command passed the gate) or "tool missing" (the backing
// program is absent on this image, so the gate was not the thing that stopped
// it), and the test fails if too few reach the gate, so a run that exercises
// nothing cannot pass in silence. The real per-argv check and the no-side-
// effect check live in the container run (scripts/lookonly-e2e), which drives
// the public API with real tools and recording stand-ins; this test is the
// cheap, hermetic guard that runs on every build.

// linuxTarget reports whether the plugin ships to Linux (an empty os_targets
// means every OS).
func linuxTarget(m *pluginbundle.Manifest) bool {
	t := m.Runtime.OSTargets
	return len(t) == 0 || slices.Contains(t, "linux")
}

// installEmbeddedPlugin installs one embedded system plugin into its own fresh
// registry, granting exactly the capabilities its manifest declares, and signs
// it with a throwaway key as the server would.
func installEmbeddedPlugin(t *testing.T, id, ver string, manifestBytes, wasm []byte, granted []pluginbundle.CapabilityID) *plugin.Registry {
	t.Helper()
	paths := plugin.NewPaths(t.TempDir())
	sk, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(paths.PublishersDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.PublisherKeyFile(pluginbundle.HumanKeyID(pk)), []byte(pluginbundle.EncodePublicKey(pk, "")), 0o600); err != nil {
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
		GrantedCapabilities: granted,
	}, nil); err != nil {
		t.Fatalf("install %s: %v", id, err)
	}
	return reg
}

// toolMissingMarkers are phrases a reader returns when its backing program is
// not on the image. They classify the *label* only; the hard assertion (no
// host_look_only) does not depend on this list, and the non-vacuity guard is
// pinned to df, which is present on any Linux image.
var toolMissingMarkers = []string{
	"not found", "no such file", "executable file", "no supported",
	"not installed", "not available", "command not found", "could not find",
	"no package manager", "failed to resolve", "exec:",
}

// classifyLookOnly labels a method's result. A host_look_only in the envelope
// ERROR is a real gate refusal (the whole method was turned away) — "REFUSED".
// The same code inside the PAYLOAD means the method ran and H1.4's read-path
// table bounded some of its reads (e.g. credential-files reports where a file
// is but not its content) — "bounded", which still counts as having reached
// the gate. Only the error decides REFUSED.
func classifyLookOnly(errStr, payload string) string {
	if strings.Contains(errStr, lookonly.RefuseCode) {
		return "REFUSED"
	}
	low := strings.ToLower(errStr + "\x1f" + payload)
	for _, m := range toolMissingMarkers {
		if strings.Contains(low, m) {
			return "tool-missing"
		}
	}
	if strings.Contains(payload, lookonly.RefuseCode) {
		return "bounded"
	}
	return "gate-reached"
}

func TestLookOnly_AllowedLinuxMethods_NeverSelfRefused(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("look-only command gate end-to-end check is Linux-only")
	}

	type installed struct {
		id      string
		reg     *plugin.Registry
		methods []string
	}
	var plugins []installed
	for _, id := range lookonly.AllowedPluginIDs() {
		ver := stagedVersion(t, id)
		mBytes := stagedManifestBytes(t, id, ver)
		m, err := pluginbundle.ParseManifest(mBytes)
		if err != nil {
			t.Fatalf("parse %s: %v", id, err)
		}
		if !linuxTarget(m) {
			continue // darwin/windows readers are covered by the container run
		}
		wasm := stagedWasmBytes(t, id, ver, m.Runtime.Entry)
		reg := installEmbeddedPlugin(t, id, ver, mBytes, wasm, m.DeclaredCapabilities())
		declared := m.Methods()
		var methods []string
		for _, meth := range lookonly.AllowedMethods(id) {
			if slices.Contains(declared, meth) {
				methods = append(methods, meth)
			}
		}
		slices.Sort(methods)
		plugins = append(plugins, installed{id: id, reg: reg, methods: methods})
	}

	lookonly.SetActive(true)
	t.Cleanup(func() { lookonly.SetActive(false) })

	type row struct{ id, method, status, detail string }
	var rows []row
	reached := 0
	ctx := context.Background()
	for _, p := range plugins {
		for _, meth := range p.methods {
			r := p.reg.Invoke(ctx, &v2pb.PluginCallRequest{PluginId: p.id, Method: meth, Payload: []byte("{}")})
			status := classifyLookOnly(r.GetError(), string(r.GetPayload()))
			if status == "gate-reached" || status == "bounded" {
				reached++
			}
			detail := r.GetError()
			if detail == "" {
				detail = "ok, " + strconv.Itoa(len(r.GetPayload())) + "B payload"
			}
			rows = append(rows, row{p.id, meth, status, oneLine(detail)})
		}
	}

	for _, rr := range rows {
		t.Logf("%-42s %-24s %-13s %s", rr.id, rr.method, rr.status, rr.detail)
	}

	// Hard invariant: no allowed method is refused by the look-only gate.
	for _, rr := range rows {
		if rr.status == "REFUSED" {
			t.Errorf("allowed method refused with %s — the command table rejects a command this plugin really issues: %s/%s: %s",
				lookonly.RefuseCode, rr.id, rr.method, rr.detail)
		}
	}

	// Non-vacuity: df is on every Linux image, so sys-disk-linux must have run
	// its command for real and passed the gate. If it did not, the run proved
	// nothing and must not report green.
	dfReached := false
	for _, rr := range rows {
		if rr.id == "com.platypus.sys-disk-linux" && rr.method == "list_filesystems" && rr.status == "gate-reached" {
			dfReached = true
		}
	}
	if !dfReached {
		t.Errorf("sys-disk-linux/list_filesystems did not reach the gate with real data; the run exercised no command for real (df absent? gate wrong?)")
	}
	if reached == 0 {
		t.Fatalf("no allowed method reached the command gate on this image — the end-to-end check is vacuous")
	}
	t.Logf("gate reached for %d of %d allowed Linux method calls", reached, len(rows))
}

// Small helpers kept local so this file needs no extra imports.
func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 160 {
		s = s[:160] + "…"
	}
	return s
}

// TestLookOnly_BelowFloorPluginInstalledBeforeModeOn_RefusedAfter covers the
// scenario the reviewer asked for: a reader installed while the host was still
// normal, at a version OLDER than the floor its commands were audited against,
// must be refused once look-only is turned on. This exercises the per-call
// floor in registry_invoke.go — not only the install-time check — so a server
// cannot slip an old reader onto a look-only host by installing it first and
// flipping the mode afterwards.
func TestLookOnly_BelowFloorPluginInstalledBeforeModeOn_RefusedAfter(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("reuses the Linux embedded-plugin install helper")
	}
	const id = "com.platypus.sys-info"
	const belowFloor = "0.9.0"

	floor, ok := lookonly.VersionFloor(id)
	if !ok {
		t.Fatalf("%s has no version floor to test against", id)
	}
	if lookonly.VersionFloorRefusal(id, belowFloor) == "" {
		t.Fatalf("%s is not actually below the floor %s", belowFloor, floor)
	}

	realVer := stagedVersion(t, id)
	mBytes := stagedManifestBytes(t, id, realVer)
	oldLine := []byte("version: " + realVer)
	if !bytes.Contains(mBytes, oldLine) {
		t.Fatalf("manifest for %s has no %q line to rewrite", id, oldLine)
	}
	mBytes = bytes.Replace(mBytes, oldLine, []byte("version: "+belowFloor), 1)
	m, err := pluginbundle.ParseManifest(mBytes)
	if err != nil {
		t.Fatalf("parse rewritten manifest: %v", err)
	}
	if m.Version != belowFloor {
		t.Fatalf("rewritten manifest version = %q, want %q", m.Version, belowFloor)
	}
	wasm := stagedWasmBytes(t, id, realVer, m.Runtime.Entry)

	// Install while the host is still normal: the install-time floor check only
	// fires under look-only, so this must succeed.
	lookonly.SetActive(false)
	reg := installEmbeddedPlugin(t, id, belowFloor, mBytes, wasm, m.DeclaredCapabilities())

	// Turn the mode on and call an allowed method of the now-too-old plugin.
	lookonly.SetActive(true)
	t.Cleanup(func() { lookonly.SetActive(false) })
	r := reg.Invoke(context.Background(), &v2pb.PluginCallRequest{
		PluginId: id, Method: "sys_info", Payload: []byte("{}"),
	})
	if !strings.Contains(r.GetError(), lookonly.RefuseCode) {
		t.Fatalf("below-floor plugin was not refused once look-only was on: error=%q payload=%dB",
			r.GetError(), len(r.GetPayload()))
	}
	if !strings.Contains(r.GetError(), floor) {
		t.Errorf("refusal should name the floor %s: got %q", floor, r.GetError())
	}
}
