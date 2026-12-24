package backup

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/shirou/gopsutil/v4/disk"

	"github.com/WangYihang/Platypus/internal/storage"
)

// WriteWhole writes path only as a whole: a backup that breaks off does not
// get the name of a good one.
func WriteWhole(path string, write func(io.Writer) error) error {
	part := path + ".part"
	f, err := os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600) //nolint:gosec // G304: the caller's own path
	if err != nil {
		return err
	}
	if err := errors.Join(f.Chmod(0o600), write(f), f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(part))
	}
	return os.Rename(part, path)
}

// Counter counts what is written to W.
type Counter struct {
	W io.Writer
	N int64
}

func (c *Counter) Write(p []byte) (int, error) {
	n, err := c.W.Write(p)
	c.N += int64(n)
	return n, err
}

// NoSpaceError means that a disk has too little room.
type NoSpaceError struct {
	Dir        string
	Free, Need uint64
}

func (e *NoSpaceError) Error() string {
	if e.Free == 0 {
		return e.Dir + " has not enough room"
	}
	return fmt.Sprintf("%s has %d MB free, and up to %d MB are needed", e.Dir, e.Free>>20, e.Need>>20)
}

// EnoughSpace checks that copies of the database fit beside it.
func EnoughSpace(database string, copies uint64) error {
	st, err := os.Stat(database)
	if err != nil {
		return err
	}
	return freeFor(filepath.Dir(database), copies*uint64(st.Size())) //nolint:gosec // G115: a size
}

// keepFree is what a running server leaves free on its disk for itself.
const keepFree = 64 << 20

// freeOn is how many bytes are free on the disk of dir. Only tests change it.
var freeOn = func(dir string) (uint64, error) {
	usage, err := disk.Usage(dir)
	if err != nil {
		return 0, err
	}
	return usage.Free, nil
}

func freeFor(dir string, need uint64) error {
	free, err := freeOn(dir)
	if err != nil {
		return nil //nolint:nilerr // not known: the writing itself fails then
	}
	if free < need {
		return &NoSpaceError{Dir: dir, Free: free, Need: need}
	}
	return nil
}

// roomIn is how much of a disk a running server may fill, 1 when there is
// nothing.
func roomIn(dir string) int64 {
	free, err := freeOn(dir)
	if err != nil {
		return 0 // not known: the writing itself fails then
	}
	return max(int64(free)-keepFree, 1) //nolint:gosec // G115: a size
}

func isNoSpace(err error) bool {
	_, known := errors.AsType[*NoSpaceError](err)
	return known || errors.Is(err, syscall.ENOSPC) || storage.IsDiskFull(err)
}
