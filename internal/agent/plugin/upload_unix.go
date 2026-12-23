//go:build !windows

package plugin

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

// uploadDir is the open folder that holds an upload's target and its part
// file. They are reached through it, so what becomes of its path since it
// was checked does not matter.
type uploadDir struct {
	fd   int
	path string
}

// openUploadDir opens the folder of path, which was checked, without
// following links.
func openUploadDir(path string, _ allowFunc) (*uploadDir, error) {
	fd, _, err := openParentAt(path, nil)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: filepath.Dir(path), Err: err}
	}
	return &uploadDir{fd: fd, path: filepath.Dir(path)}, nil
}

func (d *uploadDir) Close() { _ = unix.Close(d.fd) }

func (d *uploadDir) fail(op, name string, err error) error {
	if err == nil {
		return nil
	}
	return &fs.PathError{Op: op, Path: filepath.Join(d.path, name), Err: err}
}

func (d *uploadDir) lstat(name string) (fs.FileInfo, error) {
	info, err := lstatAt(d.fd, name)
	if err != nil {
		return nil, d.fail("lstat", name, err)
	}
	return info, nil
}

// open opens the regular file called name to read and write.
func (d *uploadDir) open(name string) (*os.File, error) {
	f, err := openPlainAt(d.fd, name, filepath.Join(d.path, name), unix.O_RDWR, 0)
	return f, d.fail("open", name, err)
}

// create makes a new file.
func (d *uploadDir) create(name string, mode fs.FileMode) (*os.File, error) {
	fd, err := openatRetry(d.fd, name, unix.O_RDWR|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW, posixMode(mode))
	if err != nil {
		return nil, d.fail("create", name, err)
	}
	return os.NewFile(uintptr(fd), filepath.Join(d.path, name)), nil
}

func (d *uploadDir) remove(name string) error {
	return d.fail("remove", name, unix.Unlinkat(d.fd, name, 0))
}

func (d *uploadDir) rename(from, to string) error {
	return d.fail("rename", to, unix.Renameat(d.fd, from, d.fd, to))
}

// sync makes a rename in d last through a power loss. Best effort: some
// file systems cannot flush a directory.
func (d *uploadDir) sync() {
	if fd, err := openatRetry(d.fd, ".", unix.O_RDONLY|unix.O_DIRECTORY, 0); err == nil {
		_ = unix.Fsync(fd)
		_ = unix.Close(fd)
	}
}

// fileID names a file in d, whatever its name: its inode. Without the
// device, whose number can change when the host restarts. "" where the
// number says nothing.
func (d *uploadDir) fileID(info fs.FileInfo) string {
	if !d.stableInodes() {
		return ""
	}
	switch st := info.Sys().(type) {
	case *syscall.Stat_t:
		return fmt.Sprint(st.Ino)
	case *unix.Stat_t: // from lstatAt
		return fmt.Sprint(st.Ino)
	}
	return ""
}

// leadsElsewhere reports whether a folder could not be opened because a
// link or a file is in its place.
func leadsElsewhere(err error) bool {
	return errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOTDIR) || errors.Is(err, unix.EMLINK) // FreeBSD
}

// diskOf names the file system that dir is on.
func diskOf(dir string) string {
	info, err := os.Stat(dir)
	if err != nil {
		return ""
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return fmt.Sprint(st.Dev)
	}
	return ""
}

func isDiskFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT)
}

// syncDir is uploadDir.sync for the agent's own folder.
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}
