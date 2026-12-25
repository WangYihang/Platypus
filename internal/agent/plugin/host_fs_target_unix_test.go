//go:build !windows

package plugin

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

const (
	anna = 4201
	ben  = 4202
)

// testHome is a directory of anna, in one that the agent's user has.
type testHome struct {
	t         *testing.T
	top, anna string
	pctx      *pluginCtx
}

func newHome(t *testing.T) *testHome {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("needs root, to make files of others")
	}
	// Not below t.TempDir, which nobody else may enter.
	top, err := os.MkdirTemp("/var/tmp", "home")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(top) })
	top = mustEval(t, top)
	h := &testHome{t: t, top: top, anna: filepath.Join(top, "anna"), pctx: rwCtx(top)}
	h.must(os.Chmod(top, 0o755))
	h.dir("anna", anna, 0o755)
	return h
}

func (h *testHome) must(err error) {
	h.t.Helper()
	if err != nil {
		h.t.Fatal(err)
	}
}

func (h *testHome) dir(name string, uid int, mode os.FileMode) string {
	h.t.Helper()
	p := filepath.Join(h.top, name)
	h.must(os.Mkdir(p, 0o700))
	h.must(os.Chown(p, uid, uid))
	h.must(os.Chmod(p, mode))
	return p
}

func (h *testHome) file(name string, uid int, mode os.FileMode) string {
	h.t.Helper()
	p := seed(h.t, filepath.Join(h.top, name), "text")
	h.must(os.Chown(p, uid, uid))
	h.must(os.Chmod(p, mode))
	return p
}

func (h *testHome) link(target, name string, uid int) string {
	h.t.Helper()
	p := symlink(h.t, target, filepath.Join(h.top, name))
	h.must(os.Lchown(p, uid, uid))
	return p
}

func (h *testHome) reads(path string, want bool) {
	h.t.Helper()
	f, err := h.pctx.openFSRead(path)
	if err == nil {
		_ = f.Close()
	}
	if (err == nil) != want || err != nil && !errors.Is(err, errOthersFile) && !errors.Is(err, errNotTheirFile) {
		h.t.Errorf("read %s: %v, want it read %v", path, err, want)
	}
	if err != nil && strings.Contains(err.Error(), h.top) {
		h.t.Errorf("%v says where the link leads", err)
	}
}

func TestLinksOfUsers(t *testing.T) {
	h := newHome(t)
	h.dir("closed", 0, 0o700)
	private, shared := h.file("private", 0, 0o600), h.file("shared", 0, 0o644)
	below, bens := h.file("closed/shared", 0, 0o644), h.file("bens", ben, 0o640)
	own, conf := h.file("own", anna, 0o600), h.dir("conf", 0, 0o700)
	h.file("conf/f", 0, 0o644)

	h.reads(h.link(own, "anna/own", anna), true)
	h.reads(h.link(shared, "anna/shared", anna), true)
	h.reads(h.link(private, "anna/private", anna), false)
	h.reads(h.link(below, "anna/below", anna), false)
	h.reads(h.link(bens, "anna/bens", anna), false)
	h.reads(h.link("../closed/../private", "anna/up", anna), false)
	h.reads(filepath.Join(h.link(conf, "anna/.config", anna), "f"), false)
	// Through a link of root, and one of ben.
	h.link("../anna/private", "conf/again", 0)
	h.reads(filepath.Join(conf, "again"), false)
	h.link(own, "bens-link", ben)
	h.reads(h.link("../bens-link", "anna/both", anna), false)
	// A link of root, as /home may be one.
	h.reads(filepath.Join(h.link("anna", "house", 0), "own"), true)

	if _, err := h.pctx.statFS(filepath.Join(h.anna, "private")); err != nil {
		t.Errorf("everybody may stat it: %v", err)
	}
	if _, err := h.pctx.statFS(filepath.Join(h.anna, "below")); !errors.Is(err, errOthersFile) {
		t.Errorf("stat below a closed directory: %v", err)
	}
	if _, _, err := h.pctx.openFSDir(filepath.Join(h.anna, ".config")); !errors.Is(err, errOthersFile) {
		t.Errorf("list: %v", err)
	}
	if d, _, err := h.pctx.openFSDir(h.link(h.dir("open", 0, 0o755), "anna/open", anna)); err != nil {
		t.Errorf("list for everybody: %v", err)
	} else {
		_ = d.Close()
	}
	// The file manager may read everything anyway.
	h.pctx = rwCtx("/")
	h.reads(filepath.Join(h.anna, "private"), true)
}

// A user can give any name to what is in their directory, also to what root made.
func TestFilesOfOthersInAHome(t *testing.T) {
	h := newHome(t)
	h.must(os.Chmod(h.anna, 0o700))
	h.file("private", 0, 0o600)
	moved := filepath.Join(h.anna, ".bash_history")
	h.must(os.Rename(h.file("anna/roots", 0, 0o600), moved))
	h.reads(moved, false)
	h.reads(h.file("anna/bens", ben, 0o600), false)
	h.reads(h.file("anna/by-group", 0, 0o640), false)
	h.reads(h.file("anna/for-all", 0, 0o644), true)
	h.reads(h.file("anna/own", anna, 0o600), true)
	h.reads(h.link("../private", "anna/roots-link", 0), false)

	h.dir("anna/sub", anna, 0o700)
	h.reads(h.file("anna/sub/for-all", 0, 0o644), true)
	h.dir("anna/closed", 0, 0o700)
	h.dir("anna/open", 0, 0o755)
	for _, dir := range []string{"anna/closed/", "anna/open/"} {
		h.reads(h.file(dir+"private", 0, 0o600), false)
		h.reads(h.file(dir+"own", anna, 0o600), true)
		h.reads(h.file(dir+"for-all", 0, 0o644), dir == "anna/open/")
	}
	// What the file is stays known.
	if i, err := h.pctx.statFS(moved); err != nil || i.Size() != 4 {
		t.Errorf("stat: %v", err)
	}
	if d, _, err := h.pctx.openFSDir(filepath.Join(h.anna, "closed")); err != nil {
		t.Errorf("list: %v", err)
	} else {
		_ = d.Close()
	}
	_, err := h.pctx.openFSRead(moved)
	if err == nil || err.Error() != "not read: belongs to another user" {
		t.Errorf("the text: %v", err)
	}
	// Outside of homes nothing changes, nor for what the file manager opens.
	h.reads(filepath.Join(h.top, "private"), true)
	h.pctx = rwCtx("/")
	h.reads(moved, true)
}

func TestSecondNamesOfFiles(t *testing.T) {
	h := newHome(t)
	private, shared := h.file("private", 0, 0o600), h.file("shared", 0, 0o644)
	name := func(of, as string) string {
		p := filepath.Join(h.top, as)
		h.must(os.Link(of, p))
		return p
	}
	h.reads(name(private, "anna/private"), false)
	h.reads(name(shared, "anna/shared"), true)
	own := h.file("anna/own", anna, 0o600)
	h.reads(name(own, "anna/own2"), true)
	h.dir("tmp", 0, os.ModeSticky|0o777)
	h.reads(name(private, "tmp/private"), false)
	// Only root can have made this one.
	h.reads(private, true)
}

// While anna changes a link, a read gets what it may or nothing.
func TestLinksThatChange(t *testing.T) {
	h := newHome(t)
	private, own := h.file("private", 0, 0o600), filepath.Join(h.anna, "own")
	h.must(os.WriteFile(own, []byte("mine"), 0o600))
	h.must(os.Chown(own, anna, anna))
	path := h.link(own, "anna/f", anna)
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		tmp := path + ".new"
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			switch i % 3 {
			case 0:
				_ = os.Symlink(private, tmp)
			case 1:
				_ = os.Symlink(own, tmp)
			case 2:
				_ = os.WriteFile(tmp, []byte("mine"), 0o600)
				_ = os.Chown(tmp, anna, anna)
			}
			_ = os.Lchown(tmp, anna, anna)
			_ = os.Rename(tmp, path)
		}
	}()
	read := 0
	for range 20_000 {
		f, err := h.pctx.openFSRead(path)
		if err != nil {
			continue
		}
		read++
		if got := readAll(t, f, nil); got == "text" {
			t.Error("read the file of root")
			break
		}
	}
	close(stop)
	<-done
	if read == 0 {
		t.Error("never read anything")
	}
}

func TestPathWalk_Loop(t *testing.T) {
	f := newFSAtFixture(t)
	symlink(t, "b", filepath.Join(f.allowed, "a"))
	symlink(t, "a", filepath.Join(f.allowed, "b"))
	if _, err := f.pctx.openFSRead(filepath.Join(f.allowed, "a")); !errors.Is(err, unix.ELOOP) {
		t.Errorf("got %v", err)
	}
}

// Where several users put files, a name says nothing about who gave it.
func TestFilesInSharedDirectories(t *testing.T) {
	h := newHome(t)
	const dev = anna
	for _, c := range []struct {
		name     string
		uid, gid int
		mode     os.FileMode
		private  bool // a private file of root in it is read
		below    bool // and one in a directory of root below
	}{
		{"group", 0, dev, 0o775 | os.ModeSetgid, false, false},
		{"group-only", 0, dev, 0o770, false, false},
		{"all", 0, 0, 0o777, false, false},
		{"tmp", 0, 0, 0o777 | os.ModeSticky, false, true},
		{"crontabs", 0, dev, 0o730 | os.ModeSticky, true, true},
		{"group-of-root", 0, 0, 0o775, true, true},
		{"group-reads", 0, dev, 0o755 | os.ModeSetgid, true, true},
		{"annas-tmp", anna, anna, 0o777 | os.ModeSticky, false, false},
	} {
		dir := h.dir(c.name, 0, 0o700)
		h.must(os.Mkdir(filepath.Join(dir, "sub"), 0o700))
		in := func(name string, uid int, mode os.FileMode) string { return h.file(c.name+"/"+name, uid, mode) }
		private, forAll, below := in("private", 0, 0o600), in("for-all", 0, 0o644), in("sub/private", 0, 0o600)
		h.must(os.Chown(dir, c.uid, c.gid))
		h.must(os.Chmod(dir, c.mode))
		t.Log(c.name)
		h.reads(private, c.private)
		h.reads(forAll, true)
		h.reads(below, c.below)
	}
	// A link of root may have been moved there too.
	h.file("tmp/sub/other", 0, 0o600)
	h.reads(h.link("sub/other", "tmp/link", 0), false)
	h.reads(h.link(filepath.Join(h.top, "tmp/sub/other"), "tmp/link2", 0), false)
}
