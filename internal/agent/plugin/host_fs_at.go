package plugin

import (
	"errors"
	"io/fs"
	"os"
)

// Opening what was checked.
//
// findFSRead returns an fsTarget, which opens what it found. checkFSReadlinkPath
// and checkFSWritePath return a path without links and inside the allowlist. It
// is not resolved a second time: every other fs host function uses one of these,
// in host_fs_at_unix.go and host_fs_at_windows.go:
//
//	lstatChecked, readlinkChecked, createFileChecked, mkdirChecked,
//	chmodChecked, removeChecked, renameChecked
//
// On unix they walk the path one component at a time with O_NOFOLLOW, so a
// link anywhere in it is an error. Windows has no documented way to do that:
// there the opened handle is asked for its final path, which must be the
// checked one or inside the allowlist too (the allow argument).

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
