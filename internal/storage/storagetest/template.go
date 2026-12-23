package storagetest

import (
	"database/sql"
	"database/sql/driver"
	"errors"
	"sync"

	"modernc.org/sqlite"

	"github.com/WangYihang/Platypus/internal/storage"
)

// Tests open thousands of databases, and running every migration for each
// of them took most of the time of the suites. In a test binary that has
// this package, storage.Open copies a migrated database into an empty one.
// The tests of the migrations name their release and run them all.

const template = "file:platypus-template?mode=memory&cache=shared"

func init() {
	// The handle stays open, or the database would be gone. If it cannot be
	// opened, tests run the migrations themselves and say what is wrong.
	if _, err := storage.Open(template); err == nil {
		storage.FillForTest = copyTemplate
	}
}

// copying is held from the look whether a database is empty until it is
// filled: tests open the same new file twice at once.
var copying sync.Mutex

func copyTemplate(raw *sql.DB, conn driver.Conn) error {
	copying.Lock()
	defer copying.Unlock()
	var tables int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM sqlite_master`).Scan(&tables); err != nil || tables > 0 {
		return err
	}
	backup, err := conn.(interface {
		NewRestore(from string) (*sqlite.Backup, error)
	}).NewRestore(template)
	if err != nil {
		return err
	}
	_, err = backup.Step(-1)
	return errors.Join(err, backup.Finish())
}
