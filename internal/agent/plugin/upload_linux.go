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

// takeAttrs gives f the SELinux label and the ACL of the file at
// target: without them a service may no longer read its own file.
// Capabilities stay behind, as setuid does (see dress).
func takeAttrs(f *os.File, target string) error {
	fd := int(f.Fd())
	for _, name := range []string{attrSELinux, attrACL} {
		want, err := readAttr(func(b []byte) (int, error) { return unix.Lgetxattr(target, name, b) })
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
		have, err := readAttr(func(b []byte) (int, error) { return unix.Fgetxattr(fd, name, b) })
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
		switch {
		case bytes.Equal(want, have):
		case want != nil:
			err = unix.Fsetxattr(fd, name, want, 0)
		case name == attrACL:
			// Inherited from the folder; the old file had none.
			err = unix.Fremovexattr(fd, name)
		}
		if err != nil {
			return fmt.Errorf("set %s: %w", name, err)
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

// stableInodes reports whether a file at path keeps its inode number.
// FUSE and SMB mounts may make up a new one each time they look.
func stableInodes(path string) bool {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return false
	}
	// The field's type differs between architectures.
	return !slices.Contains([]uint32{unix.FUSE_SUPER_MAGIC, unix.CIFS_SUPER_MAGIC, unix.SMB2_SUPER_MAGIC}, uint32(st.Type)) //nolint:gosec // 32-bit magic numbers
}
