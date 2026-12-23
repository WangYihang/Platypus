package plugin

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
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

// acl builds a POSIX ACL as the kernel keeps it; user 4242 is named.
func acl(owner, user, group, mask, other uint16) []byte {
	const none = 0xffffffff
	b := binary.LittleEndian.AppendUint32(nil, 2)
	for _, e := range []struct {
		tag, perm uint16
		id        uint32
	}{{1, owner, none}, {2, user, 4242}, {4, group, none}, {16, mask, none}, {32, other, none}} {
		b = binary.LittleEndian.AppendUint16(b, e.tag)
		b = binary.LittleEndian.AppendUint16(b, e.perm)
		b = binary.LittleEndian.AppendUint32(b, e.id)
	}
	return b
}

func setAttrOrSkip(t *testing.T, path, name string, value []byte) {
	t.Helper()
	err := unix.Setxattr(path, name, value, 0)
	if errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.EPERM) {
		t.Skipf("set %s: %v", name, err)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func wantAttr(t *testing.T, path, name string, want []byte) {
	t.Helper()
	got, err := readAttr(func(b []byte) (int, error) { return unix.Lgetxattr(path, name, b) })
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s of %s is %x, want %x", name, path, got, want)
	}
}

func wantMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode() != want {
		t.Fatalf("mode of %s is %v, want %v", path, info.Mode(), want)
	}
}

func TestUpload_KeepsACL(t *testing.T) {
	h := newUploadHost(t)
	h.write("f", "old", 0o640)
	want := acl(6, 4, 0, 4, 0)
	setAttrOrSkip(t, h.path("f"), attrACL, want)

	data := randomData(1500)
	o := openReq("u1", h.path("f"), len(data))
	o.Replace = true
	h.ok(h.open("u1", o))
	// Nobody named in it may read the unfinished file.
	wantMode(t, h.partFiles()[0], 0o600)
	wantAttr(t, h.partFiles()[0], attrACL, acl(6, 4, 0, 0, 0))
	h.sendAll("u1", data, 0)
	h.ok(h.finish("u1", data, false))
	h.want("f", data)
	wantAttr(t, h.path("f"), attrACL, want)
	wantMode(t, h.path("f"), 0o640)
}

// A folder's default ACL applies to new files, and not to a replaced
// one that had none.
func TestUpload_FolderWithDefaultACL(t *testing.T) {
	h := newUploadHost(t)
	h.write("old", "old", 0o640)
	setAttrOrSkip(t, h.dir, "system.posix_acl_default", acl(7, 7, 5, 7, 0))

	h.replace("u1", "old", randomData(10))
	wantAttr(t, h.path("old"), attrACL, nil)
	wantMode(t, h.path("old"), 0o640)

	f, err := os.OpenFile(h.path("plain"), os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	h.replace("u2", "new", randomData(10))
	plain, err := readAttr(func(b []byte) (int, error) { return unix.Lgetxattr(h.path("plain"), attrACL, b) })
	if err != nil || plain == nil {
		t.Fatalf("a plain new file has no ACL: %v", err)
	}
	wantAttr(t, h.path("new"), attrACL, plain)
	info, err := os.Stat(h.path("plain"))
	if err != nil {
		t.Fatal(err)
	}
	wantMode(t, h.path("new"), info.Mode())
}

// Without SELinux the label is only stored, which is enough to see that
// it is copied, and that file capabilities are not.
func TestUpload_KeepsLabelNotCapabilities(t *testing.T) {
	h := newUploadHost(t)
	h.write("f", "old", 0o755)
	label := []byte("system_u:object_r:httpd_sys_content_t:s0\x00")
	setAttrOrSkip(t, h.path("f"), attrSELinux, label)
	// cap_net_bind_service, permitted, version 2.
	setAttrOrSkip(t, h.path("f"), "security.capability",
		[]byte{1, 0, 0, 2, 0, 4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0})
	h.replace("u1", "f", randomData(10))
	wantAttr(t, h.path("f"), attrSELinux, label)
	wantAttr(t, h.path("f"), "security.capability", nil)
}

// A file system without attributes, or free space to tell, is no reason to refuse.
func TestUpload_NoAttributes(t *testing.T) {
	h := newUploadHost(t)
	mountOrSkip(t, "ramfs", h.dir, "ramfs", 0, "")
	h.write("f", "old", 0o640)
	h.replace("u1", "f", randomData(10))
	wantMode(t, h.path("f"), 0o640)
}

// An ACL that is there but cannot be set is an error, not a loss.
func TestUpload_ACLThatCannotBeKept(t *testing.T) {
	h := newUploadHost(t)
	h.write("src", "", 0o640)
	setAttrOrSkip(t, h.path("src"), attrACL, acl(6, 4, 0, 4, 0))
	ram := t.TempDir()
	mountOrSkip(t, "ramfs", ram, "ramfs", 0, "")
	f, err := os.Create(ram + "/part")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	d, err := openUploadDir(h.path("src"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := takeAttrs(f, d, "src"); !errors.Is(err, unix.ENOTSUP) {
		t.Fatalf("got %v, want ENOTSUP", err)
	}
}
