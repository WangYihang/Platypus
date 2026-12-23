package plugin

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// seedDir creates n empty files named f00000.. in a fresh temp dir and
// returns the dir plus the names in sorted order.
func seedDir(t *testing.T, n int) (string, []string) {
	t.Helper()
	dir := t.TempDir()
	names := make([]string, 0, n)
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("f%05d", i)
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	return dir, names
}

func pageNames(p fsListdirPage) []string {
	out := make([]string, 0, len(p.Entries))
	for _, e := range p.Entries {
		out = append(out, e.Name)
	}
	return out
}

// walkAll pages through dir and returns every name plus the page count.
func walkAll(t *testing.T, dir string, limit int) ([]string, int) {
	t.Helper()
	var all []string
	cursor := ""
	pages := 0
	for {
		p, err := listDirPageAt(dir, cursor, limit)
		if err != nil {
			t.Fatalf("page %d: %v", pages, err)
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

func TestListDirPage_FirstMiddleLast(t *testing.T) {
	dir, names := seedDir(t, 25)

	first, err := listDirPageAt(dir, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if got := pageNames(first); !reflect.DeepEqual(got, names[:10]) {
		t.Fatalf("first page = %v, want %v", got, names[:10])
	}
	if first.NextCursor == "" {
		t.Fatal("first page: empty next_cursor with more entries left")
	}

	middle, err := listDirPageAt(dir, first.NextCursor, 10)
	if err != nil {
		t.Fatal(err)
	}
	if got := pageNames(middle); !reflect.DeepEqual(got, names[10:20]) {
		t.Fatalf("middle page = %v, want %v", got, names[10:20])
	}
	if middle.NextCursor == "" {
		t.Fatal("middle page: empty next_cursor")
	}

	last, err := listDirPageAt(dir, middle.NextCursor, 10)
	if err != nil {
		t.Fatal(err)
	}
	if got := pageNames(last); !reflect.DeepEqual(got, names[20:]) {
		t.Fatalf("last page = %v, want %v", got, names[20:])
	}
	if last.NextCursor != "" {
		t.Fatalf("last page: next_cursor = %q, want empty", last.NextCursor)
	}
}

func TestListDirPage_ExactMultipleEndsWithoutEmptyPage(t *testing.T) {
	dir, names := seedDir(t, 20)
	got, pages := walkAll(t, dir, 10)
	if !reflect.DeepEqual(got, names) {
		t.Fatalf("walk = %v, want %v", got, names)
	}
	if pages != 2 {
		t.Fatalf("pages = %d, want 2 (no trailing empty page)", pages)
	}
}

func TestListDirPage_EmptyDir(t *testing.T) {
	p, err := listDirPageAt(t.TempDir(), "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Entries) != 0 || p.NextCursor != "" {
		t.Fatalf("empty dir page = %+v", p)
	}
	if p.Entries == nil {
		t.Fatal("entries must encode as [] not null")
	}
}

func TestListDirPage_EntryFields(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "file"), []byte("hello"), 0o640); err != nil {
		t.Fatal(err)
	}
	p, err := listDirPageAt(dir, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Entries) != 2 {
		t.Fatalf("entries = %+v", p.Entries)
	}
	f, sub := p.Entries[0], p.Entries[1]
	if f.Name != "file" || f.IsDir || f.Size != 5 || f.Mode&0o777 != 0o640 || f.ModTime == 0 {
		t.Fatalf("file entry = %+v", f)
	}
	if sub.Name != "sub" || !sub.IsDir {
		t.Fatalf("dir entry = %+v", sub)
	}
}

// A cursor names a position in sorted order, so entries added or
// removed between pages neither repeat nor shift what remains.
func TestListDirPage_CursorStableAcrossAddDelete(t *testing.T) {
	dir, names := seedDir(t, 30)

	first, err := listDirPageAt(dir, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if got := pageNames(first); !reflect.DeepEqual(got, names[:10]) {
		t.Fatalf("first page = %v", got)
	}

	// Remove the entry the cursor points at, one already returned, and
	// one not yet returned. Add one before the cursor (must not appear)
	// and one after it (must appear in order).
	for _, n := range []string{names[9], names[3], names[15]} {
		if err := os.Remove(filepath.Join(dir, n)); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"f00004a", "f00012a"} {
		if err := os.WriteFile(filepath.Join(dir, n), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var rest []string
	cursor := first.NextCursor
	for cursor != "" {
		p, err := listDirPageAt(dir, cursor, 10)
		if err != nil {
			t.Fatal(err)
		}
		rest = append(rest, pageNames(p)...)
		cursor = p.NextCursor
	}

	var want []string
	want = append(want, names[10:13]...)
	want = append(want, "f00012a")
	want = append(want, names[13:15]...)
	want = append(want, names[16:]...)
	if !reflect.DeepEqual(rest, want) {
		t.Fatalf("after add/delete got %v\nwant %v", rest, want)
	}
	seen := map[string]bool{}
	for _, n := range append(pageNames(first), rest...) {
		if seen[n] {
			t.Fatalf("entry %q returned twice", n)
		}
		seen[n] = true
	}
}

func TestListDirPage_LimitClamping(t *testing.T) {
	cases := []struct{ in, want int }{
		{-5, listdirDefaultLimit},
		{0, listdirDefaultLimit},
		{1, 1},
		{listdirMaxLimit, listdirMaxLimit},
		{listdirMaxLimit + 1, listdirMaxLimit},
		{1 << 30, listdirMaxLimit},
	}
	for _, c := range cases {
		if got := clampListdirLimit(c.in); got != c.want {
			t.Errorf("clampListdirLimit(%d) = %d, want %d", c.in, got, c.want)
		}
	}

	dir, names := seedDir(t, listdirDefaultLimit+5)
	p, err := listDirPageAt(dir, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Entries) != listdirDefaultLimit || p.NextCursor == "" {
		t.Fatalf("default limit: %d entries, cursor %q", len(p.Entries), p.NextCursor)
	}
	p, err = listDirPageAt(dir, "", 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := pageNames(p); !reflect.DeepEqual(got, names[:1]) {
		t.Fatalf("limit 1 = %v", got)
	}
}

// A directory larger than the hard maximum is readable in full, one
// clamped page at a time, and no page exceeds the maximum.
func TestListDirPage_LargerThanHardMax(t *testing.T) {
	if testing.Short() {
		t.Skip("creates >10k files")
	}
	n := listdirMaxLimit*2 + 123
	dir, names := seedDir(t, n)

	var all []string
	cursor := ""
	pages := 0
	for {
		p, err := listDirPageAt(dir, cursor, listdirMaxLimit*5)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Entries) > listdirMaxLimit {
			t.Fatalf("page %d has %d entries, over the %d max", pages, len(p.Entries), listdirMaxLimit)
		}
		pages++
		all = append(all, pageNames(p)...)
		if p.NextCursor == "" {
			break
		}
		cursor = p.NextCursor
	}
	if pages != 3 {
		t.Fatalf("pages = %d, want 3", pages)
	}
	if !reflect.DeepEqual(all, names) {
		t.Fatalf("walked %d names, want %d in order", len(all), len(names))
	}
}

func TestReadDirPage_SortedAcrossReadBatches(t *testing.T) {
	// More entries than one ReadDir batch, created in reverse so on-disk
	// order is unlikely to be sorted.
	dir := t.TempDir()
	n := listdirReadBatch*3 + 7
	var names []string
	for i := n - 1; i >= 0; i-- {
		name := fmt.Sprintf("e%05d", i)
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	sort.Strings(names)
	got, pages := walkAll(t, dir, 100)
	if !reflect.DeepEqual(got, names) {
		t.Fatal("walk not in sorted order or incomplete")
	}
	if want := (n + 99) / 100; pages != want {
		t.Fatalf("pages = %d, want %d", pages, want)
	}
}

func TestListDirPage_InvalidCursor(t *testing.T) {
	dir, _ := seedDir(t, 3)
	for _, c := range []string{"!!!", encodeListdirCursor("")[:2], "djE"} {
		if _, err := listDirPageAt(dir, c, 10); err == nil || !strings.Contains(err.Error(), "invalid_cursor") {
			t.Errorf("cursor %q: err = %v, want invalid_cursor", c, err)
		}
	}
	name, err := decodeListdirCursor(encodeListdirCursor("a/b ü\x00"))
	if err != nil || name != "a/b ü\x00" {
		t.Fatalf("round trip = %q, %v", name, err)
	}
}

func TestListDirPage_MissingDir(t *testing.T) {
	_, err := listDirPageAt(filepath.Join(t.TempDir(), "nope"), "", 0)
	if err == nil || !strings.Contains(err.Error(), "no such file or directory") {
		t.Fatalf("err = %v, want readdir ENOENT", err)
	}
}

// listDirPageAt opens dir and returns one name-order page of it.
func listDirPageAt(dir, cursor string, limit int) (fsListdirPage, error) {
	pctx := &pluginCtx{manifest: &pluginbundle.Manifest{
		Capabilities: pluginbundle.ManifestCapabilities{FSRead: &pluginbundle.CapFSReadSpec{Paths: []string{dir}}},
	}}
	return pctx.namePage(dir, cursor, limit)
}
