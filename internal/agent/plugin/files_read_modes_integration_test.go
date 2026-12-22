package plugin_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"golang.org/x/mod/semver"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/agent/plugin/bridge"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// modeFixture creates one entry per kind of mode, and returns the
// expected st_mode and the `ls -l` column of each.
func modeFixture(t *testing.T) (string, map[string]modeWant) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes are unix-only")
	}
	dir := t.TempDir()
	want := map[string]modeWant{
		"f644":   {0o100644, "-rw-r--r--"},
		"f755":   {0o100755, "-rwxr-xr-x"},
		"f600":   {0o100600, "-rw-------"},
		"f777":   {0o100777, "-rwxrwxrwx"},
		"f000":   {0o100000, "----------"},
		"suid":   {0o104755, "-rwsr-xr-x"},
		"dir":    {0o040750, "drwxr-x---"},
		"sticky": {0o041777, "drwxrwxrwt"},
	}
	for name, w := range want {
		path := filepath.Join(dir, name)
		if w.ls[0] == 'd' {
			mustMkdir(t, path)
		} else {
			mustWrite(t, path, []byte("x"))
		}
		mode := os.FileMode(w.mode & 0o777)
		if w.mode&0o4000 != 0 {
			mode |= os.ModeSetuid
		}
		if w.mode&0o1000 != 0 {
			mode |= os.ModeSticky
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	if runtime.GOOS == "linux" { // elsewhere a link's mode follows the umask
		if err := os.Symlink("f600", filepath.Join(dir, "link")); err != nil {
			t.Fatal(err)
		}
		want["link"] = modeWant{0o120777, "lrwxrwxrwx"}
	}
	for name, w := range want {
		out, err := exec.Command("ls", "-ld", filepath.Join(dir, name)).Output()
		if err != nil || len(out) < 10 || string(out[:10]) != w.ls {
			t.Fatalf("ls -ld %s = %q, %v; want %s", name, out, err, w.ls)
		}
	}
	return dir, want
}

type modeWant struct {
	mode uint32
	ls   string
}

func checkModes(t *testing.T, entries []*v2pb.FileEntry, want map[string]modeWant) {
	t.Helper()
	if len(entries) != len(want) {
		t.Errorf("%d entries, want %d", len(entries), len(want))
	}
	for _, e := range entries {
		if w := want[e.GetName()]; e.GetMode() != w.mode || !e.GetModeKnown() {
			t.Errorf("%s: mode %o known=%v, want %o (%s)", e.GetName(), e.GetMode(), e.GetModeKnown(), w.mode, w.ls)
		}
		if target := e.GetSymlinkTarget(); (e.GetName() == "link") != (target == "f600") {
			t.Errorf("%s: link target %q", e.GetName(), target)
		}
	}
}

// Listings and stat carry the modes `ls -l` shows, and links as links (#566).
func TestFilesRead_RealModes(t *testing.T) {
	reg := sourceSysFilesRead(t)
	dir, want := modeFixture(t)

	plain := bridge.ListDir(reg)(context.Background(), &v2pb.ListDirRequest{Path: dir})
	if plain.GetError() != "" {
		t.Fatal(plain.GetError())
	}
	checkModes(t, plain.GetEntries(), want)
	checkModes(t, mustBrowse(t, reg, &v2pb.ListDirRequest{Path: dir}).GetEntries(), want)
	checkModes(t, mustBrowse(t, reg, &v2pb.ListDirRequest{Path: dir, FsOrder: true}).GetEntries(), want)

	for name, w := range want {
		if name == "link" {
			w = want["f600"] // stat follows links
		}
		e := mustStat(t, reg, filepath.Join(dir, name))
		if e.GetMode() != w.mode || !e.GetModeKnown() {
			t.Errorf("stat %s: mode %o known=%v, want %o", name, e.GetMode(), e.GetModeKnown(), w.mode)
		}
	}
}

func mustStat(t *testing.T, reg *plugin.Registry, path string) *v2pb.FileEntry {
	t.Helper()
	resp := bridge.Stat(reg)(context.Background(), &v2pb.StatRequest{Path: path})
	if resp.GetError() != "" || resp.GetEntry() == nil {
		t.Fatalf("stat %s: %q", path, resp.GetError())
	}
	return resp.GetEntry()
}

// A sys-files-read from before #566 keeps working on this agent; it
// reports the type only and does not claim to know the permissions.
func TestFilesRead_OldPluginLeavesModesUnknown(t *testing.T) {
	if v := stagedVersion(t, "com.platypus.sys-files-read"); semver.Compare("v"+v, "v1.0.5") >= 0 {
		t.Skipf("the staged sys-files-read %s reports modes", v)
	}
	reg := installSysFilesRead(t)
	dir, want := modeFixture(t)
	entries := mustBrowse(t, reg, &v2pb.ListDirRequest{Path: dir}).GetEntries()
	if len(entries) != len(want) {
		t.Fatalf("%d entries, want %d", len(entries), len(want))
	}
	for _, e := range entries {
		if e.GetModeKnown() || e.GetMode()&0o7777 != 0 {
			t.Errorf("%s: mode %o known=%v", e.GetName(), e.GetMode(), e.GetModeKnown())
		}
	}
}
