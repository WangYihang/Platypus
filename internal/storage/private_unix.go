//go:build unix

package storage

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"syscall"

	"github.com/WangYihang/Platypus/internal/log"
)

// SecureSQLiteFiles makes the files of the SQLite database that rawURL
// names readable and writable by their owner only. The server calls it
// at start, before it opens the database; a file of another user is left
// as it is, with a warning. It does nothing for PostgreSQL.
func SecureSQLiteFiles(rawURL string) {
	path := sqliteFile(rawURL)
	if path == "" {
		return
	}
	// Open creates a new file as 0600 itself, unless a file: URI names it.
	if !strings.Contains(rawURL, "mode=") {
		createPrivate(path)
	}
	for _, name := range []string{path, path + "-wal", path + "-shm"} {
		was, err := makePrivate(name)
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			log.L.Warn("database file is open to other users and its mode could not be changed", "file", name, "error", err.Error())
		case was != 0:
			log.L.Info("database file is now readable by its owner only", "file", name, "was", was.String())
		}
	}
}

var errOtherOwner = errors.New("it belongs to another user")

// makePrivate takes the access of group and others from a file of ours.
// was is its mode before, 0 when there was nothing to do.
func makePrivate(name string) (was fs.FileMode, err error) {
	st, err := os.Stat(name)
	if err != nil {
		return 0, err
	}
	mode := st.Mode().Perm()
	if !st.Mode().IsRegular() || mode&0o077 == 0 {
		return 0, nil
	}
	if sys, ok := st.Sys().(*syscall.Stat_t); !ok || int(sys.Uid) != os.Geteuid() {
		return 0, errOtherOwner
	}
	return mode, os.Chmod(name, mode&0o700)
}

// WarnOpenDataDir logs a warning when users other than the owner and the
// group of dir can enter or list it. The group is left alone: Kubernetes
// gives it access to a volume (fsGroup).
func WarnOpenDataDir(dir string) {
	st, err := os.Stat(dir)
	if err != nil || st.Mode().Perm()&0o007 == 0 {
		return
	}
	log.L.Warn("data directory is open to every user of this machine; run chmod o-rwx on it",
		"dir", dir, "mode", st.Mode().Perm().String())
}
