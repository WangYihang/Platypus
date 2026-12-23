package plugin

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"slices"

	"golang.org/x/sys/unix"
)

const (
	attrSELinux = "security.selinux"
	attrACL     = "system.posix_acl_access"
	attrMaxSize = 64 << 10 // the kernel's limit
)

// takeAttrs gives f the SELinux label and the ACL of the file called name
// in d: without them a service may no longer read its own file.
// Capabilities stay behind, as setuid does (see dress).
func takeAttrs(f *os.File, d *uploadDir, name string) error {
	// There is no call for a name in an open folder, but this path leads
	// through it.
	target := fmt.Sprintf("/proc/self/fd/%d/%s", d.fd, name)
	fd := int(f.Fd())
	for _, attr := range []string{attrSELinux, attrACL} {
		want, err := readAttr(func(b []byte) (int, error) { return unix.Lgetxattr(target, attr, b) })
		if err != nil {
			return fmt.Errorf("read %s: %w", attr, err)
		}
		have, err := readAttr(func(b []byte) (int, error) { return unix.Fgetxattr(fd, attr, b) })
		if err != nil {
			return fmt.Errorf("read %s: %w", attr, err)
		}
		switch {
		case bytes.Equal(want, have):
		case want != nil:
			err = unix.Fsetxattr(fd, attr, want, 0)
		case attr == attrACL:
			// Inherited from the folder; the old file had none.
			err = unix.Fremovexattr(fd, attr)
		}
		if err != nil {
			return fmt.Errorf("set %s: %w", attr, err)
		}
	}
	return nil
}

// readAttr returns nil when the file has no such attribute, or its file
// system has none at all.
func readAttr(get func([]byte) (int, error)) ([]byte, error) {
	b := make([]byte, attrMaxSize)
	n, err := get(b)
	if errors.Is(err, unix.ENODATA) || errors.Is(err, unix.ENOTSUP) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return b[:n], nil
}

// stableInodes reports whether files in d keep their inode numbers.
// FUSE and SMB mounts may make up a new one each time they look.
func (d *uploadDir) stableInodes() bool {
	var st unix.Statfs_t
	if err := unix.Fstatfs(d.fd, &st); err != nil {
		return false
	}
	// The field's type differs between architectures.
	return !slices.Contains([]uint32{unix.FUSE_SUPER_MAGIC, unix.CIFS_SUPER_MAGIC, unix.SMB2_SUPER_MAGIC}, uint32(st.Type)) //nolint:gosec // 32-bit magic numbers
}
