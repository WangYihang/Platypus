package plugin

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// fsAtFixture is allowed/ (granted for reading and writing) next to
// other/ (not granted), both resolved.
type fsAtFixture struct {
	allowed, other string
	pctx           *pluginCtx
}

func newFSAtFixture(t *testing.T) fsAtFixture {
	t.Helper()
	allowed, other := mustEval(t, t.TempDir()), mustEval(t, t.TempDir())
	return fsAtFixture{allowed: allowed, other: other, pctx: rwCtx(allowed)}
}

func rwCtx(paths ...string) *pluginCtx {
	return &pluginCtx{
		granted: map[pluginbundle.CapabilityID]bool{pluginbundle.CapFSRead: true, pluginbundle.CapFSWrite: true},
		manifest: &pluginbundle.Manifest{Capabilities: pluginbundle.ManifestCapabilities{
			FSRead:  &pluginbundle.CapFSReadSpec{Paths: paths},
			FSWrite: &pluginbundle.CapFSWriteSpec{Paths: paths},
		}},
	}
}

func seed(t *testing.T, path, data string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func symlink(t *testing.T, target, path string) string {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("symlink unsupported on this platform: %v", err)
	}
	return path
}

func readAll(t *testing.T, f *os.File, err error) string {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func wantContents(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Errorf("%s = %q, %v; want %q", path, got, err, want)
	}
}

func TestOpenFSRead(t *testing.T) {
	f := newFSAtFixture(t)
	file := seed(t, filepath.Join(f.allowed, "f"), "hi")
	in := symlink(t, file, filepath.Join(f.allowed, "in"))
	symlink(t, f.other, filepath.Join(f.allowed, "dirlink"))
	dangling := symlink(t, filepath.Join(f.other, "gone"), filepath.Join(f.allowed, "dangling"))

	for _, p := range []string{file, in} {
		got, err := f.pctx.openFSRead(p)
		if s := readAll(t, got, err); s != "hi" {
			t.Errorf("read %s = %q", p, s)
		}
	}
	// Whatever does not resolve is missing, not denied, and the target
	// of a link is not named.
	for _, p := range []string{
		filepath.Join(f.allowed, "missing"),
		filepath.Join(f.allowed, "a", "b"),
		filepath.Join(f.allowed, "dirlink", "missing"),
		dangling,
	} {
		_, err := f.pctx.openFSRead(p)
		if !errors.Is(err, fs.ErrNotExist) || !strings.HasPrefix(err.Error(), "open: ") || strings.Contains(err.Error(), f.other) {
			t.Errorf("read %s: %v, want not exist", p, err)
		}
		if _, _, err := f.pctx.openFSDir(p); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("list %s: %v, want not exist", p, err)
		}
	}
	if _, err := f.pctx.openFSRead(filepath.Join(f.other, "missing")); err == nil || !strings.Contains(err.Error(), "path_not_in_allowlist") {
		t.Errorf("missing file outside: %v", err)
	}
}

// Stat reports the target of a link, and a link that does not resolve
// itself; only its name has to be in the allowlist for that.
func TestStatFS(t *testing.T) {
	f := newFSAtFixture(t)
	file := seed(t, filepath.Join(f.allowed, "f"), "hi")
	in := symlink(t, file, filepath.Join(f.allowed, "in"))
	dangling := symlink(t, "gone", filepath.Join(f.allowed, "dangling"))
	symlink(t, "gone", filepath.Join(f.other, "dangling"))
	symlink(t, f.other, filepath.Join(f.allowed, "dirlink"))

	if st, err := f.pctx.statFS(in); err != nil || st.Name() != "f" || st.Size() != 2 || !st.Mode().IsRegular() {
		t.Errorf("stat in = %v, %v", st, err)
	}
	if st, err := f.pctx.statFS(dangling); err != nil || st.Name() != "dangling" || st.Mode()&fs.ModeSymlink == 0 {
		t.Errorf("stat dangling = %v, %v", st, err)
	}
	for _, p := range []string{"missing", filepath.Join("dirlink", "dangling")} {
		if st, err := f.pctx.statFS(filepath.Join(f.allowed, p)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("stat %s = %v, %v; want not exist", p, st, err)
		}
	}
	root := rwCtx(string(filepath.Separator))
	if st, err := root.statFS(string(filepath.Separator)); err != nil || !st.IsDir() {
		t.Errorf("stat / = %v, %v", st, err)
	}
}

// Stat and listings name the target of a link they report.
func TestFSEntry_LinkTarget(t *testing.T) {
	f := newFSAtFixture(t)
	p := symlink(t, "gone", filepath.Join(f.allowed, "l"))
	if e, err := f.pctx.statEntry(p); err != nil || !e.IsLink || e.LinkTarget != "gone" {
		t.Errorf("stat = %+v, %v", e, err)
	}
	page, err := listDirPageAt(f.allowed, "", 0)
	if err != nil || len(page.Entries) != 1 || !page.Entries[0].IsLink || page.Entries[0].LinkTarget != "gone" {
		t.Errorf("list = %+v, %v", page, err)
	}
}

// The functions act on the path that was checked, also when the tree has
// changed since. The check's result is passed on by hand, which is what the
// host functions do.
func TestChecked_TreeChanges(t *testing.T) {
	type op struct {
		name  string
		write bool
		do    func(path string, allow allowFunc) error
	}
	ops := []op{
		{"open", false, func(p string, _ allowFunc) error {
			f, err := rwCtx(filepath.Dir(filepath.Dir(p))).openFSRead(p)
			if err == nil {
				f.Close()
			}
			return err
		}},
		{"create", true, func(p string, a allowFunc) error {
			f, err := createFileChecked(p, true, 0o600, a)
			if err == nil {
				f.Close()
			}
			return err
		}},
		{"chmod", true, func(p string, a allowFunc) error { return chmodChecked(p, 0o777, a) }},
	}
	inParentOnly := []op{
		{"stat", false, func(p string, a allowFunc) error { _, err := lstatChecked(p, a); return err }},
		{"readlink", false, func(p string, a allowFunc) error { _, err := readlinkChecked(p, a); return err }},
		{"mkdir", true, func(p string, a allowFunc) error { return mkdirChecked(p+"d", 0o755, false, a) }},
		{"mkdirs", true, func(p string, a allowFunc) error { return mkdirChecked(filepath.Join(p+"d", "e"), 0o755, true, a) }},
		{"remove", true, func(p string, a allowFunc) error { return removeChecked(p, false, a) }},
		{"remove all", true, func(p string, a allowFunc) error { return removeChecked(p, true, a) }},
		{"rename", true, func(p string, a allowFunc) error { return renameChecked(p, p+"2", a) }},
	}
	run := func(o op, where string, change func(t *testing.T, f fsAtFixture, sub string)) {
		t.Run(o.name+" "+where, func(t *testing.T) {
			f := newFSAtFixture(t)
			sub := filepath.Join(f.allowed, "sub")
			if err := os.Mkdir(sub, 0o755); err != nil {
				t.Fatal(err)
			}
			path := seed(t, filepath.Join(sub, "f"), "inside")
			outside := seed(t, filepath.Join(f.other, "f"), "outside")
			before, err := os.Stat(outside)
			if err != nil {
				t.Fatal(err)
			}
			check, allow := f.pctx.checkFSReadPath, allowFunc(f.pctx.fsReadAllowed)
			if o.write {
				check, allow = f.pctx.checkFSWritePath, f.pctx.fsWriteAllowed
			}
			resolved, err := check(path)
			if err != nil {
				t.Fatal(err)
			}
			change(t, f, sub)
			if err := o.do(resolved, allow); err == nil {
				t.Error("acted on another file")
			}
			wantContents(t, outside, "outside")
			if after, err := os.Stat(outside); err != nil || after.Mode() != before.Mode() {
				t.Errorf("mode of the outside file changed: %v, %v", after, err)
			}
			if entries, _ := os.ReadDir(f.other); len(entries) != 1 {
				t.Errorf("other/ changed: %v", entries)
			}
		})
	}
	file := func(t *testing.T, f fsAtFixture, sub string) {
		if err := os.Remove(filepath.Join(sub, "f")); err != nil {
			t.Fatal(err)
		}
		symlink(t, filepath.Join(f.other, "f"), filepath.Join(sub, "f"))
	}
	parent := func(t *testing.T, f fsAtFixture, sub string) {
		if err := os.RemoveAll(sub); err != nil {
			t.Fatal(err)
		}
		symlink(t, f.other, sub)
	}
	for _, o := range ops {
		run(o, "file changed", file)
		run(o, "directory changed", parent)
	}
	for _, o := range inParentOnly {
		run(o, "directory changed", parent)
	}
}

func TestOpenFSDir_TreeChanges(t *testing.T) {
	f := newFSAtFixture(t)
	sub := filepath.Join(f.allowed, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	seed(t, filepath.Join(sub, "f"), "inside")
	seed(t, filepath.Join(f.other, "f"), "outside, longer")
	resolved, err := f.pctx.checkFSReadPath(sub)
	if err != nil {
		t.Fatal(err)
	}
	d, _, err := f.pctx.openFSDir(resolved)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	// Replaced while it is open: entries still come from the directory
	// that was opened. Windows refuses the rename instead.
	if err := os.Rename(sub, sub+"-old"); err == nil {
		symlink(t, f.other, sub)
		if _, _, err := f.pctx.openFSDir(resolved); err == nil {
			t.Error("opened another directory")
		}
	}
	page, err := listDirPage(d, "", 0)
	if err != nil || len(page.Entries) != 1 || page.Entries[0].Size != int64(len("inside")) {
		t.Errorf("listing = %+v, %v", page, err)
	}
	if st, err := d.lstat("f"); err != nil || st.Size() != int64(len("inside")) {
		t.Errorf("lstat = %v, %v", st, err)
	}
}

// A link that does not resolve is not written through, but it can still
// be removed and renamed as a link.
func TestWrite_UnresolvedLink(t *testing.T) {
	f := newFSAtFixture(t)
	target := filepath.Join(f.other, "new")
	l := symlink(t, target, filepath.Join(f.allowed, "l"))
	resolved, err := f.pctx.checkFSWritePath(l)
	if err != nil {
		t.Fatal(err)
	}
	allow := f.pctx.fsWriteAllowed
	if file, err := createFileChecked(resolved, false, 0o600, allow); err == nil {
		file.Close()
		t.Error("created a file through the link")
	}
	if err := mkdirChecked(filepath.Join(resolved, "d"), 0o755, true, allow); err == nil {
		t.Error("created a directory through the link")
	}
	if err := chmodChecked(resolved, 0o755, allow); err == nil {
		t.Error("chmod through the link")
	}
	if _, err := os.Lstat(target); err == nil {
		t.Error("the link's target was created")
	}
	if err := renameChecked(resolved, l+"2", allow); err != nil {
		t.Error(err)
	}
	if err := removeChecked(l+"2", false, allow); err != nil {
		t.Error(err)
	}
}

func TestCheckedWrites(t *testing.T) {
	f := newFSAtFixture(t)
	allow := f.pctx.fsWriteAllowed
	write := func(path, data string, truncate bool) {
		t.Helper()
		file, err := createFileChecked(path, truncate, 0o600, allow)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.WriteString(data); err != nil {
			t.Fatal(err)
		}
		file.Close()
	}
	path := filepath.Join(f.allowed, "a", "b", "f")
	if err := mkdirChecked(filepath.Dir(path), 0o750, true, allow); err != nil {
		t.Fatal(err)
	}
	if err := mkdirChecked(filepath.Dir(path), 0o750, true, allow); err != nil {
		t.Errorf("mkdirs of an existing directory: %v", err)
	}
	if err := mkdirChecked(filepath.Dir(path), 0o750, false, allow); !errors.Is(err, fs.ErrExist) {
		t.Errorf("mkdir of an existing directory: %v", err)
	}
	write(path, "123456", true)
	write(path, "ab", false)
	wantContents(t, path, "ab3456")
	write(path, "c", true)
	wantContents(t, path, "c")
	if err := mkdirChecked(path, 0o750, true, allow); err == nil {
		t.Error("mkdirs over a file succeeded")
	}

	if err := chmodChecked(path, 0o444, allow); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o444 {
		t.Errorf("mode = %v", st.Mode())
	}
	if err := chmodChecked(path, 0o644, allow); err != nil {
		t.Fatal(err)
	}

	empty := filepath.Join(f.allowed, "empty")
	if err := mkdirChecked(empty, 0o755, false, allow); err != nil {
		t.Fatal(err)
	}
	if err := renameChecked(filepath.Join(f.allowed, "a"), empty, allow); err == nil {
		t.Error("rename replaced a directory")
	}
	moved := filepath.Join(f.allowed, "moved")
	if err := renameChecked(path, moved, allow); err != nil {
		t.Fatal(err)
	}
	wantContents(t, moved, "c")
	if err := removeChecked(moved, false, allow); err != nil {
		t.Fatal(err)
	}
	if err := removeChecked(moved, false, allow); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("remove of a missing file: %v", err)
	}
	if err := removeChecked(empty, false, allow); err != nil {
		t.Errorf("remove of an empty directory: %v", err)
	}

	// Recursive removal takes links with it and leaves their targets.
	keep := seed(t, filepath.Join(f.other, "keep"), "keep")
	seed(t, filepath.Join(f.allowed, "a", "b", "x"), "x")
	symlink(t, f.other, filepath.Join(f.allowed, "a", "b", "out"))
	if err := removeChecked(filepath.Join(f.allowed, "a"), false, allow); err == nil {
		t.Error("non-recursive remove of a full directory succeeded")
	}
	for range 2 { // the second finds nothing, which is fine
		if err := removeChecked(filepath.Join(f.allowed, "a"), true, allow); err != nil {
			t.Fatal(err)
		}
	}
	if err := removeChecked(filepath.Join(f.allowed, "no", "parent"), true, allow); err != nil {
		t.Errorf("recursive remove below a missing directory: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(f.allowed, "a")); err == nil {
		t.Error("a/ still exists")
	}
	wantContents(t, keep, "keep")
}

// checkFSReadPath is where findFSRead finds path.
func (pctx *pluginCtx) checkFSReadPath(path string) (string, error) {
	t, err := pctx.findFSRead(path)
	if err != nil {
		return "", err
	}
	defer t.close()
	return t.path, nil
}
