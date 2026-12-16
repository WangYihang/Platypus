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

// The staged sys-files-read predates host_fs_listdir_page and calls the
// legacy host_fs_listdir with a plain path. A directory over the hard
// maximum must come back as its first page, sorted, in the old bare
// array shape, where the stopgap used to fail with too_many_entries.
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
// echo example tests.
func sourceSysFilesRead(t *testing.T) *plugin.Registry {
	t.Helper()
	src := filepath.Join("..", "..", "..", "examples", "plugins", "system", "sys-files-read")
	wasm, err := os.ReadFile(filepath.Join(src, "target", "wasm32-unknown-unknown", "release", "sys_files_read.wasm"))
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
