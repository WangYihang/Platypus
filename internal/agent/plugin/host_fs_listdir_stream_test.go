package plugin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

func streamCtxFor(paths ...string) *pluginCtx {
	return &pluginCtx{manifest: &pluginbundle.Manifest{
		Capabilities: pluginbundle.ManifestCapabilities{FSRead: &pluginbundle.CapFSReadSpec{Paths: paths}},
	}}
}

func fsReq(path, cursor string, limit int) fsListdirPageRequest {
	return fsListdirPageRequest{Path: path, Cursor: cursor, Limit: limit, Order: listdirOrderFS}
}

// streamWalk pages through dir in filesystem order inside the current
// call scope and returns every name and the page count.
func streamWalk(t *testing.T, pctx *pluginCtx, dir string, limit int) ([]string, int) {
	t.Helper()
	var all []string
	cursor := ""
	pages := 0
	for {
		p, err := pctx.listdirPage(fsReq(dir, cursor, limit))
		if err != nil {
			t.Fatalf("page %d: %v", pages, err)
		}
		if p.Order != listdirOrderFS {
			t.Fatalf("page %d order = %q, want fs", pages, p.Order)
		}
		pages++
		all = append(all, pageNames(p)...)
		if p.NextCursor == "" {
			return all, pages
		}
		cursor = p.NextCursor
		if pages > 100_000 {
			t.Fatal("paging did not terminate")
		}
	}
}

// A full walk in filesystem order returns every entry exactly once and
// reads each from the kernel once: O(n), however small the pages.
func TestListdirStream_FullWalkSeesEveryEntryOnce(t *testing.T) {
	n := 3*listdirReadBatch + 17
	dir, names := seedDir(t, n)
	pctx := streamCtxFor(dir)
	defer pctx.beginCall()()

	got, pages := streamWalk(t, pctx, dir, 100)
	if pages != (n+99)/100 {
		t.Fatalf("pages = %d, want %d", pages, (n+99)/100)
	}
	sorted := append([]string(nil), got...)
	sort.Strings(sorted)
	if fmt.Sprint(sorted) != fmt.Sprint(names) {
		t.Fatalf("walk returned %d names (want %d), duplicates or gaps", len(got), n)
	}
	if read := pctx.dirStreams.entriesRead; read != uint64(n) {
		t.Fatalf("read %d entries from the kernel for %d entries, want exactly n", read, n)
	}
	if c := pctx.dirStreams.openCount(); c != 0 {
		t.Fatalf("%d handles open after the walk reached the end", c)
	}
}

func TestListdirStream_EmptyAndExactPage(t *testing.T) {
	empty := t.TempDir()
	exact, _ := seedDir(t, 10)
	pctx := streamCtxFor(empty, exact)
	defer pctx.beginCall()()

	p, err := pctx.listdirPage(fsReq(empty, "", 10))
	if err != nil || len(p.Entries) != 0 || p.NextCursor != "" {
		t.Fatalf("empty dir: %+v, %v", p, err)
	}
	// Exactly one page: the look-ahead finds the end, so no cursor and
	// no trailing empty page.
	p, err = pctx.listdirPage(fsReq(exact, "", 10))
	if err != nil || len(p.Entries) != 10 || p.NextCursor != "" {
		t.Fatalf("exact page: %d entries, cursor %q, %v", len(p.Entries), p.NextCursor, err)
	}
	if c := pctx.dirStreams.openCount(); c != 0 {
		t.Fatalf("%d handles open", c)
	}
}

func TestListdirStream_EntryFields(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "f"), []byte("abc"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "d"), 0o750); err != nil {
		t.Fatal(err)
	}
	pctx := streamCtxFor(dir)
	defer pctx.beginCall()()
	p, err := pctx.listdirPage(fsReq(dir, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]fsListEntry{}
	for _, e := range p.Entries {
		byName[e.Name] = e
	}
	if f := byName["f"]; f.IsDir || f.Size != 3 || f.Mode&0o777 != 0o640 {
		t.Fatalf("f = %+v", f)
	}
	if d := byName["d"]; !d.IsDir {
		t.Fatalf("d = %+v", d)
	}
}

// openPartial opens a stream on dir and reads one page of size 1, so
// the handle stays open. Returns the cursor.
func openPartial(t *testing.T, pctx *pluginCtx, dir string) string {
	t.Helper()
	p, err := pctx.listdirPage(fsReq(dir, "", 1))
	if err != nil {
		t.Fatal(err)
	}
	if p.NextCursor == "" {
		t.Fatal("expected a cursor")
	}
	return p.NextCursor
}

func openFiles(pctx *pluginCtx) []*os.File {
	pctx.dirStreams.mu.Lock()
	defer pctx.dirStreams.mu.Unlock()
	var out []*os.File
	for _, s := range pctx.dirStreams.open {
		out = append(out, s.dir.f)
	}
	return out
}

func assertClosed(t *testing.T, files []*os.File) {
	t.Helper()
	if len(files) == 0 {
		t.Fatal("no handles were open")
	}
	for _, f := range files {
		if _, err := f.Stat(); !errors.Is(err, os.ErrClosed) {
			t.Fatalf("handle still open: %v", err)
		}
	}
}

// Handles close when the call ends, whichever way it ends.
func TestListdirStream_HandlesClosedAtCallEnd(t *testing.T) {
	dir, _ := seedDir(t, 5)
	cases := map[string]func(ctx context.Context) ([]byte, error){
		"return": func(context.Context) ([]byte, error) { return []byte("ok"), nil },
		"error":  func(context.Context) ([]byte, error) { return nil, errors.New("boom") },
		"timeout": func(ctx context.Context) ([]byte, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
		"panic": func(context.Context) ([]byte, error) { panic("trap") },
	}
	for name, finish := range cases {
		t.Run(name, func(t *testing.T) {
			pctx := streamCtxFor(dir)
			var files []*os.File
			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
			defer cancel()
			func() {
				defer func() { _ = recover() }()
				_, _ = callWasm(ctx, pctx, func(ctx context.Context) ([]byte, error) {
					openPartial(t, pctx, dir)
					openPartial(t, pctx, dir)
					files = openFiles(pctx)
					return finish(ctx)
				})
			}()
			if c := pctx.dirStreams.openCount(); c != 0 {
				t.Fatalf("%d handles open after the call", c)
			}
			assertClosed(t, files)
		})
	}
}

// A read error mid-stream closes that handle.
func TestListdirStream_ErrorClosesHandle(t *testing.T) {
	dir, _ := seedDir(t, 5)
	pctx := streamCtxFor(dir)
	defer pctx.beginCall()()
	cursor := openPartial(t, pctx, dir)
	files := openFiles(pctx)
	_ = files[0].Close() // the next ReadDir fails
	if _, err := pctx.listdirPage(fsReq(dir, cursor, 1)); err == nil {
		t.Fatal("expected a readdir error")
	}
	if c := pctx.dirStreams.openCount(); c != 0 {
		t.Fatalf("%d handles open after an error", c)
	}
}

func TestListdirStream_HandleCap(t *testing.T) {
	dir, _ := seedDir(t, 3)
	pctx := streamCtxFor(dir)
	defer pctx.beginCall()()
	cursors := make([]string, 0, listdirMaxOpenStreams)
	for i := 0; i < listdirMaxOpenStreams; i++ {
		cursors = append(cursors, openPartial(t, pctx, dir))
	}
	_, err := pctx.listdirPage(fsReq(dir, "", 1))
	if err == nil || !strings.Contains(err.Error(), "too_many_open_listings") {
		t.Fatalf("over the cap: err = %v", err)
	}
	// Continuing an open stream still works at the cap.
	if _, err := pctx.listdirPage(fsReq(dir, cursors[0], 1)); err != nil {
		t.Fatalf("continue at cap: %v", err)
	}
	// Releasing one makes room.
	rel := fsReq(dir, cursors[1], 0)
	rel.Close = true
	if p, err := pctx.listdirPage(rel); err != nil || len(p.Entries) != 0 || p.NextCursor != "" {
		t.Fatalf("close: %+v, %v", p, err)
	}
	if _, err := pctx.listdirPage(fsReq(dir, cursors[1], 1)); err == nil {
		t.Fatal("a released cursor must be rejected")
	}
	openPartial(t, pctx, dir)
	// Closing an exhausted or unknown handle is fine.
	if _, err := pctx.listdirPage(rel); err != nil {
		t.Fatalf("second close: %v", err)
	}
}

func TestListdirStream_CursorFromAnotherCallRejected(t *testing.T) {
	dir, _ := seedDir(t, 5)
	pctx := streamCtxFor(dir)
	end := pctx.beginCall()
	cursor := openPartial(t, pctx, dir)
	end()

	defer pctx.beginCall()()
	_, err := pctx.listdirPage(fsReq(dir, cursor, 1))
	if err == nil || !strings.Contains(err.Error(), "invalid_cursor") {
		t.Fatalf("stale cursor: err = %v", err)
	}
	// Another plugin's call never shares an id with this one.
	other := streamCtxFor(dir)
	defer other.beginCall()()
	fresh := openPartial(t, pctx, dir)
	if _, err := other.listdirPage(fsReq(dir, fresh, 1)); err == nil || !strings.Contains(err.Error(), "invalid_cursor") {
		t.Fatalf("cross-plugin cursor: err = %v", err)
	}
	// A name-order cursor is not a stream cursor.
	if _, err := pctx.listdirPage(fsReq(dir, encodeListdirCursor("f00001"), 1)); err == nil {
		t.Fatal("name cursor accepted in fs order")
	}
	// Nor the other way round.
	if _, err := pctx.listdirPage(fsListdirPageRequest{Path: dir, Cursor: fresh, Limit: 1}); err == nil {
		t.Fatal("stream cursor accepted in name order")
	}
}

func TestListdirStream_PathMismatchRejected(t *testing.T) {
	root := t.TempDir()
	a := filepath.Join(root, "a")
	b := filepath.Join(root, "b")
	for _, d := range []string{a, b} {
		for i := 0; i < 3; i++ {
			mustMkFile(t, filepath.Join(d, fmt.Sprintf("f%d", i)))
		}
	}
	pctx := streamCtxFor(root)
	defer pctx.beginCall()()
	cursor := openPartial(t, pctx, a)
	_, err := pctx.listdirPage(fsReq(b, cursor, 1))
	if err == nil || !strings.Contains(err.Error(), "path mismatch") {
		t.Fatalf("err = %v", err)
	}
}

func mustMkFile(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Name order is unchanged, and a request for fs order outside a
// dispatched call (no scope to close a handle in) gets name order.
func TestListdirStream_NameOrderUnchanged(t *testing.T) {
	dir, names := seedDir(t, 25)
	pctx := streamCtxFor(dir)

	p, err := pctx.listdirPage(fsListdirPageRequest{Path: dir, Limit: 10})
	if err != nil || p.Order != "" || fmt.Sprint(pageNames(p)) != fmt.Sprint(names[:10]) {
		t.Fatalf("name order: %+v, %v", p, err)
	}
	if p.NextCursor != encodeListdirCursor(names[9]) {
		t.Fatalf("cursor = %q", p.NextCursor)
	}
	p, err = pctx.listdirPage(fsReq(dir, "", 10))
	if err != nil || p.Order != "" || fmt.Sprint(pageNames(p)) != fmt.Sprint(names[:10]) {
		t.Fatalf("fs outside a call: %+v, %v", p, err)
	}

	defer pctx.beginCall()()
	got, _ := walkAll(t, dir, 7)
	if fmt.Sprint(got) != fmt.Sprint(names) {
		t.Fatal("name-order walk changed inside a call")
	}
}

// Permission checks are those of name order.
func TestListdirStream_PermissionChecks(t *testing.T) {
	root := t.TempDir()
	allowed := filepath.Join(root, "allowed")
	outside := filepath.Join(root, "outside")
	mustMkFile(t, filepath.Join(allowed, "x"))
	mustMkFile(t, filepath.Join(outside, "secret"))
	link := filepath.Join(allowed, "leak")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	pctx := streamCtxFor(allowed)
	defer pctx.beginCall()()
	for path, want := range map[string]string{
		outside:    "path_not_in_allowlist",
		link:       "path_not_in_allowlist",
		"relative": "path_not_absolute",
	} {
		_, err := pctx.listdirPage(fsReq(path, "", 10))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", path, err, want)
		}
	}
	none := &pluginCtx{manifest: &pluginbundle.Manifest{}}
	defer none.beginCall()()
	if _, err := none.listdirPage(fsReq(allowed, "", 10)); err == nil || !strings.Contains(err.Error(), "capability_denied") {
		t.Errorf("no fs.read spec: err = %v", err)
	}
	if c := pctx.dirStreams.openCount(); c != 0 {
		t.Fatalf("a denied request left %d handles open", c)
	}
}

// BenchmarkListdirWalk compares a full walk in name order (each page
// re-reads the directory) with one in filesystem order.
func BenchmarkListdirWalk(b *testing.B) {
	const n, limit = 20_000, 1_000
	dir := b.TempDir()
	for i := 0; i < n; i++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%05d", i)), nil, 0o600); err != nil {
			b.Fatal(err)
		}
	}
	pctx := streamCtxFor(dir)
	for _, order := range []string{"", listdirOrderFS} {
		name := "name"
		if order != "" {
			name = order
		}
		b.Run(name, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				end := pctx.beginCall()
				cursor, seen := "", 0
				for {
					p, err := pctx.listdirPage(fsListdirPageRequest{Path: dir, Cursor: cursor, Limit: limit, Order: order})
					if err != nil {
						b.Fatal(err)
					}
					seen += len(p.Entries)
					if p.NextCursor == "" {
						break
					}
					cursor = p.NextCursor
				}
				end()
				if seen != n {
					b.Fatalf("saw %d of %d", seen, n)
				}
			}
		})
	}
}
