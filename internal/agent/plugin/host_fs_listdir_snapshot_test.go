package plugin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// fakeClock is a settable clock for the store.
type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }

func testBrowseStore(l browseLimits) (*browseStore, *fakeClock) {
	s := newBrowseStore(l)
	c := &fakeClock{t: time.Unix(1_700_000_000, 0)}
	s.now = c.now
	return s, c
}

func defaultTestLimits() browseLimits {
	return browseLimits{maxEntries: 1000, maxBytes: 1 << 20, idleTTL: time.Minute}
}

func snapCtx(store *browseStore, id string, paths ...string) *pluginCtx {
	return &pluginCtx{id: id, browse: store, manifest: &pluginbundle.Manifest{
		Capabilities: pluginbundle.ManifestCapabilities{FSRead: &pluginbundle.CapFSReadSpec{Paths: paths}},
	}}
}

func snapReq(dir, snapshot string, offset, limit int) fsListdirPageRequest {
	return fsListdirPageRequest{Path: dir, Order: listdirOrderSnapshot, Snapshot: snapshot, Offset: offset, Limit: limit}
}

func snapNames(p fsSnapshotPage) []string {
	out := make([]string, 0, len(p.Entries))
	for _, e := range p.Entries {
		out = append(out, e.Name)
	}
	return out
}

func mustSnapPage(t *testing.T, pctx *pluginCtx, req fsListdirPageRequest) fsSnapshotPage {
	t.Helper()
	p, err := pctx.snapshotPage(req)
	if err != nil {
		t.Fatalf("snapshotPage(%+v): %v", req, err)
	}
	if p.Order != listdirOrderSnapshot {
		t.Fatalf("order = %q, want snapshot", p.Order)
	}
	return p
}

// The first request builds a snapshot and returns its id, the total
// and when it was taken; later pages slice it by offset (including a
// jump straight to the end) without reading the directory again.
func TestBrowseSnapshot_BuildSliceTotalJump(t *testing.T) {
	dir, names := seedDir(t, 250)
	store, clock := testBrowseStore(defaultTestLimits())
	pctx := snapCtx(store, "p", dir)

	first := mustSnapPage(t, pctx, snapReq(dir, "", 0, 100))
	if first.Snapshot == "" || first.Total != 250 || first.DirTotal != 250 || !first.HasMore || first.TooLarge {
		t.Fatalf("first page = %+v", first)
	}
	if first.TakenAtUnixNano != clock.t.UnixNano() {
		t.Fatalf("taken_at = %d, want %d", first.TakenAtUnixNano, clock.t.UnixNano())
	}
	if !reflect.DeepEqual(snapNames(first), names[:100]) {
		t.Fatalf("first page names = %v", snapNames(first)[:3])
	}

	last := mustSnapPage(t, pctx, snapReq(dir, first.Snapshot, 200, 100))
	if last.Snapshot != first.Snapshot || last.Offset != 200 || last.HasMore {
		t.Fatalf("last page = %+v", last)
	}
	if !reflect.DeepEqual(snapNames(last), names[200:]) {
		t.Fatalf("last page names = %v", snapNames(last))
	}
	mid := mustSnapPage(t, pctx, snapReq(dir, first.Snapshot, 100, 100))
	if !reflect.DeepEqual(snapNames(mid), names[100:200]) {
		t.Fatal("middle page wrong")
	}
	past := mustSnapPage(t, pctx, snapReq(dir, first.Snapshot, 10_000, 100))
	if past.Offset != 250 || len(past.Entries) != 0 || past.HasMore {
		t.Fatalf("offset past the end = %+v", past)
	}
	if store.builds != 1 {
		t.Fatalf("directory read %d times, want once", store.builds)
	}
}

// A snapshot is a point-in-time view: entries created later are not in
// it until a request without an id (Refresh) builds a new one. Each
// page lstat()s its entries now, so one deleted since is skipped.
func TestBrowseSnapshot_PointInTimeAndRefresh(t *testing.T) {
	dir, names := seedDir(t, 5)
	store, clock := testBrowseStore(defaultTestLimits())
	pctx := snapCtx(store, "p", dir)
	first := mustSnapPage(t, pctx, snapReq(dir, "", 0, 100))

	mustWriteFile(t, filepath.Join(dir, "zz-new"))
	if err := os.Remove(filepath.Join(dir, names[0])); err != nil {
		t.Fatal(err)
	}
	again := mustSnapPage(t, pctx, snapReq(dir, first.Snapshot, 0, 100))
	if again.Total != 5 || !reflect.DeepEqual(snapNames(again), names[1:]) {
		t.Fatalf("same snapshot after changes: total=%d names=%v", again.Total, snapNames(again))
	}

	clock.t = clock.t.Add(time.Second)
	fresh := mustSnapPage(t, pctx, snapReq(dir, "", 0, 100))
	if fresh.Snapshot == first.Snapshot || fresh.Total != 5 || fresh.TakenAtUnixNano == first.TakenAtUnixNano {
		t.Fatalf("refresh = %+v", fresh)
	}
	if got := snapNames(fresh); got[len(got)-1] != "zz-new" {
		t.Fatalf("refresh misses the new entry: %v", got)
	}
	if store.len() != 1 {
		t.Fatalf("%d snapshots held after refresh, want the old one dropped", store.len())
	}
}

func mustWriteFile(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func mixedDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]int{"b.log": 30, "A.txt": 10, "c.LOG": 20, ".hidden": 5, "f10": 1, "f2": 2}
	for name, size := range files {
		if err := os.WriteFile(filepath.Join(dir, name), make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{"zdir", "adir"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Name order is natural and case-insensitive ("f2" before "f10"),
// as in the file browser.
func TestBrowseSnapshot_NaturalNameOrder(t *testing.T) {
	dir := mixedDir(t)
	store, _ := testBrowseStore(defaultTestLimits())
	p := mustSnapPage(t, snapCtx(store, "p", dir), snapReq(dir, "", 0, 100))
	want := []string{".hidden", "A.txt", "adir", "b.log", "c.LOG", "f2", "f10", "zdir"}
	if got := snapNames(p); !reflect.DeepEqual(got, want) {
		t.Fatalf("name order = %v, want %v", got, want)
	}
}

// The filter covers the whole snapshot, not one page, and is paged
// like the full listing; hide_hidden drops dot files.
func TestBrowseSnapshot_FilterWholeDirectory(t *testing.T) {
	dir, _ := seedDir(t, 300)
	store, _ := testBrowseStore(defaultTestLimits())
	pctx := snapCtx(store, "p", dir)
	first := mustSnapPage(t, pctx, snapReq(dir, "", 0, 10))

	req := snapReq(dir, first.Snapshot, 0, 10)
	req.Filter = "F002" // f00200..f00299, matched case-insensitively
	p := mustSnapPage(t, pctx, req)
	if p.Total != 100 || p.DirTotal != 300 || len(p.Entries) != 10 || !p.HasMore {
		t.Fatalf("filtered page = total %d dir_total %d len %d", p.Total, p.DirTotal, len(p.Entries))
	}
	req.Offset = 99
	tail := mustSnapPage(t, pctx, req)
	if got := snapNames(tail); !reflect.DeepEqual(got, []string{"f00299"}) || tail.HasMore {
		t.Fatalf("filtered tail = %v", got)
	}

	mixed := mixedDir(t)
	pctx = snapCtx(store, "p", mixed)
	h := mustSnapPage(t, pctx, fsListdirPageRequest{Path: mixed, Order: listdirOrderSnapshot, HideHidden: true, Filter: "log"})
	if got := snapNames(h); !reflect.DeepEqual(got, []string{"b.log", "c.LOG"}) {
		t.Fatalf("filter log = %v", got)
	}
	h2 := mustSnapPage(t, pctx, fsListdirPageRequest{Path: mixed, Order: listdirOrderSnapshot, Snapshot: h.Snapshot, HideHidden: true})
	if h2.Total != 7 || h2.DirTotal != 8 {
		t.Fatalf("hide_hidden total = %d of %d", h2.Total, h2.DirTotal)
	}
}

// Size and mtime sorts lstat every entry once per snapshot, and only
// when asked for; dirs_first keeps folders on top in either direction.
func TestBrowseSnapshot_SizeAndMtimeSort(t *testing.T) {
	dir := mixedDir(t)
	base := time.Unix(1_600_000_000, 0)
	for i, name := range []string{"f10", "b.log", "A.txt"} {
		ts := base.Add(time.Duration(i) * time.Hour)
		if err := os.Chtimes(filepath.Join(dir, name), ts, ts); err != nil {
			t.Fatal(err)
		}
	}
	store, _ := testBrowseStore(defaultTestLimits())
	pctx := snapCtx(store, "p", dir)
	first := mustSnapPage(t, pctx, snapReq(dir, "", 0, 100))
	snap := store.byID[first.Snapshot]
	if snap.stats != nil {
		t.Fatal("name order ran the stat pass")
	}

	req := snapReq(dir, first.Snapshot, 0, 100)
	req.Sort, req.Desc, req.DirsFirst, req.HideHidden = "size", true, true, true
	got := snapNames(mustSnapPage(t, pctx, req))
	if snap.stats == nil {
		t.Fatal("size sort did not stat")
	}
	// desc reverses ties too (the two empty dirs), as the browser does.
	want := []string{"zdir", "adir", "b.log", "c.LOG", "A.txt", "f2", "f10"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("size desc, dirs first = %v, want %v", got, want)
	}

	req = snapReq(dir, first.Snapshot, 0, 3)
	req.Sort, req.Filter = "mtime", "." // b.log, A.txt, c.LOG, .hidden
	req.HideHidden = true
	p := mustSnapPage(t, pctx, req)
	// c.LOG keeps the time it was written (now), after the pinned ones.
	if got := snapNames(p); !reflect.DeepEqual(got, []string{"b.log", "A.txt", "c.LOG"}) || p.Total != 3 {
		t.Fatalf("mtime asc = %v (total %d)", got, p.Total)
	}

	req = snapReq(dir, first.Snapshot, 0, 100)
	req.Sort = "type"
	if got := snapNames(mustSnapPage(t, pctx, req)); got[0] != "adir" || got[1] != "zdir" {
		t.Fatalf("type sort = %v", got)
	}
	if store.builds != 1 {
		t.Fatalf("builds = %d, want 1", store.builds)
	}
}

func TestBrowseSnapshot_InvalidSort(t *testing.T) {
	dir, _ := seedDir(t, 1)
	store, _ := testBrowseStore(defaultTestLimits())
	req := snapReq(dir, "", 0, 10)
	req.Sort = "owner"
	if _, err := snapCtx(store, "p", dir).snapshotPage(req); err == nil || !strings.HasPrefix(err.Error(), "invalid_sort") {
		t.Fatalf("err = %v, want invalid_sort", err)
	}
}

// Over the entry cap there is no snapshot: the page says too_large and
// comes in filesystem order; fs_order pages walk every entry once by
// offset, with has_more as the only end marker.
func TestBrowseSnapshot_TooLargeFallsBackToFSOrder(t *testing.T) {
	dir, names := seedDir(t, 25)
	store, _ := testBrowseStore(browseLimits{maxEntries: 10, maxBytes: 1 << 20, idleTTL: time.Minute})
	pctx := snapCtx(store, "p", dir)

	first := mustSnapPage(t, pctx, snapReq(dir, "", 0, 10))
	if !first.TooLarge || first.Snapshot != "" || first.Total != 0 || !first.HasMore || len(first.Entries) != 10 {
		t.Fatalf("too large first page = %+v", first)
	}
	if store.len() != 0 {
		t.Fatal("a snapshot was kept over the cap")
	}
	var seen []string
	seen = append(seen, snapNames(first)...)
	for off := 10; ; off += 10 {
		req := snapReq(dir, "", off, 10)
		req.FSOrder = true
		p := mustSnapPage(t, pctx, req)
		if !p.TooLarge || p.Offset != off {
			t.Fatalf("fs page = %+v", p)
		}
		seen = append(seen, snapNames(p)...)
		if !p.HasMore {
			break
		}
	}
	sort.Strings(seen)
	if !reflect.DeepEqual(seen, names) {
		t.Fatalf("fs-order walk saw %d of %d entries", len(seen), len(names))
	}

	// The byte cap bites the same way.
	small, _ := testBrowseStore(browseLimits{maxEntries: 1000, maxBytes: 100, idleTTL: time.Minute})
	if p := mustSnapPage(t, snapCtx(small, "p", dir), snapReq(dir, "", 0, 10)); !p.TooLarge {
		t.Fatal("byte cap not enforced")
	}
}

// Snapshots share one memory budget; the least recently used goes
// first, and a request naming an evicted id rebuilds transparently.
func TestBrowseSnapshot_LRUEvictionAndRebuild(t *testing.T) {
	dirA, _ := seedDir(t, 20)
	dirB, _ := seedDir(t, 20)
	dirC, _ := seedDir(t, 20)
	// Each 20-entry snapshot costs 20*(6+24) = 600 bytes; room for two.
	store, _ := testBrowseStore(browseLimits{maxEntries: 1000, maxBytes: 1300, idleTTL: time.Minute})
	pctx := snapCtx(store, "p", dirA, dirB, dirC)

	a := mustSnapPage(t, pctx, snapReq(dirA, "", 0, 5))
	b := mustSnapPage(t, pctx, snapReq(dirB, "", 0, 5))
	mustSnapPage(t, pctx, snapReq(dirA, a.Snapshot, 5, 5)) // A is now the most recent
	c := mustSnapPage(t, pctx, snapReq(dirC, "", 0, 5))
	if store.byID[b.Snapshot] != nil || store.byID[a.Snapshot] == nil || store.byID[c.Snapshot] == nil {
		t.Fatal("LRU did not evict B")
	}
	if store.bytes > 1300 {
		t.Fatalf("store holds %d bytes, cap 1300", store.bytes)
	}
	builds := store.builds
	again := mustSnapPage(t, pctx, snapReq(dirB, b.Snapshot, 5, 5))
	if again.Snapshot == b.Snapshot || again.Offset != 5 || len(again.Entries) != 5 || store.builds != builds+1 {
		t.Fatalf("evicted id not rebuilt: %+v", again)
	}
}

// A snapshot idle past the TTL is dropped (by the next request or the
// janitor) and its id rebuilt transparently.
func TestBrowseSnapshot_IdleExpiry(t *testing.T) {
	dir, _ := seedDir(t, 10)
	store, clock := testBrowseStore(defaultTestLimits())
	pctx := snapCtx(store, "p", dir)
	first := mustSnapPage(t, pctx, snapReq(dir, "", 0, 5))

	clock.t = clock.t.Add(30 * time.Second)
	if p := mustSnapPage(t, pctx, snapReq(dir, first.Snapshot, 5, 5)); p.Snapshot != first.Snapshot {
		t.Fatal("snapshot expired while in use")
	}
	clock.t = clock.t.Add(61 * time.Second)
	store.janitorTick()
	if store.len() != 0 {
		t.Fatal("janitor kept an idle snapshot")
	}
	p := mustSnapPage(t, pctx, snapReq(dir, first.Snapshot, 5, 5))
	if p.Snapshot == first.Snapshot || p.TakenAtUnixNano != clock.t.UnixNano() || len(p.Entries) != 5 {
		t.Fatalf("expired id not rebuilt: %+v", p)
	}
	store.mu.Lock()
	if store.janitor != nil {
		store.janitor.Stop()
	}
	store.mu.Unlock()
}

// A snapshot serves only the plugin, path and allowlist it was built
// for: its id under another scope is treated as unknown, and the new
// path gets the usual allowlist check.
func TestBrowseSnapshot_PermissionScoping(t *testing.T) {
	dir, _ := seedDir(t, 10)
	other, _ := seedDir(t, 3)
	store, _ := testBrowseStore(defaultTestLimits())
	owner := snapCtx(store, "owner", dir, other)
	snap := mustSnapPage(t, owner, snapReq(dir, "", 0, 100))

	// Another plugin presenting the id gets its own snapshot.
	thief := snapCtx(store, "thief", dir)
	if p := mustSnapPage(t, thief, snapReq(dir, snap.Snapshot, 0, 100)); p.Snapshot == snap.Snapshot {
		t.Fatal("another plugin was served the snapshot")
	}
	// The same plugin with the id on another path reads that path.
	if p := mustSnapPage(t, owner, snapReq(other, snap.Snapshot, 0, 100)); p.Snapshot == snap.Snapshot || p.Total != 3 {
		t.Fatalf("id reused across paths: %+v", p)
	}
	// A narrower allowlist does not reuse a snapshot built under a wider one.
	narrow := snapCtx(store, "owner", dir)
	if p := mustSnapPage(t, narrow, snapReq(dir, snap.Snapshot, 0, 100)); p.Snapshot == snap.Snapshot {
		t.Fatal("snapshot reused under another allowlist")
	}
	// And a path outside the allowlist is refused, id or not.
	outside := snapCtx(store, "owner", other)
	if _, err := outside.snapshotPage(snapReq(dir, snap.Snapshot, 0, 100)); err == nil ||
		!strings.Contains(err.Error(), "capability_denied") {
		t.Fatalf("outside allowlist: err = %v", err)
	}
	if _, err := outside.snapshotPage(snapReq("relative", "", 0, 1)); err == nil {
		t.Fatal("relative path accepted")
	}
}

// The snapshot request goes through the host function's envelope.
func TestBrowseSnapshot_Envelope(t *testing.T) {
	dir, _ := seedDir(t, 3)
	store, _ := testBrowseStore(defaultTestLimits())
	env := snapCtx(store, "p", dir).listdirPageEnvelope(snapReq(dir, "", 0, 2))
	if !env.Ok {
		t.Fatalf("envelope error: %s", env.Error)
	}
	var page map[string]any
	if err := json.Unmarshal(env.Data, &page); err != nil {
		t.Fatal(err)
	}
	if page["order"] != "snapshot" || page["total"] != float64(3) || page["has_more"] != true || page["snapshot"] == "" {
		t.Fatalf("page = %v", page)
	}
	bad := snapReq(dir, "", 0, 2)
	bad.Sort = "nope"
	if env := snapCtx(store, "p", dir).listdirPageEnvelope(bad); env.Ok {
		t.Fatal("invalid sort accepted")
	}
}

func TestNaturalCompare(t *testing.T) {
	names := []string{"f10", "F2", "f2", "f01", "a", "B", "f1", "file", "f002", "z9", "z10a", ""}
	sort.Slice(names, func(i, j int) bool { return naturalCompare(names[i], names[j]) < 0 })
	// Numerically equal names fall back to byte order.
	want := []string{"", "a", "B", "f01", "f1", "F2", "f002", "f2", "f10", "file", "z9", "z10a"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("natural order = %q, want %q", names, want)
	}
	for _, n := range names {
		if naturalCompare(n, n) != 0 {
			t.Fatalf("%q != itself", n)
		}
	}
}

// A 20k-entry directory paged 500 at a time reads the directory once.
func TestBrowseSnapshot_PagesAreO1Reads(t *testing.T) {
	if testing.Short() {
		t.Skip("creates 20k files")
	}
	dir, names := seedDir(t, 20_000)
	store, _ := testBrowseStore(browseLimits{maxEntries: browseMaxEntries, maxBytes: browseMaxBytes, idleTTL: time.Minute})
	pctx := snapCtx(store, "p", dir)
	id := ""
	var got []string
	for off := 0; ; off += 500 {
		p := mustSnapPage(t, pctx, snapReq(dir, id, off, 500))
		id = p.Snapshot
		got = append(got, snapNames(p)...)
		if !p.HasMore {
			break
		}
	}
	if !reflect.DeepEqual(got, names) || store.builds != 1 {
		t.Fatalf("walk got %d entries with %d builds", len(got), store.builds)
	}
}
