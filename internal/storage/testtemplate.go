package storage

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"sync"

	"modernc.org/sqlite"
)

// Tests open thousands of databases, and running every migration for each
// of them took most of the time of the suites. In a test binary the first
// one runs them all, and what Open finds empty after it gets a copy. A
// server never does this: testing.Testing is false there. The tests of the
// migrations name their release (openWith, openURLWith) and run them.

// sqliteTemplate is the address of the migrated in-memory database to copy.
// Its handle stays open, or the database would be gone.
var sqliteTemplate = sync.OnceValues(func() (string, error) {
	dsn := buildDSN(":memory:")
	connector, err := newSQLiteConnector(dsn)
	if err != nil {
		return "", err
	}
	return dsn, runMigrations(sql.OpenDB(connector), sqliteDialect{})
})

// copyingTemplate is held from the look whether a database is empty until it
// is filled: tests open the same new file twice at once.
var copyingTemplate sync.Mutex

// copyTestTemplate fills the database if it is empty.
func copyTestTemplate(raw *sql.DB, connector driver.Connector) error {
	template, err := sqliteTemplate()
	if err != nil {
		return err
	}
	copyingTemplate.Lock()
	defer copyingTemplate.Unlock()
	var tables int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM sqlite_master`).Scan(&tables); err != nil || tables > 0 {
		return err
	}
	conn, err := connector.Connect(context.Background())
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	restorer := conn.(*sqliteConn).sqliteDriverConn.(interface {
		NewRestore(from string) (*sqlite.Backup, error)
	})
	backup, err := restorer.NewRestore(template)
	if err != nil {
		return fmt.Errorf("copy the test template: %w", err)
	}
	_, err = backup.Step(-1)
	if ferr := backup.Finish(); err == nil {
		err = ferr
	}
	if err != nil {
		return fmt.Errorf("copy the test template: %w", err)
	}
	return nil
}
