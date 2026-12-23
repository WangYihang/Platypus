//go:build !windows

package plugin

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// within fails the test when f blocks.
func within(t *testing.T, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatalf("%s blocks", what)
	}
}

func TestChecked_SpecialFiles(t *testing.T) {
	dir := mustEval(t, t.TempDir())
	pctx := rwCtx(dir, "/dev/null")
	fifo := filepath.Join(dir, "fifo")
	if err := unix.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	paths := []string{fifo, "/dev/null"}
	sock := filepath.Join(dir, "s")
	if l, err := net.Listen("unix", sock); err == nil { // fails on long temp dirs
		defer l.Close()
		paths = append(paths, sock)
	}
	for _, p := range paths {
		within(t, "read "+p, func() {
			if _, err := pctx.openFSRead(p); !errors.Is(err, errNotRegularFile) {
				t.Errorf("read %s: %v", p, err)
			}
		})
		within(t, "write "+p, func() {
			if _, err := createFileChecked(p, true, 0o600, pctx.fsWriteAllowed); !errors.Is(err, errNotRegularFile) {
				t.Errorf("write %s: %v", p, err)
			}
		})
		within(t, "list "+p, func() {
			if _, _, err := pctx.openFSDir(p); !errors.Is(err, unix.ENOTDIR) {
				t.Errorf("list %s: %v", p, err)
			}
		})
		if st, err := pctx.statFS(p); err != nil || !specialFile(st.Mode()) {
			t.Errorf("stat %s = %v, %v", p, st, err)
		}
	}
}

// lstatAt must describe a file as os.Lstat does.
func TestLstatAt_MatchesOS(t *testing.T) {
	dir := mustEval(t, t.TempDir())
	file := seed(t, filepath.Join(dir, "f"), "x")
	if err := os.Chmod(file, 0o751|os.ModeSetuid|os.ModeSetgid|os.ModeSticky); err != nil {
		t.Fatal(err)
	}
	l := symlink(t, file, filepath.Join(dir, "l"))
	for _, p := range []string{file, l, dir, "/", "/dev/null"} {
		want, err := os.Lstat(p)
		if err != nil {
			t.Fatal(err)
		}
		p, _ = filepath.Abs(p)
		got, err := lstatChecked(p, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got.Name() != want.Name() || got.Mode() != want.Mode() || got.Size() != want.Size() ||
			!got.ModTime().Equal(want.ModTime()) || got.IsDir() != want.IsDir() {
			t.Errorf("%s: got %v %v %v, want %v %v %v", p, got.Name(), got.Mode(), got.Size(), want.Name(), want.Mode(), want.Size())
		}
		gu, gg, ok := fileOwner(got)
		wu, wg, _ := fileOwner(want)
		if !ok || gu != wu || gg != wg {
			t.Errorf("%s: owner %d:%d, want %d:%d", p, gu, gg, wu, wg)
		}
	}
}

// A plugin sets permission bits only, whichever way it writes others.
func TestFSWrite_PermissionBitsOnly(t *testing.T) {
	f := newFSAtFixture(t)
	file := seed(t, filepath.Join(f.allowed, "f"), "x")
	for i, extra := range []uint32{0, 0o7000, uint32(os.ModeSetuid), uint32(os.ModeSetgid), uint32(os.ModeSticky)} {
		req := fsWriteRequest{Mode: extra | 0o711}
		dir := filepath.Join(f.allowed, "d"+strconv.Itoa(i))
		for path, out := range map[string]envelope{file: f.pctx.fsChmod(req, file), dir: f.pctx.fsMkdir(req, dir)} {
			st, err := os.Stat(path)
			if err != nil || !out.Ok {
				t.Fatalf("mode %o: %v, %+v", req.Mode, err, out)
			}
			if got := posixMode(st.Mode()); got != 0o711 {
				t.Errorf("mode %o sets %o on %s, want 711", req.Mode, got, filepath.Base(path))
			}
		}
	}
}

// Only search permission is needed on the directories above a file.
func TestChecked_SearchOnlyParent(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores permissions")
	}
	if dirSearchFlag == unix.O_RDONLY {
		t.Skip("no O_SEARCH here")
	}
	dir := filepath.Join(mustEval(t, t.TempDir()), "d")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	file := seed(t, filepath.Join(dir, "f"), "hi")
	if err := os.Chmod(dir, 0o100); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700) //nolint:errcheck // for TempDir's cleanup
	f, err := rwCtx(dir).openFSRead(file)
	if got := readAll(t, f, err); got != "hi" {
		t.Errorf("read %q", got)
	}
}
