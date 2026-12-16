package plugin_test

import (
	"context"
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

// browseNames returns the names of a ListDir response.
func browseNames(resp *v2pb.ListDirResponse) []string {
	out := make([]string, 0, len(resp.GetEntries()))
	for _, e := range resp.GetEntries() {
		out = append(out, e.GetName())
	}
	return out
}

func mustBrowse(t *testing.T, reg *plugin.Registry, req *v2pb.ListDirRequest) *v2pb.ListDirResponse {
	t.Helper()
	req.Browse = true
	resp := bridge.ListDir(reg)(context.Background(), req)
	if resp.GetError() != "" {
		t.Fatalf("list_dir %+v: %s", req, resp.GetError())
	}
	return resp
}

// The bridge pages a browse snapshot end to end with the source-built
// sys-files-read (#414): total, page jumps, filter and size sort over
// the whole directory, all from one directory read.
func TestListDirBridge_BrowseSnapshot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only fixture")
	}
	reg := sourceSysFilesRead(t)
	dir, names := seedNames(t, 250)
	if err := os.WriteFile(filepath.Join(dir, "big"), make([]byte, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}

	first := mustBrowse(t, reg, &v2pb.ListDirRequest{Path: dir, Limit: 100})
	if !first.GetBrowse() || first.GetSnapshot() == "" || first.GetTotal() != 252 || first.GetTakenAtUnixNano() == 0 ||
		!first.GetHasMore() || first.GetTooLarge() {
		t.Fatalf("first page: browse=%v snapshot=%q total=%d taken=%d more=%v",
			first.GetBrowse(), first.GetSnapshot(), first.GetTotal(), first.GetTakenAtUnixNano(), first.GetHasMore())
	}
	if fmt.Sprint(browseNames(first)) != fmt.Sprint(append([]string{"big"}, names[:99]...)) {
		t.Fatalf("first page = %v", browseNames(first)[:5])
	}

	jump := mustBrowse(t, reg, &v2pb.ListDirRequest{Path: dir, Snapshot: first.GetSnapshot(), Offset: 200, Limit: 100})
	if jump.GetSnapshot() != first.GetSnapshot() || jump.GetOffset() != 200 || jump.GetHasMore() || len(jump.GetEntries()) != 52 {
		t.Fatalf("jump: snapshot=%q offset=%d more=%v len=%d", jump.GetSnapshot(), jump.GetOffset(), jump.GetHasMore(), len(jump.GetEntries()))
	}
	if last := browseNames(jump); last[len(last)-1] != "sub" {
		t.Fatalf("last entry = %q", last[len(last)-1])
	}

	filtered := mustBrowse(t, reg, &v2pb.ListDirRequest{Path: dir, Snapshot: first.GetSnapshot(), Filter: "F0024", Limit: 100})
	if filtered.GetTotal() != 10 || filtered.GetDirTotal() != 252 || len(filtered.GetEntries()) != 10 {
		t.Fatalf("filter: total=%d dir_total=%d", filtered.GetTotal(), filtered.GetDirTotal())
	}

	bySize := mustBrowse(t, reg, &v2pb.ListDirRequest{Path: dir, Snapshot: first.GetSnapshot(), Sort: "size", Desc: true, DirsFirst: true, Limit: 2})
	if got := browseNames(bySize); fmt.Sprint(got) != "[sub big]" {
		t.Fatalf("size desc, dirs first = %v", got)
	}
	if e := bySize.GetEntries()[1]; e.GetSize() != 4096 || e.GetMode()&0o170000 != 0o100000 {
		t.Fatalf("entry fields: size=%d mode=%o", e.GetSize(), e.GetMode())
	}

	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
	refreshed := mustBrowse(t, reg, &v2pb.ListDirRequest{Path: dir, Limit: 1})
	if refreshed.GetSnapshot() == first.GetSnapshot() {
		t.Fatal("a request without an id did not build a fresh snapshot")
	}

	// A plain request on the same build keeps the cursor contract.
	plain := bridge.ListDir(reg)(context.Background(), &v2pb.ListDirRequest{Path: dir, Limit: 100})
	if plain.GetBrowse() || plain.GetNextCursor() == "" || !plain.GetPaged() {
		t.Fatalf("plain request: browse=%v next=%q", plain.GetBrowse(), plain.GetNextCursor())
	}
}

// A path outside the plugin's fs.read allowlist is refused in browse
// mode as in any listing.
func TestListDirBridge_BrowseKeepsPermissionChecks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only fixture")
	}
	reg := sourceSysFilesRead(t)
	resp := bridge.ListDir(reg)(context.Background(), &v2pb.ListDirRequest{Path: "relative/path", Browse: true})
	if resp.GetError() == "" {
		t.Fatal("relative path listed")
	}
}

// A sys-files-read without browse snapshots answers a first-page browse
// request as a plain one (browse=false, so the caller knows sort and
// filter were not applied) and refuses a request that needs a snapshot.
func TestListDirBridge_BrowseWithPluginThatCannot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only fixture")
	}
	version := stagedVersion(t, "com.platypus.sys-files-read")
	wasm := stagedWasmBytes(t, "com.platypus.sys-files-read", version, "sys_files_read.wasm")
	manifest := regexp.MustCompile(`(?m)^version:.*$`).ReplaceAll(
		stagedManifestBytes(t, "com.platypus.sys-files-read", version), []byte("version: 1.0.3"))
	reg := installSysFilesReadBytes(t, "1.0.3", wasm, manifest)
	dir, names := seedNames(t, 15)

	ld := bridge.ListDir(reg)
	first := ld(context.Background(), &v2pb.ListDirRequest{Path: dir, Browse: true, Limit: 10, Sort: "size", Filter: "x"})
	if first.GetError() != "" || first.GetBrowse() || !first.GetPaged() || first.GetNextCursor() == "" {
		t.Fatalf("first page: err=%q browse=%v paged=%v next=%q", first.GetError(), first.GetBrowse(), first.GetPaged(), first.GetNextCursor())
	}
	if fmt.Sprint(browseNames(first)) != fmt.Sprint(names[:10]) {
		t.Fatalf("first page = %v", browseNames(first))
	}
	for _, req := range []*v2pb.ListDirRequest{
		{Path: dir, Browse: true, Offset: 10},
		{Path: dir, Browse: true, Snapshot: "b1.x"},
		{Path: dir, Browse: true, FsOrder: true},
	} {
		if resp := ld(context.Background(), req); resp.GetError() != bridge.ErrListDirCannotBrowse {
			t.Fatalf("%+v: err = %q, want ErrListDirCannotBrowse", req, resp.GetError())
		}
	}
}
