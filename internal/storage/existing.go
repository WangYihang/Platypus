package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/XSAM/otelsql"
	"modernc.org/sqlite"
)

// What commands do with the database of a server that may be running, or of
// another version: nothing here migrates it.

// OpenExisting opens a database as it is. A SQLite file must exist.
func OpenExisting(url string) (*DB, error) {
	dialect, isSQLite := dialectForURL(url)
	var raw *sql.DB
	if isSQLite {
		path := SQLiteFile(url)
		if _, err := os.Stat(path); err != nil {
			return nil, err
		}
		var err error
		if raw, err = sql.Open("sqlite", "file:"+path+"?mode=rw&_pragma=busy_timeout(5000)"); err != nil {
			return nil, err
		}
	} else {
		connector, err := newPGConnector(url, nil)
		if err != nil {
			return nil, fmt.Errorf("open postgres: %w", err)
		}
		raw = otelsql.OpenDB(connector, dbTraceOptions(dialect)...)
	}
	if err := raw.Ping(); err != nil {
		return nil, closeWith(raw, fmt.Errorf("open database: %w", err))
	}
	return &DB{DB: raw, Dialect: dialect, commonKeys: &commonSSHKeys{}}, nil
}

// IsSQLite reports whether url, as in --database-url, is a SQLite database.
func IsSQLite(url string) bool {
	_, isSQLite := dialectForURL(url)
	return isSQLite
}

// SQLiteFile is the path of the file behind a SQLite URL.
func SQLiteFile(url string) string {
	path := strings.TrimPrefix(sqlitePathFromURL(url), "file:")
	path, _, _ = strings.Cut(path, "?")
	return path
}

// CopySQLiteFile writes a consistent copy of an open SQLite database to dst,
// which must not exist. The server goes on writing meanwhile. The backup API of
// SQLite would start again with each write of another process.
func (db *DB) CopySQLiteFile(ctx context.Context, dst string) error {
	// An empty file is allowed, and so the copy is private from the start.
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // G304: the caller's own path
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, "VACUUM INTO ?", dst)
	return err
}

// SQLiteInUse reports whether another process has the database open. It
// leaves the journal mode DELETE; the server sets WAL again when it starts.
func (db *DB) SQLiteInUse(ctx context.Context) (bool, error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, "PRAGMA busy_timeout=500"); err != nil {
		return false, err
	}
	var mode string
	err = conn.QueryRowContext(ctx, "PRAGMA journal_mode=DELETE").Scan(&mode)
	if e, ok := errors.AsType[*sqlite.Error](err); ok && e.Code()&0xff == 5 { // SQLITE_BUSY
		return true, nil
	}
	return false, err
}

// IsDiskFull reports whether err is SQLite's for a disk without room.
func IsDiskFull(err error) bool {
	e, ok := errors.AsType[*sqlite.Error](err)
	return ok && e.Code()&0xff == 13 // SQLITE_FULL
}
