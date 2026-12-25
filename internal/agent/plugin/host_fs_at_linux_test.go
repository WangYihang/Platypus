package plugin

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// fs.read treats a descriptor's link in /proc whose target does not
// resolve as missing; reading the link's text and its own stat stay
// possible.
func TestFSRead_ProcFDLinks(t *testing.T) {
	pctx := rwCtx("/proc")
	dir := mustEval(t, t.TempDir())

	deleted, err := os.Create(filepath.Join(dir, "deleted"))
	if err != nil {
		t.Fatal(err)
	}
	defer deleted.Close()
	if _, err := deleted.WriteString("contents"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(deleted.Name()); err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	existing, err := os.Open(seed(t, filepath.Join(dir, "existing"), "contents"))
	if err != nil {
		t.Fatal(err)
	}
	defer existing.Close()

	for _, f := range []*os.File{deleted, r, existing} {
		p := fmt.Sprintf("/proc/self/fd/%d", f.Fd())
		if b, err := os.ReadFile(fmt.Sprintf("/proc/self/fd/%d", deleted.Fd())); err != nil || string(b) != "contents" {
			t.Fatalf("the descriptor has no contents to read: %v", err)
		}
		_, err := pctx.openFSRead(p)
		if f == existing {
			if err == nil || !strings.Contains(err.Error(), "path_not_in_allowlist") {
				t.Errorf("read of a file that is not granted: %v", err)
			}
			continue
		}
		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("read %s: %v, want not exist", p, err)
		}
		if resolved, err := pctx.checkFSWritePath(p); err == nil {
			if f, err := createFileChecked(resolved, false, 0o600, pctx.fsWriteAllowed); err == nil {
				f.Close()
				t.Errorf("%s opened for writing", p)
			}
			if err := chmodChecked(resolved, 0o777, pctx.fsWriteAllowed); !errors.Is(err, unix.ELOOP) {
				t.Errorf("chmod %s: %v", p, err)
			}
		}
		if st, err := pctx.statFS(p); err != nil || st.Mode()&fs.ModeSymlink == 0 {
			t.Errorf("stat %s = %v, %v; want the link", p, st, err)
		}
		if env := pctx.fsReadlink(p); !env.Ok {
			t.Errorf("readlink %s: %s", p, env.Error)
		}
	}
	if got := readlinkTarget(t, pctx.fsReadlink(fmt.Sprintf("/proc/self/fd/%d", deleted.Fd()))); got != deleted.Name()+" (deleted)" {
		t.Errorf("readlink = %q", got)
	}
}

// The same for paths below a directory link in /proc.
func TestFSRead_BelowProcDirLink(t *testing.T) {
	gone := filepath.Join(mustEval(t, t.TempDir()), "gone")
	if err := os.Mkdir(gone, 0o755); err != nil {
		t.Fatal(err)
	}
	d, err := os.Open(gone)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	p := fmt.Sprintf("/proc/self/fd/%d", d.Fd())
	if direct, err := os.Open(p); err == nil {
		direct.Close()
	} else {
		t.Fatalf("the descriptor has no contents to read: %v", err)
	}
	pctx := rwCtx("/proc")
	if _, _, err := pctx.openFSDir(p); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("list %s: %v, want not exist", p, err)
	}
	if st, err := pctx.statFS(p + "/."); err != nil || st.IsDir() {
		t.Errorf("stat = %v, %v; want the link", st, err)
	}
}

// Files in /proc report no size and still read, also through the links
// /proc/net and /proc/self.
func TestFSRead_ProcFiles(t *testing.T) {
	for allowed, path := range map[string]string{
		"/proc":        "/proc/self/status",
		"/proc/net":    "/proc/net/tcp",
		"/proc/mounts": "/proc/mounts",
		"/proc/*/comm": fmt.Sprintf("/proc/%d/comm", os.Getpid()),
	} {
		if _, err := os.Stat(path); err != nil {
			continue
		}
		f, err := rwCtx(allowed).openFSRead(path)
		if readAll(t, f, err) == "" {
			t.Errorf("%s reads empty", path)
		}
	}
}

// A read that waits for data ends; one of an ordinary file has no limit.
func TestReadWait(t *testing.T) {
	defer func(d time.Duration) { readWait = d }(readWait)
	readWait = time.Nanosecond
	for path, want := range map[string]error{
		fmt.Sprintf("/proc/%d/mountinfo", os.Getpid()):                       os.ErrDeadlineExceeded, // it can be polled, as /proc/kmsg
		seed(t, filepath.Join(mustEval(t, t.TempDir()), "file"), "contents"): nil,
		"/sys/kernel/uevent_seqnum":                                          nil, // can be polled too, and has a size
	} {
		if _, err := os.Stat(path); err != nil {
			t.Logf("skipped: %v", err)
			continue
		}
		f, err := rwCtx("/").openFSRead(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.Read(make([]byte, 1)); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", path, err, want)
		}
	}
}
