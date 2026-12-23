//go:build windows

package plugin

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// uploadDir is the folder that holds an upload's target and its part file,
// held in place (pinDir) while a step uses paths below it.
type uploadDir struct {
	pin  windows.Handle
	path string
}

func openUploadDir(path string, allow allowFunc) (*uploadDir, error) {
	dir := filepath.Dir(path)
	pin, err := pinDir(dir, filepath.Base(path), allow)
	if err != nil {
		return nil, err
	}
	return &uploadDir{pin: pin, path: dir}, nil
}

func (d *uploadDir) Close() { _ = windows.CloseHandle(d.pin) }

func (d *uploadDir) lstat(name string) (fs.FileInfo, error) {
	return os.Lstat(filepath.Join(d.path, name))
}

// open opens the regular file called name to read and write. There is no
// flag against following a link, so the opened file is compared with what
// has the name.
func (d *uploadDir) open(name string) (*os.File, error) {
	path := filepath.Join(d.path, name)
	seen, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !seen.Mode().IsRegular() {
		return nil, &fs.PathError{Op: "open", Path: path, Err: errNotRegularFile}
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err == nil && !os.SameFile(seen, info) {
		err = &fs.PathError{Op: "open", Path: path, Err: errNotRegularFile}
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

func (d *uploadDir) create(name string, mode fs.FileMode) (*os.File, error) {
	return os.OpenFile(filepath.Join(d.path, name), os.O_RDWR|os.O_CREATE|os.O_EXCL, mode)
}

func (d *uploadDir) remove(name string) error { return os.Remove(filepath.Join(d.path, name)) }

func (d *uploadDir) rename(from, to string) error {
	return os.Rename(filepath.Join(d.path, from), filepath.Join(d.path, to))
}

func (*uploadDir) sync() {}

// fileID: os.FileInfo does not give the file index here, so the part
// file is known by its random name and its size and time alone.
func (*uploadDir) fileID(fs.FileInfo) string { return "" }

func leadsElsewhere(error) bool { return false }

func diskOf(dir string) string { return filepath.VolumeName(dir) }

func isDiskFull(err error) bool {
	return errors.Is(err, windows.ERROR_DISK_FULL) || errors.Is(err, windows.ERROR_HANDLE_DISK_FULL)
}

func syncDir(string) {}
