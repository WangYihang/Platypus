package plugin_test

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/hostfacts/hostbackups"
	"github.com/WangYihang/Platypus/internal/inventory"
)

func newestFiles(t *testing.T, reg *plugin.Registry, paths ...string) []hostbackups.NewestFiles {
	t.Helper()
	checks := make([]map[string]string, len(paths))
	for i, p := range paths {
		checks[i] = map[string]string{"path": p}
	}
	var all []hostbackups.NewestFiles
	var page hostbackups.NewestFilesPage
	for cursor := ""; !page.Done; cursor = page.NextCursor {
		page = hostbackups.NewestFilesPage{}
		invokePluginJSON(t, reg, inventory.FilesPluginID, "newest_files", map[string]any{"checks": checks, "cursor": cursor}, &page)
		if !page.Done && page.NextCursor == cursor {
			t.Fatalf("the cursor stays at %q", cursor)
		}
		all = append(all, page.Items...)
	}
	if len(all) != len(paths) {
		t.Fatalf("%d answers to %d checks", len(all), len(paths))
	}
	return all
}

func TestNewestFiles_OnRealDirectories(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only fixture")
	}
	reg := sourceSysFilesRead(t)
	dir := t.TempDir()
	at := func(name string, size int, day int64) {
		t.Helper()
		path := filepath.Join(dir, name)
		mustWrite(t, path, make([]byte, size))
		when := time.Unix(day*86400, 0)
		if err := os.Chtimes(path, when, when); err != nil {
			t.Fatal(err)
		}
	}
	for day := int64(1); day <= 8; day++ {
		at(fmt.Sprintf("db/%d.gz", day), int(day), day)
	}
	at("sets/a/x.tar", 3, 30)
	at("sets/b/x.tar", 4, 40)
	mustMkdir(t, filepath.Join(dir, "rsync"))
	for link, target := range map[string]string{"db/latest.gz": "8.gz", "db/broken.gz": "none", "sets/latest": "b"} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	got := newestFiles(t, reg, dir+"/db/*.gz", dir+"/db/latest.gz", dir+"/db/broken.gz", dir+"/sets/*/x.tar",
		dir+"/sets/latest/*", dir+"/rsync", dir+"/none/*.gz")
	for i, want := range []string{
		"ok 8 files, 2 links, newest db/8.gz 8 bytes day 8, 6 in all",
		"ok 1 files, 0 links, newest db/latest.gz 8 bytes day 8, 1 in all",
		"ok 0 files, 0 links",
		"ok 2 files, 1 links, newest sets/b/x.tar 4 bytes day 40, 2 in all",
		"ok 1 files, 0 links, newest sets/latest/x.tar 4 bytes day 40, 1 in all",
		"ok 1 directories, 0 links",
		"missing 0 files, 0 links",
	} {
		c, what := got[i], "files"
		if c.IsDir {
			what = "directories"
		}
		text := fmt.Sprintf("%s %d %s, %d links", c.Status, c.Matched, what, c.Links)
		if len(c.Files) > 0 && !c.IsDir {
			name, _ := filepath.Rel(dir, c.Files[0].Path)
			text += fmt.Sprintf(", newest %s %d bytes day %d, %d in all", name, c.Files[0].Size, c.Files[0].MtimeUnix/86400, len(c.Files))
		}
		if text != want {
			t.Errorf("%s:\n got %s\nwant %s\n%+v", c.Path, text, want, c)
		}
	}
}

// A directory at the limit is read to its end, one over it is not checked.
func TestNewestFiles_LargeDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only fixture")
	}
	if testing.Short() {
		t.Skip("creates 100k files")
	}
	// Enough for one reading, not for three that keep what they read.
	reg := sourceSysFilesReadIn(t, 16)
	dir := t.TempDir()
	for i := range 100_000 {
		f, err := os.Create(filepath.Join(dir, fmt.Sprintf("%06d.gz", i)))
		if err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
	}
	newest := filepath.Join(dir, "050000.gz")
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(newest, later, later); err != nil {
		t.Fatal(err)
	}
	// The memory of the plugin must not grow with what is read in one call.
	start := time.Now()
	paths := make([]string, 3)
	for i := range paths {
		paths[i] = dir + "/*.gz"
	}
	for _, c := range newestFiles(t, reg, paths...) {
		if c.Status != hostbackups.NewestOK || c.Matched != 100_000 || c.Files[0].Path != newest {
			t.Fatalf("got %s %s, %d files, newest %+v", c.Status, c.Message, c.Matched, c.Files)
		}
	}
	t.Logf("%d directories in %s", len(paths), time.Since(start))
	mustWrite(t, filepath.Join(dir, "one-more"), nil)
	if c := newestFiles(t, reg, dir+"/*.gz")[0]; c.Status != hostbackups.NewestTooMany || c.Matched != 0 || len(c.Files) != 0 {
		t.Errorf("over the limit: %+v", c)
	}
}
