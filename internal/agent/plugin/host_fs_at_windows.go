//go:build windows

package plugin

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// resolvesByFinalPath: see checkFSReadPath. EvalSymlinks fails here for
// reasons that say nothing about links (a parent that may not be
// listed, a volume without a drive letter), and what is opened is
// checked by its final path anyway.
const resolvesByFinalPath = true

var errFinalPathNotAllowed = errors.New("capability_denied: path_not_in_allowlist")

// finalPath is the path of the object h refers to, with every link and
// junction followed, in the form the allowlist uses.
func finalPath(h windows.Handle) (string, error) {
	buf := make([]uint16, windows.MAX_PATH)
	for {
		n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
		if err != nil {
			return "", err
		}
		if int(n) < len(buf) {
			break
		}
		buf = make([]uint16, n+1)
	}
	p := windows.UTF16ToString(buf)
	if rest, ok := strings.CutPrefix(p, `\\?\UNC\`); ok {
		return `\\` + rest, nil
	}
	return strings.TrimPrefix(p, `\\?\`), nil
}

// checkFinalPath verifies that h, opened as path, is path or lies in the
// allowlist. below is what the caller will use inside the directory h
// ("" for h itself).
func checkFinalPath(h windows.Handle, path, below string, allow allowFunc) error {
	final, err := finalPath(h)
	if err != nil {
		return err
	}
	if strings.EqualFold(final, path) || allow(filepath.Join(final, below)) {
		return nil
	}
	return errFinalPathNotAllowed
}

// finalForm returns the final path of an allowlist entry when it differs
// from the entry, so that an entry reached through a junction or a
// substituted drive still covers what is opened below it.
func finalForm(entry string) (string, bool) {
	h, err := openHandle(entry, 0)
	if err != nil {
		return "", false
	}
	defer windows.CloseHandle(h)
	final, err := finalPath(h)
	return final, err == nil && final != entry
}

func openHandle(path string, access uint32) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	share := uint32(windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE)
	if access != windows.FILE_LIST_DIRECTORY {
		share |= windows.FILE_SHARE_DELETE
	}
	return windows.CreateFile(p, access, share, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
}

// pinDir opens the checked directory dir and verifies its final path.
// While the handle is open neither dir nor a directory above it can be
// renamed or removed (no FILE_SHARE_DELETE), so operations by path below
// it reach the directory that was verified. When dir may not be listed
// the handle does not hold it in place but is verified all the same.
func pinDir(dir, below string, allow allowFunc) (windows.Handle, error) {
	h, err := openHandle(dir, windows.FILE_LIST_DIRECTORY)
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		h, err = openHandle(dir, 0)
	}
	if err != nil {
		return 0, &fs.PathError{Op: "open", Path: dir, Err: err}
	}
	if err := checkFinalPath(h, dir, below, allow); err != nil {
		_ = windows.CloseHandle(h)
		return 0, &fs.PathError{Op: "open", Path: dir, Err: err}
	}
	return h, nil
}

// inParent runs f while path's parent directory is pinned.
func inParent(path string, allow allowFunc, f func() error) error {
	h, err := pinDir(filepath.Dir(path), filepath.Base(path), allow)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return f()
}

// checkOpened closes f and fails unless it is a disk file or directory
// with an allowed final path.
func checkOpened(f *os.File, path string, allow allowFunc) (*os.File, error) {
	h := windows.Handle(f.Fd())
	typ, err := windows.GetFileType(h)
	if err == nil && typ != windows.FILE_TYPE_DISK {
		err = errNotRegularFile
	}
	if err == nil {
		err = checkFinalPath(h, path, "", allow)
	}
	if err != nil {
		_ = f.Close()
		return nil, &fs.PathError{Op: "open", Path: path, Err: err}
	}
	return f, nil
}

// openFileChecked opens the checked path for reading. A directory opens
// too; the caller tells it apart by its Stat.
func openFileChecked(path string, allow allowFunc) (*os.File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	return checkOpened(f, path, allow)
}

// createFileChecked opens the checked path for writing, creating it with
// perm when missing. O_EXCL makes the creation not follow a link, and
// the file is truncated only once its final path is verified.
func createFileChecked(path string, truncate bool, perm os.FileMode, allow allowFunc) (f *os.File, err error) {
	err = inParent(path, allow, func() (err error) {
		f, err = os.OpenFile(path, os.O_WRONLY, 0)
		if errors.Is(err, fs.ErrNotExist) {
			f, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	if f, err = checkOpened(f, path, allow); err != nil {
		return nil, err
	}
	return truncateOpened(f, truncate)
}

// fsDir is an open directory, pinned so that lookups by path below it
// stay in it.
type fsDir struct {
	f    *os.File
	pin  windows.Handle
	path string
}

func openDirChecked(path string, allow allowFunc) (*fsDir, error) {
	pin, err := pinDir(path, "", allow)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err == nil {
		f, err = checkOpened(f, path, allow)
	}
	if err != nil {
		_ = windows.CloseHandle(pin)
		return nil, err
	}
	return &fsDir{f: f, pin: pin, path: path}, nil
}

func (d *fsDir) Close() error {
	err := d.f.Close()
	_ = windows.CloseHandle(d.pin)
	return err
}

// lstat is the lstat of the entry called name.
func (d *fsDir) lstat(name string) (fs.FileInfo, error) {
	return os.Lstat(filepath.Join(d.path, name))
}

// entryInfo is the lstat of an entry read from d. The directory read
// already returned it.
func (d *fsDir) entryInfo(e fs.DirEntry) (fs.FileInfo, error) { return e.Info() }

// readlink reads the link called name.
func (d *fsDir) readlink(name string) (string, error) {
	return os.Readlink(filepath.Join(d.path, name))
}

// lstatChecked is the lstat of the checked path itself.
func lstatChecked(path string, allow allowFunc) (info fs.FileInfo, err error) {
	err = inParent(path, allow, func() (err error) {
		info, err = os.Lstat(path)
		return err
	})
	return info, err
}

// readlinkChecked reads the link at the checked path.
func readlinkChecked(path string, allow allowFunc) (target string, err error) {
	err = inParent(path, allow, func() (err error) {
		target, err = os.Readlink(path)
		return err
	})
	return target, err
}

// mkdirChecked creates the checked path as a directory. With parents it
// behaves like os.MkdirAll, starting from the deepest directory that
// exists.
func mkdirChecked(path string, perm os.FileMode, parents bool, allow allowFunc) error {
	if !parents {
		return inParent(path, allow, func() error { return os.Mkdir(path, perm) })
	}
	dir, below := path, ""
	for {
		pin, err := pinDir(dir, below, allow)
		if err == nil {
			defer windows.CloseHandle(pin)
			return os.MkdirAll(path, perm)
		}
		parent := filepath.Dir(dir)
		if !errors.Is(err, fs.ErrNotExist) || parent == dir {
			return err
		}
		dir, below = parent, filepath.Join(filepath.Base(dir), below)
	}
}

func chmodChecked(path string, mode os.FileMode, allow allowFunc) error {
	h, err := openHandle(path, windows.FILE_READ_ATTRIBUTES|windows.FILE_WRITE_ATTRIBUTES)
	if err != nil {
		return &fs.PathError{Op: "chmod", Path: path, Err: err}
	}
	f := os.NewFile(uintptr(h), path)
	defer f.Close()
	if err := checkFinalPath(h, path, "", allow); err != nil {
		return &fs.PathError{Op: "chmod", Path: path, Err: err}
	}
	return f.Chmod(mode)
}

// removeChecked removes the checked path: like os.RemoveAll with
// recursive, else like os.Remove. Links are removed, not followed.
func removeChecked(path string, recursive bool, allow allowFunc) error {
	if !recursive {
		return inParent(path, allow, func() error { return os.Remove(path) })
	}
	err := inParent(path, allow, func() error { return os.RemoveAll(path) })
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// renameChecked renames between two checked paths.
func renameChecked(from, to string, allow allowFunc) error {
	return inParent(from, allow, func() error {
		return inParent(to, allow, func() error { return os.Rename(from, to) })
	})
}
