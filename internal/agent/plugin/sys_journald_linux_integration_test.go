package plugin_test

import (
	"context"
	"encoding/json"
	"os"
	"runtime"
	"testing"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// installSysJournald wires the staged sys-journald-linux wasm into a
// fresh registry. CapExec is the only privilege; the plugin shells
// out to journalctl(1).
func installSysJournald(t *testing.T) *plugin.Registry {
	t.Helper()
	const id = "com.platypus.sys-journald-linux"
	ver := stagedVersion(t, id)
	wasm := stagedWasmBytes(t, id, ver, "sys_journald_linux.wasm")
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

// TestSysJournald_Manifest_OSTargetsLinux confirms the manifest is
// well-formed under the H1 plumbing: os_targets=[linux], one RPC
// declared, exec capability present.
func TestSysJournald_Manifest_OSTargetsLinux(t *testing.T) {
	manifestBytes := stagedManifestBytes(t, "com.platypus.sys-journald-linux", stagedVersion(t, "com.platypus.sys-journald-linux"))
	m, err := pluginbundle.ParseManifest(manifestBytes)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if got := m.Runtime.OSTargets; len(got) != 1 || got[0] != "linux" {
		t.Errorf("os_targets = %v, want [linux]", got)
	}
	if len(m.RPC) != 1 || m.RPC[0].Name != "query" {
		t.Errorf("rpc = %+v, want one entry named 'query'", m.RPC)
	}
	if m.Capabilities.Exec == nil ||
		len(m.Capabilities.Exec.Commands) != 2 {
		t.Errorf("exec capability mis-declared: %+v", m.Capabilities.Exec)
	}
}

// TestSysJournald_Query_RoundTrip exercises the full plugin path.
// The container we test in has no running journald, so journalctl
// returns an error — we assert the JSON envelope decodes cleanly
// either way.
func TestSysJournald_Query_RoundTrip(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("sys-journald-linux is linux-only by os_targets")
	}
	reg := installSysJournald(t)

	reqJSON, err := json.Marshal(map[string]any{
		"lines":    50,
		"priority": "info",
	})
	if err != nil {
		t.Fatal(err)
	}
	resp := reg.Invoke(context.Background(), &v2pb.PluginCallRequest{
		PluginId: "com.platypus.sys-journald-linux",
		Method:   "query",
		Payload:  reqJSON,
	})
	if resp.GetError() != "" {
		t.Fatalf("plugin call: %s", resp.GetError())
	}
	var decoded struct {
		Entries []struct {
			TimestampUs uint64 `json:"timestampUs"`
			Unit        string `json:"unit"`
			Priority    uint8  `json:"priority"`
			Message     string `json:"message"`
		} `json:"entries"`
		Truncated bool   `json:"truncated"`
		Error     string `json:"error"`
	}
	if err := json.Unmarshal(resp.GetPayload(), &decoded); err != nil {
		t.Fatalf("decode response %q: %v", string(resp.GetPayload()), err)
	}
	t.Logf("query returned %d entries (truncated=%v error=%q)",
		len(decoded.Entries), decoded.Truncated, decoded.Error)
}

// TestSysJournald_Query_RejectsBadUnit confirms the early-validation
// path stops `-evil` before host_exec is touched.
func TestSysJournald_Query_RejectsBadUnit(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("sys-journald-linux is linux-only by os_targets")
	}
	reg := installSysJournald(t)

	reqJSON, err := json.Marshal(map[string]any{
		"unit": "-evil",
	})
	if err != nil {
		t.Fatal(err)
	}
	resp := reg.Invoke(context.Background(), &v2pb.PluginCallRequest{
		PluginId: "com.platypus.sys-journald-linux",
		Method:   "query",
		Payload:  reqJSON,
	})
	if resp.GetError() != "" {
		t.Fatalf("plugin call: %s", resp.GetError())
	}
	var decoded struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(resp.GetPayload(), &decoded); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if decoded.Error == "" {
		t.Errorf("expected validation error for unit=-evil; got empty")
	}
}

// TestSysJournald_Query_RejectsBadBoot confirms the boot validator
// (32-char hex, integer, or "all") rejects garbage.
func TestSysJournald_Query_RejectsBadBoot(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("sys-journald-linux is linux-only by os_targets")
	}
	reg := installSysJournald(t)

	reqJSON, _ := json.Marshal(map[string]any{"boot": "yesterday"})
	resp := reg.Invoke(context.Background(), &v2pb.PluginCallRequest{
		PluginId: "com.platypus.sys-journald-linux",
		Method:   "query",
		Payload:  reqJSON,
	})
	if resp.GetError() != "" {
		t.Fatalf("plugin call: %s", resp.GetError())
	}
	var decoded struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(resp.GetPayload(), &decoded); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if decoded.Error == "" {
		t.Errorf("expected boot validation error; got empty")
	}
}

// TestSysJournaldLinux_Proto_RoundTrip reads the answer into its proto.
// Tolerates "no journalctl" / unreadable journal in containers.
func TestSysJournaldLinux_Proto_RoundTrip(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("sys-journald-linux is linux-only")
	}
	reg := installSysJournald(t)

	resp := callPlugin[v2pb.JournalQueryResponse](t, reg, "com.platypus.sys-journald-linux", "query",
		&v2pb.JournalQueryRequest{Lines: 10})
	got := resp.GetError()
	if got != "" && !journalEnvErr(got) {
		t.Fatalf("error: %s", got)
	}
	for i, e := range resp.GetEntries() {
		if e.GetMessage() == "" && e.GetTimestampUs() == 0 {
			t.Errorf("entry[%d] has neither message nor timestamp: %+v", i, e)
		}
	}
	if got != "" {
		t.Logf("plugin returned %q (expected in containers without journald)", got)
	}
}

// TestSysJournaldLinux_Cursor_Pagination — when journalctl is
// available, two paginated calls return non-overlapping windows.
// When unavailable (CI containers), the test skips.
func TestSysJournaldLinux_Cursor_Pagination(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("sys-journald-linux is linux-only")
	}
	reg := installSysJournald(t)

	page1 := callPlugin[v2pb.JournalQueryResponse](t, reg, "com.platypus.sys-journald-linux", "query",
		&v2pb.JournalQueryRequest{Lines: 5})
	if page1.GetError() != "" {
		if journalEnvErr(page1.GetError()) {
			t.Skipf("journalctl not available: %s", page1.GetError())
		}
		t.Fatalf("page1 error: %s", page1.GetError())
	}
	if len(page1.GetEntries()) == 0 {
		t.Skip("no journal entries in test environment")
	}
	if page1.GetPrevCursor() == "" {
		t.Fatal("expected non-empty prev_cursor on populated page")
	}

	// Use prev_cursor (oldest of page1) as before_cursor for page2:
	// "give me older entries". Tolerate empty page2 (no more
	// history available in the container's journal).
	page2 := callPlugin[v2pb.JournalQueryResponse](t, reg, "com.platypus.sys-journald-linux", "query",
		&v2pb.JournalQueryRequest{
			Lines:        5,
			BeforeCursor: page1.GetPrevCursor(),
		})
	if page2.GetError() != "" {
		t.Fatalf("page2 error: %s", page2.GetError())
	}

	// Cursors of page2 must not collide with any cursor in page1
	// — pagination guarantees no overlap.
	page1Cursors := map[string]bool{}
	for _, e := range page1.GetEntries() {
		page1Cursors[e.GetCursor()] = true
	}
	for _, e := range page2.GetEntries() {
		if page1Cursors[e.GetCursor()] {
			t.Errorf("page2 entry cursor %q already appeared in page1", e.GetCursor())
		}
	}
	t.Logf("page1=%d entries, page2=%d entries (no overlap)",
		len(page1.GetEntries()), len(page2.GetEntries()))
}

// journalEnvErr returns true for "journalctl exited non-zero" /
// "no journal files" / "Failed to add match" — environment errors
// that don't indicate proto drift.
func journalEnvErr(s string) bool {
	for _, hint := range []string{"journalctl", "No journal", "no_supported", "exit"} {
		for i := 0; i+len(hint) <= len(s); i++ {
			if s[i:i+len(hint)] == hint {
				return true
			}
		}
	}
	return false
}
