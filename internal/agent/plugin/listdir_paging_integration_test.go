package plugin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"testing"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/agent/plugin/bridge"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// listdirHardMax mirrors the host's listdirMaxLimit.
const listdirHardMax = 10_000

func seedNames(t *testing.T, n int) (string, []string) {
	t.Helper()
	dir := t.TempDir()
	names := make([]string, 0, n)
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("f%05d", i)
		mustWrite(t, filepath.Join(dir, name), nil)
		names = append(names, name)
	}
	return dir, names
}

// A path-only list_dir (what bridges before #409 sent) over the hard
// maximum must come back as its first page, sorted, where the stopgap
// used to fail with too_many_entries.
func TestListdir_LegacyPlainPathReturnsFirstPage(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only fixture")
	}
	if testing.Short() {
		t.Skip("creates >10k files")
	}
	reg := installSysFilesRead(t)
	dir, names := seedNames(t, listdirHardMax+25)

	resp := bridge.ListDir(reg)(context.Background(), &v2pb.ListDirRequest{Path: dir})
	if resp.GetError() != "" {
		t.Fatalf("list_dir error: %s", resp.GetError())
	}
	got := resp.GetEntries()
	if len(got) != listdirHardMax {
		t.Fatalf("got %d entries, want the first page of %d", len(got), listdirHardMax)
	}
	for i, e := range got {
		if e.GetName() != names[i] {
			t.Fatalf("entry %d = %q, want %q (first page in name order)", i, e.GetName(), names[i])
		}
	}
}

// sourceSysFilesRead installs the sys-files-read built from
// examples/plugins/system/sys-files-read, which uses
// host_fs_listdir_page. Skipped when that build is absent, like the
// echo example tests. Honours CARGO_TARGET_DIR.
func sourceSysFilesRead(t *testing.T) *plugin.Registry {
	t.Helper()
	return sourceSysFilesReadIn(t, 0)
}

// sourceSysFilesReadIn gives the plugin that much memory, or what its
// manifest says for 0.
func sourceSysFilesReadIn(t *testing.T, memoryMB int) *plugin.Registry {
	t.Helper()
	src := filepath.Join("..", "..", "..", "examples", "plugins", "system", "sys-files-read")
	targetDir := filepath.Join(src, "target")
	if d := os.Getenv("CARGO_TARGET_DIR"); d != "" {
		targetDir = d
	}
	wasm, err := os.ReadFile(filepath.Join(targetDir, "wasm32-unknown-unknown", "release", "sys_files_read.wasm"))
	if err != nil {
		t.Skipf("sys_files_read.wasm not built (%v) — run `cargo build --release --target wasm32-unknown-unknown` in %s", err, src)
	}
	manifest, err := os.ReadFile(filepath.Join(src, "plugin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^version:\s*(\S+)`).FindSubmatch(manifest)
	if m == nil {
		t.Fatal("no version in plugin.yaml")
	}
	if memoryMB != 0 {
		limit := regexp.MustCompile(`max_memory_mb: \d+`)
		if !limit.Match(manifest) {
			t.Fatal("no max_memory_mb in plugin.yaml")
		}
		manifest = limit.ReplaceAll(manifest, fmt.Appendf(nil, "max_memory_mb: %d", memoryMB))
	}
	return installSysFilesReadBytes(t, string(m[1]), wasm, manifest)
}

type listDirPagedResponse struct {
	Entries []struct {
		Name string `json:"name"`
	} `json:"entries"`
	NextCursor string `json:"next_cursor"`
	Error      string `json:"error"`
}

func callListDir(t *testing.T, reg *plugin.Registry, req map[string]any) listDirPagedResponse {
	t.Helper()
	payload, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	r := reg.Invoke(context.Background(), &v2pb.PluginCallRequest{
		PluginId: "com.platypus.sys-files-read",
		Method:   "list_dir",
		Payload:  payload,
	})
	if r.GetError() != "" {
		t.Fatalf("invoke: %s", r.GetError())
	}
	var resp listDirPagedResponse
	if err := json.Unmarshal(r.GetPayload(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Error != "" {
		t.Fatalf("list_dir error: %s", resp.Error)
	}
	return resp
}

// The paged list_dir RPC walks a directory with cursor + limit, end to
// end through host_fs_listdir_page.
func TestListdir_SourcePluginPagesWithCursor(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only fixture")
	}
	reg := sourceSysFilesRead(t)
	dir, names := seedNames(t, 25)

	var got []string
	cursor := ""
	pages := 0
	for {
		resp := callListDir(t, reg, map[string]any{"path": dir, "cursor": cursor, "limit": 10})
		pages++
		for _, e := range resp.Entries {
			got = append(got, e.Name)
		}
		if resp.NextCursor == "" {
			break
		}
		cursor = resp.NextCursor
	}
	if pages != 3 {
		t.Fatalf("pages = %d, want 3", pages)
	}
	if fmt.Sprint(got) != fmt.Sprint(names) {
		t.Fatalf("walk = %v, want %v", got, names)
	}

	// No limit: everything fits, no cursor.
	all := callListDir(t, reg, map[string]any{"path": dir})
	if len(all.Entries) != len(names) || all.NextCursor != "" {
		t.Fatalf("unpaged: %d entries, cursor %q", len(all.Entries), all.NextCursor)
	}

	// The bridge (path only) still works against the new build.
	resp := bridge.ListDir(reg)(context.Background(), &v2pb.ListDirRequest{Path: dir})
	if resp.GetError() != "" || len(resp.GetEntries()) != len(names) {
		t.Fatalf("bridge: err=%q entries=%d", resp.GetError(), len(resp.GetEntries()))
	}
}

// A directory past the hard maximum is fully readable through the
// paged RPC.
func TestListdir_SourcePluginLargeDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only fixture")
	}
	if testing.Short() {
		t.Skip("creates >10k files")
	}
	reg := sourceSysFilesRead(t)
	n := listdirHardMax + 1234
	dir, names := seedNames(t, n)

	first := callListDir(t, reg, map[string]any{"path": dir})
	if len(first.Entries) != listdirHardMax || first.NextCursor == "" {
		t.Fatalf("first: %d entries, cursor %q", len(first.Entries), first.NextCursor)
	}
	second := callListDir(t, reg, map[string]any{"path": dir, "cursor": first.NextCursor, "limit": 50_000})
	if len(second.Entries) != n-listdirHardMax || second.NextCursor != "" {
		t.Fatalf("second: %d entries, cursor %q", len(second.Entries), second.NextCursor)
	}
	if second.Entries[0].Name != names[listdirHardMax] || second.Entries[len(second.Entries)-1].Name != names[n-1] {
		t.Fatalf("second page bounds = %q..%q", second.Entries[0].Name, second.Entries[len(second.Entries)-1].Name)
	}
}

// bridgeWalk pages through dir with the ListDir bridge, `limit` entries
// at a time, and returns the names and the number of pages.
func bridgeWalk(t *testing.T, reg *plugin.Registry, dir string, limit uint32) ([]string, int) {
	t.Helper()
	ld := bridge.ListDir(reg)
	var got []string
	cursor := ""
	pages := 0
	for {
		resp := ld(context.Background(), &v2pb.ListDirRequest{Path: dir, Cursor: cursor, Limit: limit})
		pages++
		if resp.GetError() != "" {
			t.Fatalf("page %d: %s", pages, resp.GetError())
		}
		if !resp.GetPaged() {
			t.Fatalf("page %d: paged=false from a sys-files-read that pages", pages)
		}
		for _, e := range resp.GetEntries() {
			got = append(got, e.GetName())
		}
		if resp.GetNextCursor() == "" {
			return got, pages
		}
		if pages > 100 {
			t.Fatal("walk does not end")
		}
		cursor = resp.GetNextCursor()
	}
}

// The bridge forwards cursor/limit to sys-files-read and returns its
// next_cursor.
func TestListDirBridge_PassesCursorAndLimit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only fixture")
	}
	reg := installSysFilesRead(t)
	dir, names := seedNames(t, 25)

	got, pages := bridgeWalk(t, reg, dir, 10)
	if pages != 3 {
		t.Fatalf("pages = %d, want 3", pages)
	}
	if fmt.Sprint(got) != fmt.Sprint(names) {
		t.Fatalf("walk = %v, want %v", got, names)
	}

	// Path only: everything fits, paged with no cursor = complete.
	resp := bridge.ListDir(reg)(context.Background(), &v2pb.ListDirRequest{Path: dir})
	if resp.GetError() != "" || len(resp.GetEntries()) != len(names) || !resp.GetPaged() || resp.GetNextCursor() != "" {
		t.Fatalf("path only: err=%q entries=%d paged=%v next=%q",
			resp.GetError(), len(resp.GetEntries()), resp.GetPaged(), resp.GetNextCursor())
	}
}

// A sys-files-read older than 1.0.3 cannot page: the bridge reports
// paged=false and refuses a cursor instead of returning page one again.
func TestListDirBridge_PluginThatCannotPage(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only fixture")
	}
	version := stagedVersion(t, "com.platypus.sys-files-read")
	wasm := stagedWasmBytes(t, "com.platypus.sys-files-read", version, "sys_files_read.wasm")
	manifest := regexp.MustCompile(`(?m)^version:.*$`).ReplaceAll(
		stagedManifestBytes(t, "com.platypus.sys-files-read", version), []byte("version: 1.0.2"))
	reg := installSysFilesReadBytes(t, "1.0.2", wasm, manifest)
	dir, names := seedNames(t, 5)

	ld := bridge.ListDir(reg)
	resp := ld(context.Background(), &v2pb.ListDirRequest{Path: dir})
	if resp.GetError() != "" || len(resp.GetEntries()) != len(names) {
		t.Fatalf("path only: err=%q entries=%d", resp.GetError(), len(resp.GetEntries()))
	}
	if resp.GetPaged() || resp.GetNextCursor() != "" {
		t.Fatalf("paged=%v next=%q; want an unpaged reply", resp.GetPaged(), resp.GetNextCursor())
	}
	resp = ld(context.Background(), &v2pb.ListDirRequest{Path: dir, Cursor: "f00002"})
	if resp.GetError() != bridge.ErrListDirCannotPage || len(resp.GetEntries()) != 0 {
		t.Fatalf("with cursor: err=%q entries=%d; want ErrListDirCannotPage", resp.GetError(), len(resp.GetEntries()))
	}
}
