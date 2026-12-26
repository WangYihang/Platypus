// Package backup makes a backup of a server, also while it runs, and restores
// one. See docs/design/backup-and-upgrade.md.
//
// A backup is a tar.gz, inside an age file unless it is made without a
// password:
//
//	backup.json     first: what this is (Manifest)
//	platypus.db     a copy of the SQLite database
//	files/...       the data directory
//	keys/...        ca.kek, and the server's own certificate and its key
//	SHA256SUMS      last: without it the backup is not complete
package backup

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

const (
	manifestName = "backup.json"
	databaseName = "platypus.db"
	filesPrefix  = "files/"
	keysPrefix   = "keys/"
	sumsName     = "SHA256SUMS"

	kekName = "ca.kek"

	// The format changes when an older server could not restore the result: 2
	// is the backup of an edition, which v2.7.0 would put in place and then
	// not start with.
	formatOpen, formatEdition = 1, 2

	asidePrefix = "before-restore-"
	workPrefix  = ".backup-"
)

// Manifest is backup.json.
type Manifest struct {
	Format  int    `json:"format"`
	Version string `json:"version"`
	Schema  int64  `json:"schema"`
	// Edition is that of the database, "" for the open one, and EditionSchema
	// the version of its own tables.
	Edition       string    `json:"edition,omitempty"`
	EditionSchema int64     `json:"edition_schema,omitempty"`
	At            time.Time `json:"at"`
	// Database is false when it is PostgreSQL, which pg_dump backs up.
	Database bool `json:"database"`
	Keys     bool `json:"keys"`
	// KEK marks which key the database needs (cryptobox.Mark).
	KEK string `json:"kek"`
	// LeftOut are the entries of the data directory that are not in here. A
	// restore leaves those of the server alone.
	LeftOut []string `json:"left_out"`
	// Bucket has the objects of a server with S3 storage.
	Bucket string `json:"bucket,omitempty"`
	// Parts are what Create wrote, for people to look at.
	Parts []Part `json:"-"`
}

// Part is the database, the keys, or an entry of the data directory.
type Part struct {
	Name  string
	Files int
	Bytes int64
}

// neverIn is what the server fetches or makes again, what is of no use after a
// restore, and the files sent to hosts, which are to be gone after 7 days.
var neverIn = []string{"release-cache", "geo", "vulnerabilities/downloaded", "spool", "bulk-files", "bootstrap.secret", "lost+found"}

var keyFiles = []string{"cert.pem", "key.pem"}

// layout says where the parts of a server are.
type layout struct {
	dataDir string
	// database is the SQLite file, "" with PostgreSQL.
	database string
	kekFile  string
}

func layoutOf(cfg *config.Options) layout {
	l := layout{dataDir: cfg.DataDir, kekFile: cfg.CAKEKFile}
	if url := cfg.DatabaseDSN(); storage.IsSQLite(url) {
		l.database = storage.SQLiteFile(url)
	}
	if cfg.Dev && l.kekFile == "" {
		l.kekFile = cfg.CAKEKPath()
	}
	return l
}

// own reports whether an entry of the data directory is handled by name or is
// left over from a backup or a restore.
func (l layout) own(name string) bool {
	path := filepath.Join(l.dataDir, name)
	if l.database != "" && (samePath(path, l.database) || samePath(path, l.database+"-wal") || samePath(path, l.database+"-shm")) {
		return true
	}
	return name == kekName || l.kekFile != "" && samePath(path, l.kekFile) ||
		strings.HasPrefix(name, asidePrefix) || strings.HasPrefix(name, workPrefix)
}

// databaseFiles are the files of the SQLite database, which may lie in a folder
// of the data directory. A process that has it open must not open and close
// them itself: that drops the locks of SQLite.
func (l layout) databaseFiles() []os.FileInfo {
	var out []os.FileInfo
	if l.database == "" {
		return nil
	}
	for _, end := range []string{"", "-wal", "-shm"} {
		if st, err := os.Stat(l.database + end); err == nil {
			out = append(out, st)
		}
	}
	return out
}

func isOneOf(path string, files []os.FileInfo) bool {
	if len(files) == 0 {
		return false
	}
	st, err := os.Stat(path)
	return err == nil && slices.ContainsFunc(files, func(f os.FileInfo) bool { return os.SameFile(f, st) })
}

func samePath(a, b string) bool {
	a, errA := filepath.Abs(a)
	b, errB := filepath.Abs(b)
	return errA == nil && errB == nil && a == b
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return !errors.Is(err, fs.ErrNotExist)
}
