package plugin

import (
	"errors"
	"io/fs"
	"os"
)

// Opening what was checked.
//
// checkFSReadPath, checkFSReadlinkPath and checkFSWritePath turn a
// request into a path that has no symlinks left and is inside the
// allowlist. That path is not resolved a second time: every fs host
// function goes through one of these, implemented per platform
// (host_fs_at_unix.go, host_fs_at_windows.go):
//
//	openFileChecked, openDirChecked, lstatChecked, readlinkChecked,
//	createFileChecked, mkdirChecked, chmodChecked, removeChecked,
//	renameChecked
//
// On unix they walk the path one component at a time with O_NOFOLLOW
// and act relative to the parent directory they arrive at, so a link
// anywhere in the path is an error and not followed. Windows has no
// such walk in its documented API: there the opened handle is asked for
// its final path, which must be the checked path or inside the
// allowlist too (the allow argument; unix does not need it).

// allowFunc reports whether a resolved path is inside the allowlist the
// caller checks against: pctx.fsReadAllowed or pctx.fsWriteAllowed.
type allowFunc func(resolved string) bool

// errNotRegularFile refuses a FIFO, socket or device: opening one can
// block or have side effects, and none has contents to read or write
// the way the fs host functions do.
var errNotRegularFile = errors.New("not_regular_file")

// specialFile reports whether m is neither a regular file nor a
// directory, judged after links are resolved.
func specialFile(m fs.FileMode) bool {
	return m&(fs.ModeNamedPipe|fs.ModeSocket|fs.ModeDevice|fs.ModeCharDevice|fs.ModeSymlink) != 0
}

// truncateOpened empties f when asked to, after the open has established
// which file it is.
func truncateOpened(f *os.File, truncate bool) (*os.File, error) {
	if !truncate {
		return f, nil
	}
	st, err := f.Stat()
	if err == nil && st.Size() > 0 {
		err = f.Truncate(0)
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}
