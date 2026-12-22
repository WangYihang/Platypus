package plugin

import (
	"os"
	"syscall"
	"testing"
)

func mountOrSkip(t *testing.T, source, target, fstype string, flags uintptr, data string) {
	t.Helper()
	if err := syscall.Mount(source, target, fstype, flags, data); err != nil {
		t.Skipf("mount: %v", err)
	}
	t.Cleanup(func() { _ = syscall.Unmount(target, syscall.MNT_DETACH) })
}

// The disk fills up half way; after making room the upload goes on.
func TestUpload_DiskFull(t *testing.T) {
	h := newUploadHost(t)
	mountOrSkip(t, "tmpfs", h.dir, "tmpfs", 0, "size=64k")
	data := randomData(40 * testPart)
	h.ok(h.open("u1", openReq("u1", h.path("f"), len(data))))
	h.ok(h.part("u1", 0, data[:testPart]))
	h.write("filler", string(randomData(40_000)), 0o600)
	off := testPart
	for ; off < len(data); off += testPart {
		if r := h.part("u1", off, data[off:off+testPart]); r.GetError() != "" {
			h.refused(r, "no_space")
			break
		}
	}
	if off >= len(data) {
		t.Fatal("the disk never filled up")
	}
	if err := os.Remove(h.path("filler")); err != nil {
		t.Fatal(err)
	}
	h.sendAll("u1", data, off)
	h.ok(h.finish("u1", data, false))
	h.want("f", data)
}

// A single file mounted into a container cannot be renamed over.
func TestUpload_MountedFile(t *testing.T) {
	h := newUploadHost(t)
	h.write("f", "mounted", 0o600)
	h.write("src", "source", 0o600)
	mountOrSkip(t, h.path("src"), h.path("f"), "", syscall.MS_BIND, "")
	o := openReq("u1", h.path("f"), 1)
	o.Replace = true
	h.refused(h.open("u1", o), "target_unsupported")
}
