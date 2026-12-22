//go:build windows

package plugin

import (
	"errors"
	"io/fs"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// Windows has no such open flag; openPart compares the opened file with
// what Lstat saw instead.
const openNoFollow = 0

// fileID: os.FileInfo does not give the file index here, so the part
// file is known by its random name and its size and time alone.
func fileID(string, fs.FileInfo) string { return "" }

func diskOf(dir string) string { return filepath.VolumeName(dir) }

func isDiskFull(err error) bool {
	return errors.Is(err, windows.ERROR_DISK_FULL) || errors.Is(err, windows.ERROR_HANDLE_DISK_FULL)
}

func syncDir(string) {}
