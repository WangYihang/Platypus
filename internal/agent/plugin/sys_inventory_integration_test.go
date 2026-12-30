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

	"github.com/jedisct1/go-minisign"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// installStagedInventoryPlugin wires a staged system plugin into a
// fresh registry, signing the wasm with a per-test keypair the same way
// the other system-plugin integration tests do.
func installStagedInventoryPlugin(
	t *testing.T, pluginID, entry string, caps []pluginbundle.CapabilityID,
) *plugin.Registry {
	t.Helper()
	version := stagedVersion(t, pluginID)
	wasm := stagedWasmBytes(t, pluginID, version, entry)
	manifestBytes := stagedManifestBytes(t, pluginID, version)
	return installInventoryPluginBytes(t, pluginID, version, entry, wasm, manifestBytes, caps)
}

// installSourceInventoryPlugin installs the collector built from
// plugins/system/<crate>, so that a change is tested before it is
// staged. It skips when there is no build; `task test -- go` makes it. It
// grants fs.read only, see installSourceInventoryPluginCaps.
func installSourceInventoryPlugin(t *testing.T, crate, pluginID, entry string) *plugin.Registry {
	t.Helper()
	return installSourceInventoryPluginCaps(t, crate, pluginID, entry, []pluginbundle.CapabilityID{"fs.read"})
}

// installSourceInventoryPluginCaps is installSourceInventoryPlugin
// granting caps, e.g. fs.read and exec for a collector that runs a
// command.
func installSourceInventoryPluginCaps(
	t *testing.T, crate, pluginID, entry string, caps []pluginbundle.CapabilityID,
) *plugin.Registry {
	t.Helper()
	reg, paths, sk, pk := newInventoryRegistry(t)
	addSourceInventoryPlugin(t, reg, paths, sk, pk, crate, pluginID, entry, caps)
	return reg
}

// addSourceInventoryPlugin installs one more, for a kind that asks two. All
// plugins in one registry are signed with its trusted system key (sk, pk).
func addSourceInventoryPlugin(
	t *testing.T, reg *plugin.Registry, paths plugin.Paths, sk pluginbundle.SecretKey, pk minisign.PublicKey, crate, pluginID, entry string, caps []pluginbundle.CapabilityID,
) {
	t.Helper()
	src := filepath.Join("..", "..", "..", "plugins", "system", crate)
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
	addInventoryPluginBytes(t, reg, paths, sk, pk, pluginID, string(m[1]), entry, wasm, manifest, caps)
}

func installInventoryPluginBytes(
	t *testing.T, pluginID, version, entry string, wasm, manifestBytes []byte, caps []pluginbundle.CapabilityID,
) *plugin.Registry {
	t.Helper()
	reg, paths, sk, pk := newInventoryRegistry(t)
	addInventoryPluginBytes(t, reg, paths, sk, pk, pluginID, version, entry, wasm, manifestBytes, caps)
	return reg
}

// newInventoryRegistry makes a registry whose trusted system key is a throwaway
// keypair it returns, so every reserved-id plugin added to it is signed with
// that same key.
func newInventoryRegistry(t *testing.T) (*plugin.Registry, plugin.Paths, pluginbundle.SecretKey, minisign.PublicKey) {
	t.Helper()
	paths := plugin.NewPaths(t.TempDir())
	sk, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	reg, err := plugin.New(plugin.Options{Paths: paths, SystemPublisherKey: []byte(pluginbundle.EncodePublicKey(pk, ""))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reg.Close(context.Background()) })
	return reg, paths, sk, pk
}

func addInventoryPluginBytes(
	t *testing.T, reg *plugin.Registry, paths plugin.Paths, sk pluginbundle.SecretKey, pk minisign.PublicKey, pluginID, version, entry string, wasm, manifestBytes []byte, caps []pluginbundle.CapabilityID,
) {
	t.Helper()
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
	if err := reg.InstallFromBytes(context.Background(), plugin.InstallParams{
		PluginID:            pluginID,
		Version:             version,
		PublisherPubkey:     []byte(pluginbundle.EncodePublicKey(pk, "")),
		Manifest:            []byte(manifestStr),
		Wasm:                wasm,
		Signature:           sig,
		Actor:               "test",
		GrantedCapabilities: caps,
	}, nil); err != nil {
		t.Fatal(err)
	}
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
		"sys_env_linux.wasm", []pluginbundle.CapabilityID{"fs.read"})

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
	for range 64 {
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
		"sys_command_history_linux.wasm", []pluginbundle.CapabilityID{"fs.read"})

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
	for range 5 {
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

// TestSysEnvLinux_OversizedCmdlineDoesNotStopCollection:
// a process whose command line and environment take ~2 MB, five pages,
// is split across pages and joined back in full, byte for byte, and the
// processes after it are still collected.
func TestSysEnvLinux_OversizedCmdlineDoesNotStopCollection(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("sys-env-linux reads /proc; linux-only")
	}
	const pluginID = "com.platypus.sys-env-linux"
	reg := installSourceInventoryPlugin(t, "sys-env-linux", pluginID, "sys_env_linux.wasm")

	// One argument or variable is at most 128 KiB (MAX_ARG_STRLEN) and
	// all of them about 2 MiB (ARG_MAX), so 15 arguments of 125 000
	// bytes and a 100 000-byte variable make ~1.98 MB.
	var args []string
	for i := range 15 {
		args = append(args, strconv.Itoa(i)+":"+strings.Repeat("aé\"\\z", 125_000/6))
	}
	big := strings.Repeat("/opt/lib/ü.jar:", 100_000/16)
	huge := startSleeperEnv(t, []string{"PLATYPUS_BIG=" + big}, args...)
	after := startSleeper(t, "small")
	if after.Process.Pid <= huge.Process.Pid {
		t.Skipf("pids wrapped (%d after %d)", after.Process.Pid, huge.Process.Pid)
	}

	procs, notes, pages := collectAllEnvPages(t, reg, pluginID)
	got, later := procs[huge.Process.Pid], procs[after.Process.Pid]
	if got == nil || later == nil {
		t.Fatalf("missing processes: oversized found=%v, later found=%v", got != nil, later != nil)
	}
	want := append([]string{"sh", "-c", "while :; do sleep 1; done", "sleeper"}, args...)
	if !slices.Equal(got.Cmdline, want) {
		t.Fatalf("command line not joined in full: %d args, %d bytes", len(got.Cmdline), len(strings.Join(got.Cmdline, " ")))
	}
	if got.Environment["PLATYPUS_BIG"] != big || got.EnvironmentTruncated || got.CmdlineTruncated {
		t.Fatalf("environment not joined in full: %d bytes, truncated=%v", len(got.Environment["PLATYPUS_BIG"]), got.EnvironmentTruncated)
	}
	if got.Continued || got.Name == "" {
		t.Fatalf("metadata of the first chunk lost: %+v", got.Name)
	}
	if pages[huge.Process.Pid] < 5 {
		t.Fatalf("the ~2 MB process took %d pages; want it split", pages[huge.Process.Pid])
	}
	prefix := "pid " + strconv.Itoa(huge.Process.Pid) + ":"
	if slices.ContainsFunc(notes, func(n string) bool { return strings.HasPrefix(n, prefix) }) {
		t.Fatalf("note for the joined process in %q", notes)
	}
}

type envChunkProcess struct {
	PID                  int               `json:"pid"`
	Name                 string            `json:"name"`
	Cmdline              []string          `json:"cmdline"`
	CmdlineTruncated     bool              `json:"cmdline_truncated"`
	Environment          map[string]string `json:"environment"`
	EnvironmentTruncated bool              `json:"environment_truncated"`
	Continued            bool              `json:"continued"`
}

// envContinuation is the part of a page's continuation the join needs;
// the page's continuation goes back to the plugin as it came.
type envContinuation struct {
	PID    int    `json:"pid"`
	Field  string `json:"field"`
	Offset int    `json:"offset"`
}

// collectAllEnvPages pages collect_env to the end the way the server
// does, joining a process's chunks: it returns the processes by pid,
// the notes and the number of pages each process took.
func collectAllEnvPages(t *testing.T, reg *plugin.Registry, pluginID string) (map[int]*envChunkProcess, []string, map[int]int) {
	t.Helper()
	type page struct {
		Processes    []envChunkProcess `json:"processes"`
		NextAfterPID int               `json:"next_after_pid"`
		Done         bool              `json:"done"`
		Errors       []string          `json:"errors"`
		Continuation json.RawMessage   `json:"continuation"`
	}
	procs, pages := map[int]*envChunkProcess{}, map[int]int{}
	var notes []string
	afterPID, cont := 0, json.RawMessage(nil)
	for range 256 {
		req := map[string]any{"after_pid": afterPID, "max_items": 256, "max_bytes": 400000}
		if cont != nil {
			req["continuation"] = cont
		}
		var pg page
		invokePluginJSON(t, reg, pluginID, "collect_env", req, &pg)
		var sent envContinuation
		_ = json.Unmarshal(cont, &sent)
		notes = append(notes, pg.Errors...)
		for i := range pg.Processes {
			p := &pg.Processes[i]
			pages[p.PID]++
			if prev := procs[p.PID]; p.Continued && prev != nil && cont != nil && sent.PID == p.PID {
				joinEnvChunk(prev, p, &sent)
				continue
			}
			procs[p.PID] = p
		}
		if pg.Done {
			return procs, notes, pages
		}
		if string(pg.Continuation) == "null" {
			pg.Continuation = nil // the page ended between two processes
		}
		if pg.NextAfterPID <= afterPID && pg.Continuation == nil && cont == nil {
			t.Fatalf("pagination did not advance: after=%d next=%d", afterPID, pg.NextAfterPID)
		}
		if cont != nil && string(pg.Continuation) == string(cont) {
			t.Fatalf("continuation did not move: %s", cont)
		}
		afterPID, cont = pg.NextAfterPID, pg.Continuation
	}
	t.Fatal("collection did not finish in 256 pages")
	return nil, nil, nil
}

func joinEnvChunk(dst, chunk *envChunkProcess, sent *envContinuation) {
	args := chunk.Cmdline
	if sent.Field == "cmdline" && sent.Offset > 0 && len(args) > 0 && len(dst.Cmdline) > 0 {
		dst.Cmdline[len(dst.Cmdline)-1] += args[0]
		args = args[1:]
	}
	dst.Cmdline = append(dst.Cmdline, args...)
	if dst.Environment == nil {
		dst.Environment = map[string]string{}
	}
	for k, v := range chunk.Environment {
		dst.Environment[k] += v
	}
	dst.EnvironmentTruncated = dst.EnvironmentTruncated || chunk.EnvironmentTruncated
}

// startSleeper starts a shell that idles with args as its positional
// parameters, so they stay in its /proc/<pid>/cmdline.
func startSleeper(t *testing.T, args ...string) *exec.Cmd {
	t.Helper()
	return startSleeperEnv(t, nil, args...)
}

// startSleeperEnv is startSleeper with env added to the environment.
func startSleeperEnv(t *testing.T, env []string, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command("sh", append([]string{"-c", "while :; do sleep 1; done", "sleeper"}, args...)...)
	cmd.Env = append(os.Environ(), env...)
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

// TestSysCommandHistory_SourceInstallsAndCollects: the source manifest of
// this system passes install validation (the Linux one has globs, #512), and
// a whole collection finishes with errors as a list.
func TestSysCommandHistory_SourceInstallsAndCollects(t *testing.T) {
	pluginID := inventory.HistoryPluginFor(runtime.GOOS)
	crate := strings.TrimPrefix(pluginID, "com.platypus.")
	reg := installSourceInventoryPlugin(t, crate, pluginID, strings.ReplaceAll(crate, "-", "_")+".wasm")
	cursor := ""
	for range 200 {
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
			if strings.HasPrefix(e, "/etc/passwd") || strings.HasPrefix(e, "/Users:") || strings.HasPrefix(e, `C:\Users:`) {
				t.Fatalf("homes not found: %s", e)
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

// TestSysEnv_SourceFindsTheEnvironment: the collectors of macOS and Windows
// see a process with its environment and the files or the registry. The one
// of Linux has tests of its own above.
func TestSysEnv_SourceFindsTheEnvironment(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("needs macOS or Windows")
	}
	pluginID := inventory.EnvPluginFor(runtime.GOOS)
	crate := strings.TrimPrefix(pluginID, "com.platypus.")
	reg := installSourceInventoryPluginCaps(t, crate, pluginID, strings.ReplaceAll(crate, "-", "_")+".wasm",
		[]pluginbundle.CapabilityID{"fs.read", "exec"})
	afterPID, withEnv := 0, 0
	for done := false; !done; {
		var pg struct {
			Processes    []inventory.EnvProcess `json:"processes"`
			NextAfterPID int                    `json:"next_after_pid"`
			Done         bool                   `json:"done"`
			Errors       []string               `json:"errors"`
		}
		invokePluginJSON(t, reg, pluginID, "collect_env", map[string]any{"after_pid": afterPID}, &pg)
		if len(pg.Errors) > 0 || (!pg.Done && pg.NextAfterPID <= afterPID) {
			t.Fatalf("after pid %d: next %d, errors %q", afterPID, pg.NextAfterPID, pg.Errors)
		}
		for _, p := range pg.Processes {
			if len(p.Environment) > 0 {
				withEnv++
			}
		}
		afterPID, done = pg.NextAfterPID, pg.Done
	}
	if withEnv == 0 {
		t.Error("no process with an environment")
	}
	var files struct {
		Files []inventory.EnvFile `json:"files"`
	}
	invokePluginJSON(t, reg, pluginID, "collect_env_files", map[string]any{}, &files)
	if len(files.Files) == 0 {
		t.Error("no files or registry with variables")
	}
}
