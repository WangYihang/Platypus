package plugin_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// installStagedInventoryPlugin wires a staged system plugin into a
// fresh registry, signing the wasm with a per-test keypair the same way
// the other system-plugin integration tests do.
func installStagedInventoryPlugin(
	t *testing.T, pluginID, entry string, caps []plugin.CapabilityID,
) *plugin.Registry {
	t.Helper()
	version := stagedVersion(t, pluginID)
	wasm := stagedWasmBytes(t, pluginID, version, entry)
	manifestBytes := stagedManifestBytes(t, pluginID, version)
	return installInventoryPluginBytes(t, pluginID, version, entry, wasm, manifestBytes, caps)
}

// installSourceInventoryPlugin installs the collector built from
// examples/plugins/system/<crate> (wasm32 release build, honouring
// CARGO_TARGET_DIR) with its source manifest, so a change is tested
// before it is staged. Skipped when that build is absent, like
// sourceSysFilesRead; `task test -- go` builds it first.
func installSourceInventoryPlugin(t *testing.T, crate, pluginID, entry string) *plugin.Registry {
	t.Helper()
	src := filepath.Join("..", "..", "..", "examples", "plugins", "system", crate)
	targetDir := filepath.Join(src, "target")
	if d := os.Getenv("CARGO_TARGET_DIR"); d != "" {
		targetDir = d
	}
	wasm, err := os.ReadFile(filepath.Join(targetDir, "wasm32-unknown-unknown", "release", entry))
	if err != nil {
		t.Skipf("%s not built (%v) — run `cargo build --release --target wasm32-unknown-unknown` in %s", entry, err, src)
	}
	manifest, err := os.ReadFile(filepath.Join(src, "plugin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^version:\s*(\S+)`).FindSubmatch(manifest)
	if m == nil {
		t.Fatal("no version in plugin.yaml")
	}
	return installInventoryPluginBytes(t, pluginID, string(m[1]), entry, wasm, manifest,
		[]plugin.CapabilityID{"fs.read"})
}

func installInventoryPluginBytes(
	t *testing.T, pluginID, version, entry string, wasm, manifestBytes []byte, caps []plugin.CapabilityID,
) *plugin.Registry {
	t.Helper()
	pluginRoot := t.TempDir()
	paths := plugin.NewPaths(pluginRoot)
	sk, pk, err := plugin.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(paths.PublishersDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.PublisherKeyFile(plugin.HumanKeyID(pk)),
		[]byte(plugin.EncodePublicKey(pk, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	manifestStr := rewriteManifestKeyID(string(manifestBytes), plugin.HumanKeyID(pk))
	sig, err := plugin.Sign(sk, wasm, plugin.DefaultTrustedComment(entry))
	if err != nil {
		t.Fatal(err)
	}
	reg, err := plugin.New(plugin.Options{Paths: paths})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reg.Close(context.Background()) })

	if err := reg.InstallFromBytes(context.Background(), plugin.InstallParams{
		PluginID:            pluginID,
		Version:             version,
		PublisherPubkey:     []byte(plugin.EncodePublicKey(pk, "")),
		Manifest:            []byte(manifestStr),
		Wasm:                wasm,
		Signature:           []byte(plugin.EncodeSignature(sig)),
		Actor:               "test",
		GrantedCapabilities: caps,
	}, nil); err != nil {
		t.Fatal(err)
	}
	return reg
}

func invokePluginJSON(t *testing.T, reg *plugin.Registry, pluginID, method string, req any, out any) {
	t.Helper()
	payload, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	resp := reg.Invoke(context.Background(), &v2pb.PluginCallRequest{
		PluginId: pluginID,
		Method:   method,
		Payload:  payload,
	})
	if resp.GetError() != "" {
		t.Fatalf("%s/%s: %s", pluginID, method, resp.GetError())
	}
	if err := json.Unmarshal(resp.GetPayload(), out); err != nil {
		t.Fatalf("%s/%s decode: %v (payload=%s)", pluginID, method, err, resp.GetPayload())
	}
}

func TestSysEnvLinux_CollectsProcessEnvironment(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("sys-env-linux reads /proc; linux-only")
	}
	reg := installStagedInventoryPlugin(t, "com.platypus.sys-env-linux",
		"sys_env_linux.wasm", []plugin.CapabilityID{"fs.read"})

	type process struct {
		PID         int               `json:"pid"`
		Name        string            `json:"name"`
		Environment map[string]string `json:"environment"`
	}
	type page struct {
		Processes    []process `json:"processes"`
		NextAfterPID int       `json:"next_after_pid"`
		Done         bool      `json:"done"`
		Truncated    bool      `json:"truncated"`
		AgentPID     int       `json:"agent_pid"`
	}

	after := 0
	foundSelf := false
	for pages := 0; pages < 64; pages++ {
		var pg page
		invokePluginJSON(t, reg, "com.platypus.sys-env-linux", "collect_env", map[string]any{
			"after_pid": after, "max_items": 256, "max_bytes": 400000,
		}, &pg)
		for _, p := range pg.Processes {
			if p.PID == os.Getpid() {
				foundSelf = true
				if len(p.Environment) == 0 {
					t.Fatalf("own process environment is empty: %+v", p)
				}
				if p.Environment["PATH"] == "" {
					t.Fatalf("own process env missing PATH: %+v", p.Environment)
				}
			}
			if p.PID == 0 {
				t.Fatalf("process with pid 0 in page: %+v", p)
			}
		}
		if pg.AgentPID == 0 {
			t.Fatalf("agent_pid missing from page: %+v", pg)
		}
		if pg.Done {
			break
		}
		if pg.NextAfterPID <= after {
			t.Fatalf("pagination did not advance: after=%d next=%d", after, pg.NextAfterPID)
		}
		after = pg.NextAfterPID
	}
	if !foundSelf {
		t.Fatalf("collect_env never returned the test process (pid=%d)", os.Getpid())
	}

	var files struct {
		Files      []map[string]any `json:"files"`
		NextOffset int              `json:"next_offset"`
		Total      int              `json:"total"`
		Done       bool             `json:"done"`
	}
	invokePluginJSON(t, reg, "com.platypus.sys-env-linux", "collect_env_files", map[string]any{
		"offset": 0, "max_items": 64, "max_bytes": 400000,
	}, &files)
	if files.Total == 0 {
		t.Fatalf("collect_env_files found no candidate files: %+v", files)
	}
	if !files.Done && files.NextOffset <= 0 {
		t.Fatalf("collect_env_files did not advance: %+v", files)
	}
}

func TestSysCommandHistoryLinux_CollectsAndPaginates(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("sys-command-history-linux reads Linux homes; linux-only")
	}
	reg := installStagedInventoryPlugin(t, "com.platypus.sys-command-history-linux",
		"sys_command_history_linux.wasm", []plugin.CapabilityID{"fs.read"})

	type entry struct {
		User          string `json:"user"`
		Shell         string `json:"shell"`
		SourcePath    string `json:"source_path"`
		EntryIndex    int    `json:"entry_index"`
		LineNo        int    `json:"line_no"`
		TimestampUnix int64  `json:"timestamp_unix"`
		Command       string `json:"command"`
	}
	type page struct {
		Entries    []entry  `json:"entries"`
		NextCursor string   `json:"next_cursor"`
		Done       bool     `json:"done"`
		Errors     []string `json:"errors"`
	}

	cursor := ""
	total := 0
	for pages := 0; pages < 5; pages++ {
		var pg page
		invokePluginJSON(t, reg, "com.platypus.sys-command-history-linux", "collect_history",
			map[string]any{"cursor": cursor, "max_entries": 25, "max_bytes": 400000}, &pg)
		if len(pg.Entries) > 25 {
			t.Fatalf("page returned %d entries; want <= 25", len(pg.Entries))
		}
		for _, e := range pg.Entries {
			if e.SourcePath == "" || e.Command == "" || e.User == "" {
				t.Fatalf("incomplete history entry: %+v", e)
			}
			if e.EntryIndex < 0 || e.LineNo <= 0 {
				t.Fatalf("bad indices: %+v", e)
			}
		}
		total += len(pg.Entries)
		if pg.Done {
			return
		}
		if pg.NextCursor == "" || pg.NextCursor == cursor {
			t.Fatalf("cursor did not advance: %q → %q (entries=%d)", cursor, pg.NextCursor, total)
		}
		cursor = pg.NextCursor
	}
	// The host may have a very large history; after a few pages we only
	// require that pagination kept making progress.
	if total == 0 {
		t.Fatalf("collect_history returned no entries and did not finish (cursor=%q)", cursor)
	}
}

// TestSysEnvLinux_OversizedCmdlineDoesNotStopCollection (#511): a
// process whose command line alone exceeds a page is kept with the
// command line cut and noted, and the processes after it are still
// collected.
func TestSysEnvLinux_OversizedCmdlineDoesNotStopCollection(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("sys-env-linux reads /proc; linux-only")
	}
	const pluginID = "com.platypus.sys-env-linux"
	reg := installSourceInventoryPlugin(t, "sys-env-linux", pluginID, "sys_env_linux.wasm")

	// One argument is at most 128 KiB (MAX_ARG_STRLEN), so five make
	// a 500 KB command line, over the 400 KB page.
	var args []string
	for range 5 {
		args = append(args, strings.Repeat("a", 100_000))
	}
	huge := startSleeper(t, args...)
	after := startSleeper(t, "small")
	if after.Process.Pid <= huge.Process.Pid {
		t.Skipf("pids wrapped (%d after %d)", after.Process.Pid, huge.Process.Pid)
	}

	type process struct {
		PID              int      `json:"pid"`
		Cmdline          []string `json:"cmdline"`
		CmdlineTruncated bool     `json:"cmdline_truncated"`
	}
	type page struct {
		Processes    []process `json:"processes"`
		NextAfterPID int       `json:"next_after_pid"`
		Done         bool      `json:"done"`
		Truncated    bool      `json:"truncated"`
		Errors       []string  `json:"errors"`
	}
	var cut, later *process
	var notes []string
	afterPID := 0
	for pages := 0; pages < 64; pages++ {
		var pg page
		invokePluginJSON(t, reg, pluginID, "collect_env", map[string]any{
			"after_pid": afterPID, "max_items": 256, "max_bytes": 400000,
		}, &pg)
		notes = append(notes, pg.Errors...)
		for i := range pg.Processes {
			switch pg.Processes[i].PID {
			case huge.Process.Pid:
				cut = &pg.Processes[i]
			case after.Process.Pid:
				later = &pg.Processes[i]
			}
		}
		if pg.Done {
			break
		}
		if pg.NextAfterPID <= afterPID {
			t.Fatalf("pagination did not advance: after=%d next=%d", afterPID, pg.NextAfterPID)
		}
		afterPID = pg.NextAfterPID
	}
	if cut == nil || later == nil {
		t.Fatalf("missing processes: oversized found=%v, later found=%v", cut != nil, later != nil)
	}
	if !cut.CmdlineTruncated || len(cut.Cmdline) == 0 || len(strings.Join(cut.Cmdline, " ")) >= 500_000 {
		t.Fatalf("oversized process not cut: truncated=%v, %d args", cut.CmdlineTruncated, len(cut.Cmdline))
	}
	if later.CmdlineTruncated {
		t.Fatalf("later process marked truncated: %+v", later)
	}
	want := "pid " + strconv.Itoa(huge.Process.Pid) + ": command line cut from "
	if !slices.ContainsFunc(notes, func(n string) bool { return strings.HasPrefix(n, want) }) {
		t.Fatalf("no note for the cut process in %q", notes)
	}
}

// startSleeper starts a shell that idles with args as its positional
// parameters, so they stay in its /proc/<pid>/cmdline.
func startSleeper(t *testing.T, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command("sh", append([]string{"-c", "while :; do sleep 1; done", "sleeper"}, args...)...)
	if err := cmd.Start(); err != nil {
		t.Skipf("start sleep: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	// Let exec finish so /proc/<pid>/cmdline is the new one.
	time.Sleep(50 * time.Millisecond)
	return cmd
}

// TestSysCommandHistoryLinux_SourceManifestInstallsAndCollects: the
// source manifest, with its history-name globs (#512), passes install
// validation, and a whole collection finishes with errors as a list.
func TestSysCommandHistoryLinux_SourceManifestInstallsAndCollects(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("sys-command-history-linux reads Linux homes; linux-only")
	}
	const pluginID = "com.platypus.sys-command-history-linux"
	reg := installSourceInventoryPlugin(t, "sys-command-history-linux", pluginID, "sys_command_history_linux.wasm")
	cursor := ""
	for pages := 0; pages < 200; pages++ {
		var pg struct {
			NextCursor string   `json:"next_cursor"`
			Done       bool     `json:"done"`
			Errors     []string `json:"errors"`
		}
		invokePluginJSON(t, reg, pluginID, "collect_history",
			map[string]any{"cursor": cursor, "max_entries": 500, "max_bytes": 400000}, &pg)
		if pg.Errors == nil {
			t.Fatal("errors missing from the page")
		}
		for _, e := range pg.Errors {
			if strings.HasPrefix(e, "/etc/passwd") {
				t.Fatalf("/etc/passwd not readable under the new scope: %s", e)
			}
		}
		if pg.Done {
			return
		}
		if pg.NextCursor == "" || pg.NextCursor == cursor {
			t.Fatalf("cursor did not advance: %q -> %q", cursor, pg.NextCursor)
		}
		cursor = pg.NextCursor
	}
	t.Fatal("collection did not finish in 200 pages")
}
