//go:build !windows

package plugin

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func (h *uploadHost) replace(id, name string, data []byte) {
	h.t.Helper()
	o := openReq(id, h.path(name), len(data))
	o.Replace = true
	h.ok(h.open(id, o))
	h.sendAll(id, data, 0)
	h.ok(h.finish(id, data, false))
	h.want(name, data)
}

func TestUpload_KeepsModeAndOwner(t *testing.T) {
	h := newUploadHost(t)
	h.write("f", "old", 0o640)
	root := os.Geteuid() == 0
	if root {
		if err := os.Chown(h.path("f"), 12345, 23456); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(h.path("f"), 0o640|os.ModeSetuid); err != nil {
		t.Fatal(err)
	}
	h.replace("u1", "f", randomData(2500))
	info, err := os.Stat(h.path("f"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode() != 0o640 {
		t.Errorf("mode %v, want 0640 without setuid", info.Mode())
	}
	if uid, gid, _ := fileOwner(info); root && (uid != 12345 || gid != 23456) {
		t.Errorf("owner %d:%d, want 12345:23456", uid, gid)
	}
}

func TestUpload_PartFileIsPrivate(t *testing.T) {
	h := newUploadHost(t)
	h.ok(h.open("u1", openReq("u1", h.path("f"), 10)))
	info, err := os.Stat(h.partFiles()[0])
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode() != 0o600 {
		t.Fatalf("mode %v, want 0600", info.Mode())
	}
}

func TestUpload_Links(t *testing.T) {
	h := newUploadHost(t)
	data := randomData(1500)

	// A link to a file: the file behind it is replaced, the link stays.
	h.write("real", "old", 0o600)
	if err := os.Symlink("real", h.path("link")); err != nil {
		t.Fatal(err)
	}
	h.write("plain", "old", 0o600)
	if err := os.Mkdir(h.path("folder"), 0o700); err != nil {
		t.Fatal(err)
	}
	h.write("folder/f", "old", 0o600)
	if err := os.Symlink("folder", h.path("folderlink")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("link", h.path("link2")); err != nil {
		t.Fatal(err)
	}
	// The question names the file, when the path itself is a link.
	for name, want := range map[string]string{"link": h.path("real"), "link2": h.path("real"), "plain": "", "folderlink/f": ""} {
		r := h.refused(h.open("q", openReq("q", h.path(name), 1)), "target_exists")
		if got := r.GetTarget().GetLinkTo(); got != want {
			t.Errorf("%s leads to %q, want %q", name, got, want)
		}
		if got := h.reg.LinkTo(t.Context(), h.path(name)); got != want {
			t.Errorf("LinkTo(%s) = %q, want %q", name, got, want)
		}
	}
	h.replace("u1", "link", data)
	h.want("real", data)
	if info, _ := os.Lstat(h.path("link")); info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the link was replaced")
	}

	// A link to nothing, and one out of the allowed folder.
	if err := os.Symlink("nothing", h.path("dangling")); err != nil {
		t.Fatal(err)
	}
	h.refused(h.open("u2", openReq("u2", h.path("dangling"), 1)), "broken_link")
	if err := os.Symlink(t.TempDir(), h.path("out")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"dangling", "out", "missing"} {
		if got := h.reg.LinkTo(t.Context(), h.path(name)); got != "" {
			t.Errorf("LinkTo(%s) = %q", name, got)
		}
	}
	h.refused(h.open("u2", openReq("u2", h.path("out/f"), 1)), "denied")
}

func TestUpload_PartFileOrFolderSwapped(t *testing.T) {
	h := newUploadHost(t)
	data := randomData(testPart)
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(victim, []byte("safe"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, swap := range []func(string) error{
		func(p string) error { return os.Symlink(victim, p) },
		func(p string) error { return os.Link(h.path("mine"), p) },
	} {
		h.write("mine", "mine", 0o600)
		h.ok(h.open("u1", openReq("u1", h.path("f"), len(data))))
		p := h.partFiles()[0]
		if err := os.Rename(p, h.path("moved")); err != nil {
			t.Fatal(err)
		}
		if err := swap(p); err != nil {
			t.Fatal(err)
		}
		h.refused(h.part("u1", 0, data), "parts_lost")
		h.ok(h.abort("u1"))
		if _, err := os.Lstat(p); err != nil {
			t.Fatal("abort deleted a file that is not the agent's")
		}
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		h.want("mine", []byte("mine"))
	}
	if b, _ := os.ReadFile(victim); string(b) != "safe" {
		t.Fatalf("victim has %q", b)
	}

	// The folder becomes a link to another allowed one.
	for _, d := range []string{"a", "b"} {
		if err := os.Mkdir(h.path(d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	h.ok(h.open("u2", openReq("u2", h.path("a/f"), len(data))))
	h.sendAll("u2", data, 0)
	if err := os.Rename(h.path("a"), h.path("a2")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("b", h.path("a")); err != nil {
		t.Fatal(err)
	}
	h.refused(h.finish("u2", data, false), "denied")
}

// A step works in the folder that was checked, also when another one takes
// its place meanwhile.
func TestUpload_StepStaysInItsFolder(t *testing.T) {
	h := newUploadHost(t)
	other := t.TempDir()
	data := randomData(testPart)
	if err := os.Mkdir(h.path("a"), 0o700); err != nil {
		t.Fatal(err)
	}
	h.ok(h.open("u1", openReq("u1", h.path("a/f"), len(data))))
	h.sendAll("u1", data, 0)
	u, err := h.reg.openForStep(t.Context(), "u1")
	if err != nil {
		t.Fatal(err)
	}
	defer u.Close()
	if err := os.Rename(h.path("a"), h.path("a2")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, h.path("a")); err != nil {
		t.Fatal(err)
	}
	if _, err := u.dir.create("new", 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.reg.renameUpload(u); err != nil {
		t.Fatal(err)
	}
	h.want("a2/f", data)
	if _, err := os.Stat(h.path("a2/new")); err != nil {
		t.Error(err)
	}
	if left, _ := os.ReadDir(other); len(left) != 0 {
		t.Errorf("the other folder has %v", left)
	}
}

// The clean-up deletes no file of the same name in another folder.
func TestUpload_AbortStaysInItsFolder(t *testing.T) {
	h := newUploadHost(t)
	other := t.TempDir()
	if err := os.Mkdir(h.path("a"), 0o700); err != nil {
		t.Fatal(err)
	}
	h.ok(h.open("u1", openReq("u1", h.path("a/f"), 5)))
	u, err := h.reg.loadUpload("u1")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(h.path("a"), h.path("a2")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, h.path("a")); err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(other, filepath.Base(u.PartFile))
	if err := os.Link(filepath.Join(h.path("a2"), filepath.Base(u.PartFile)), kept); err != nil {
		t.Fatal(err)
	}
	h.ok(h.abort("u1"))
	if _, err := os.Lstat(kept); err != nil {
		t.Error(err)
	}
	h.refused(h.abort("u1"), "unknown_upload")
}

// A new file gets the mode any other new file would, umask included.
func TestUpload_NewFileObeysUmask(t *testing.T) {
	h := newUploadHost(t)
	data := randomData(10)
	old := syscall.Umask(0o027)
	h.ok(h.open("u1", openReq("u1", h.path("f"), len(data))))
	syscall.Umask(old)
	h.sendAll("u1", data, 0)
	h.ok(h.finish("u1", data, false))
	info, err := os.Stat(h.path("f"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode() != 0o640 {
		t.Fatalf("mode %v, want 0640", info.Mode())
	}
}
