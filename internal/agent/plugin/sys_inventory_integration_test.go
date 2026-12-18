package plugin_test

import (
	"context"
	"encoding/json"
	"os"
	"runtime"
	"testing"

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
