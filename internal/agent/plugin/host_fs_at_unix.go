//go:build !windows

package plugin

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// resolvesByFinalPath: see checkFSReadPath. On unix a path that did not
// resolve is never opened.
const resolvesByFinalPath = false

// finalForm is for Windows, where EvalSymlinks leaves junctions alone.
func finalForm(string) (string, bool) { return "", false }

func openatRetry(dirfd int, name string, flags int, perm uint32) (int, error) {
	for {
		fd, err := unix.Openat(dirfd, name, flags|unix.O_CLOEXEC, perm)
		if !errors.Is(err, unix.EINTR) {
			return fd, err
		}
	}
}

// openParentAt walks to the directory holding path without following
// any link and returns it with path's last component ("." for "/"). The
// caller closes the descriptor. With mkdirPerm, missing directories are
// created on the way.
func openParentAt(path string, mkdirPerm *os.FileMode) (int, string, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return -1, "", unix.EINVAL
	}
	const flags = dirSearchFlag | unix.O_DIRECTORY | unix.O_NOFOLLOW
	fd, err := openatRetry(unix.AT_FDCWD, "/", flags, 0)
	if err != nil {
		return -1, "", err
	}
	parts := strings.Split(path[1:], "/")
	base := parts[len(parts)-1]
	if base == "" {
		return fd, ".", nil
	}
	for _, name := range parts[:len(parts)-1] {
		next, err := openatRetry(fd, name, flags, 0)
		if errors.Is(err, unix.ENOENT) && mkdirPerm != nil {
			err = unix.Mkdirat(fd, name, posixMode(*mkdirPerm))
			if err == nil || errors.Is(err, unix.EEXIST) {
				next, err = openatRetry(fd, name, flags, 0)
			}
		}
		_ = unix.Close(fd)
		if err != nil {
			return -1, "", err
		}
		fd = next
	}
	return fd, base, nil
}

// atParent runs f on path's parent directory and last component, and
// wraps its error with op and path.
func atParent(op, path string, mkdirPerm *os.FileMode, f func(dirfd int, name string) error) error {
	dirfd, name, err := openParentAt(path, mkdirPerm)
	if err == nil {
		err = f(dirfd, name)
		_ = unix.Close(dirfd)
	}
	if err != nil {
		return &fs.PathError{Op: op, Path: path, Err: err}
	}
	return nil
}

// atInfo is the fs.FileInfo of an fstatat, which os does not offer.
type atInfo struct {
	name string
	mode fs.FileMode
	st   unix.Stat_t
}

func (i *atInfo) Name() string       { return i.name }
func (i *atInfo) Size() int64        { return i.st.Size }
func (i *atInfo) Mode() fs.FileMode  { return i.mode }
func (i *atInfo) ModTime() time.Time { return time.Unix(i.st.Mtim.Unix()) }
func (i *atInfo) IsDir() bool        { return i.mode.IsDir() }
func (i *atInfo) Sys() any           { return &i.st }

// lstatAt is lstat(2) of name in dirfd.
func lstatAt(dirfd int, name string) (*atInfo, error) {
	i := &atInfo{name: name}
	for {
		err := unix.Fstatat(dirfd, name, &i.st, unix.AT_SYMLINK_NOFOLLOW)
		if err == nil {
			break
		}
		if !errors.Is(err, unix.EINTR) {
			return nil, err
		}
	}
	i.mode = goFileMode(uint32(i.st.Mode)) //nolint:unconvert // uint16 on darwin and freebsd
	return i, nil
}

// goFileMode is the inverse of posixMode, with the file type.
func goFileMode(m uint32) fs.FileMode {
	out := fs.FileMode(m & 0o777)
	switch m & unix.S_IFMT {
	case unix.S_IFDIR:
		out |= fs.ModeDir
	case unix.S_IFLNK:
		out |= fs.ModeSymlink
	case unix.S_IFIFO:
		out |= fs.ModeNamedPipe
	case unix.S_IFSOCK:
		out |= fs.ModeSocket
	case unix.S_IFBLK:
		out |= fs.ModeDevice
	case unix.S_IFCHR:
		out |= fs.ModeDevice | fs.ModeCharDevice
	}
	if m&unix.S_ISUID != 0 {
		out |= fs.ModeSetuid
	}
	if m&unix.S_ISGID != 0 {
		out |= fs.ModeSetgid
	}
	if m&unix.S_ISVTX != 0 {
		out |= fs.ModeSticky
	}
	return out
}

// openPlainAt opens name in dirfd, refusing links and special files.
// The type is looked at before the open, because opening a device can
// have side effects, and again on the opened file. With O_NONBLOCK the
// open does not wait; the flag is cleared afterwards, except with readWait.
// That is for files that say they are empty: those that wait do, and a file
// system in user space can take a deadline for large files too.
func openPlainAt(dirfd int, name, path string, flags int, perm uint32) (*os.File, error) {
	if i, err := lstatAt(dirfd, name); err == nil && i.mode&fs.ModeSymlink == 0 && specialFile(i.mode) {
		return nil, errNotRegularFile
	}
	fd, err := openatRetry(dirfd, name, flags|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_NOCTTY, perm)
	if err != nil {
		return nil, err
	}
	var st unix.Stat_t
	err = unix.Fstat(fd, &st)
	if err == nil && specialFile(goFileMode(uint32(st.Mode))) { //nolint:unconvert // see lstatAt
		err = errNotRegularFile
	}
	limited := readWait > 0 && st.Size == 0 && flags&unix.O_ACCMODE == unix.O_RDONLY
	if err == nil && !limited {
		err = unix.SetNonblock(fd, false)
	}
	if err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	f := os.NewFile(uintptr(fd), path)
	if limited {
		_ = f.SetReadDeadline(time.Now().Add(readWait)) // an error: its reads never wait
	}
	return f, nil
}

// openFileChecked opens the checked path for reading. A directory opens
// too; the caller tells it apart by its Stat.
func openFileChecked(path string, _ allowFunc) (f *os.File, err error) {
	err = atParent("open", path, nil, func(dirfd int, name string) (err error) {
		f, err = openPlainAt(dirfd, name, path, unix.O_RDONLY, 0)
		return err
	})
	return f, err
}

// createFileChecked opens the checked path for writing, creating it with
// perm when missing. It is truncated only once it is known to be the
// file that was checked.
func createFileChecked(path string, truncate bool, perm os.FileMode, _ allowFunc) (f *os.File, err error) {
	err = atParent("open", path, nil, func(dirfd int, name string) (err error) {
		f, err = openPlainAt(dirfd, name, path, unix.O_WRONLY|unix.O_CREAT, posixMode(perm))
		return err
	})
	if err != nil {
		return nil, err
	}
	return truncateOpened(f, truncate)
}

// fsDir is an open directory whose entries are looked up relative to
// it, not by path.
type fsDir struct {
	f *os.File
}

func openDirChecked(path string, _ allowFunc) (d *fsDir, err error) {
	err = atParent("open", path, nil, func(dirfd int, name string) error {
		fd, err := openatRetry(dirfd, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
		if err == nil {
			d = &fsDir{f: os.NewFile(uintptr(fd), path)}
		}
		return err
	})
	return d, err
}

func (d *fsDir) Close() error { return d.f.Close() }

// lstat is the lstat of the entry called name.
func (d *fsDir) lstat(name string) (fs.FileInfo, error) {
	i, err := lstatAt(int(d.f.Fd()), name)
	if err != nil {
		return nil, err
	}
	return i, nil
}

// entryInfo is the lstat of an entry read from d.
func (d *fsDir) entryInfo(e fs.DirEntry) (fs.FileInfo, error) { return d.lstat(e.Name()) }

// readlink reads the link called name.
func (d *fsDir) readlink(name string) (string, error) { return readlinkAt(int(d.f.Fd()), name) }

// lstatChecked is the lstat of the checked path itself.
func lstatChecked(path string, _ allowFunc) (info fs.FileInfo, err error) {
	err = atParent("lstat", path, nil, func(dirfd int, name string) error {
		i, err := lstatAt(dirfd, name)
		if err == nil {
			i.name = filepath.Base(path)
			info = i
		}
		return err
	})
	return info, err
}

// readlinkChecked reads the link at the checked path.
func readlinkChecked(path string, _ allowFunc) (target string, err error) {
	err = atParent("readlink", path, nil, func(dirfd int, name string) (err error) {
		target, err = readlinkAt(dirfd, name)
		return err
	})
	return target, err
}

// readlinkAt is readlink(2) of name in dirfd.
func readlinkAt(dirfd int, name string) (string, error) {
	for size := 256; ; size *= 2 {
		buf := make([]byte, size)
		n, err := unix.Readlinkat(dirfd, name, buf)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return "", err
		}
		if n < size {
			return string(buf[:n]), nil
		}
	}
}

// mkdirChecked creates the checked path as a directory. With parents it
// behaves like os.MkdirAll.
func mkdirChecked(path string, perm os.FileMode, parents bool, _ allowFunc) error {
	var parentPerm *os.FileMode
	if parents {
		parentPerm = &perm
	}
	return atParent("mkdir", path, parentPerm, func(dirfd int, name string) error {
		err := unix.Mkdirat(dirfd, name, posixMode(perm))
		if !parents || err == nil {
			return err
		}
		i, serr := lstatAt(dirfd, name)
		if serr != nil {
			return err
		}
		if !i.IsDir() {
			return unix.ENOTDIR
		}
		return nil
	})
}

func chmodChecked(path string, mode os.FileMode, _ allowFunc) error {
	return atParent("chmod", path, nil, func(dirfd int, name string) error {
		return chmodAt(dirfd, name, mode)
	})
}

// removeChecked removes the checked path: like os.RemoveAll with
// recursive, else like os.Remove. Links are removed, not followed.
func removeChecked(path string, recursive bool, _ allowFunc) error {
	err := atParent("remove", path, nil, func(dirfd int, name string) error {
		if recursive {
			return removeAllAt(dirfd, name)
		}
		err := unix.Unlinkat(dirfd, name, 0)
		if err == nil {
			return nil
		}
		derr := unix.Unlinkat(dirfd, name, unix.AT_REMOVEDIR)
		if derr == nil || !errors.Is(derr, unix.ENOTDIR) {
			return derr
		}
		return err
	})
	if recursive && errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// removeAllAt removes name in dirfd and everything below it. It keeps
// going past an entry it cannot remove and returns the first error.
func removeAllAt(dirfd int, name string) error {
	err := unix.Unlinkat(dirfd, name, 0)
	if err == nil || errors.Is(err, unix.ENOENT) {
		return nil
	}
	i, serr := lstatAt(dirfd, name)
	if errors.Is(serr, unix.ENOENT) {
		return nil
	}
	if serr != nil || !i.IsDir() {
		return err
	}
	// Entries added while this runs make the rmdir fail; look again a
	// few times before giving up.
	for try := 0; ; try++ {
		first := removeEntriesAt(dirfd, name)
		err := unix.Unlinkat(dirfd, name, unix.AT_REMOVEDIR)
		switch {
		case err == nil || errors.Is(err, unix.ENOENT):
			return nil
		case first != nil:
			return first
		case !errors.Is(err, unix.ENOTEMPTY) || try == 3:
			return err
		}
	}
}

// removeEntriesAt empties the directory name in dirfd.
func removeEntriesAt(dirfd int, name string) error {
	fd, err := openatRetry(dirfd, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	d := os.NewFile(uintptr(fd), name)
	defer d.Close()
	names, first := d.Readdirnames(-1)
	for _, n := range names {
		if err := removeAllAt(fd, n); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// renameChecked renames between two checked paths. Like os.Rename it
// does not replace a directory.
func renameChecked(from, to string, _ allowFunc) error {
	return atParent("rename", from, nil, func(fromDir int, fromName string) error {
		toDir, toName, err := openParentAt(to, nil)
		if err != nil {
			return err
		}
		defer unix.Close(toDir)
		if ti, err := lstatAt(toDir, toName); err == nil && ti.IsDir() {
			fi, err := lstatAt(fromDir, fromName)
			if err != nil {
				return err
			}
			if from == to || fi.st.Dev != ti.st.Dev || fi.st.Ino != ti.st.Ino {
				return unix.EEXIST
			}
		}
		return unix.Renameat(fromDir, fromName, toDir, toName)
	})
}
