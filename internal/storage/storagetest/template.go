package storagetest

import (
	"database/sql"
	"database/sql/driver"
	"errors"
	"sync"
	"time"

	"modernc.org/sqlite"

	"github.com/WangYihang/Platypus/internal/storage"
)

// Tests open thousands of databases, and running every migration for each
// of them took most of the time of the suites. In a test binary that has
// this package, storage.Open copies a migrated database into an empty one.
// The tests of the migrations name their release and run them all.

const template = "file:platypus-template?mode=memory&cache=shared"

func init() {
	storage.StuckForTest, storage.RefuseNestedForTest = 10*time.Second, true
	db, err := storage.Open(template)
	if err != nil {
		return // tests run the migrations themselves and say what is wrong
	}
	// The database is gone with its last connection, and the pool closes
	// idle ones after some minutes.
	db.SetConnMaxIdleTime(0)
	db.SetConnMaxLifetime(0)
	storage.FillForTest = copyTemplate
}

// Elsewhere runs fn in another goroutine and waits for it. It is for a test that
// uses the database on purpose while it holds a write transaction, which
// storage.RefuseNestedForTest refuses.
func Elsewhere(fn func() error) error {
	done := make(chan error)
	go func() { done <- fn() }()
	return <-done
}

// copying is held from the look whether a database is empty until it is
// filled: tests open the same new file twice at once.
var copying sync.Mutex

// copyTemplate also leaves the database one connection: what needs a second
// one while it holds the first hangs here, not on a busy server, where all
// others may wait for the first. A test that means to use more calls
// LimitConnections.
func copyTemplate(raw *sql.DB, conn driver.Conn) error {
	raw.SetMaxOpenConns(1)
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
	if err = errors.Join(err, backup.Finish()); err != nil {
		return err
	}
	// Without this, a lost template would only show as slow tests.
	return raw.QueryRow(`SELECT version FROM schema_migrations LIMIT 1`).Scan(new(int))
}
