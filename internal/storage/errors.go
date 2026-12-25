package storage

import (
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"modernc.org/sqlite"
	sqlite3lib "modernc.org/sqlite/lib"
)

// ErrNotFound is returned by repo methods when a single-row lookup yields no
// rows. Handlers map it to a 404; other errors propagate as 500. Keeping it
// as a sentinel (not a wrapping type) lets callers use == for simplicity.
var ErrNotFound = errors.New("storage: not found")

// ErrRoleBuiltin is returned by RoleRepo.Delete when the caller tries
// to delete a role marked is_builtin=1. Builtin roles are part of the
// product surface (referenced by the bootstrap seed user, by docs);
// editing the permission set is fine, but the row itself stays.
var ErrRoleBuiltin = errors.New("storage: role is builtin and cannot be deleted")

// ErrRoleInUse is returned by RoleRepo.Delete when the caller tries to
// delete a role still referenced by users.role or
// project_members.role. The handler maps this to 409 Conflict and
// surfaces the count of references so the operator can reassign
// before retrying.
var ErrRoleInUse = errors.New("storage: role is still assigned to users or project members")

// ErrInvalidCursor is returned by keyset-paged list methods when the
// caller's cursor does not decode. Handlers map it to a 400.
var ErrInvalidCursor = errors.New("storage: invalid cursor")

// ErrInvalidSort is returned by list methods asked for an order they do
// not have.
var ErrInvalidSort = errors.New("storage: cannot sort by this")

// IsUniqueViolation reports whether err is a UNIQUE or PRIMARY KEY
// constraint failure, from either backend: SQLSTATE 23505 on PostgreSQL,
// SQLITE_CONSTRAINT_UNIQUE / _PRIMARYKEY on SQLite. Handlers use it to
// turn a duplicate name into 409 Conflict instead of 500.
func IsUniqueViolation(err error) bool {
	_, ok := uniqueViolation(err)
	return ok
}

// uniqueViolation reports whether err is a unique violation and returns
// what names the violated constraint: the constraint (index) name on
// PostgreSQL, the "table.col, …" list in the message on SQLite.
func uniqueViolation(err error) (string, bool) {
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		return pgErr.ConstraintName, pgErr.Code == pgUniqueViolation
	}
	if sqliteErr, ok := errors.AsType[*sqlite.Error](err); ok {
		code := sqliteErr.Code()
		return sqliteErr.Error(), code == sqlite3lib.SQLITE_CONSTRAINT_UNIQUE ||
			code == sqlite3lib.SQLITE_CONSTRAINT_PRIMARYKEY
	}
	return "", false
}

// pgUniqueViolation is the SQLSTATE of unique_violation.
const pgUniqueViolation = "23505"

// ErrRefused is an error of a write that fails however often it is tried.
var ErrRefused = errors.New("storage: refused")

// IsRefused reports whether a write failed for what was to be written, or for
// good, so that there is no use in trying it again. All else counts as a
// database that is busy or away.
func IsRefused(err error) bool {
	if errors.Is(err, ErrRefused) {
		return true
	}
	if e, ok := errors.AsType[*pgconn.PgError](err); ok && len(e.Code) == 5 {
		// Not supported, data, constraints, no such table, limits, internal.
		return slices.Contains([]string{"0A", "22", "23", "42", "54", "XX"}, e.Code[:2])
	}
	if e, ok := errors.AsType[*sqlite.Error](err); ok {
		return !slices.Contains([]int{
			sqlite3lib.SQLITE_BUSY, sqlite3lib.SQLITE_LOCKED, sqlite3lib.SQLITE_IOERR, sqlite3lib.SQLITE_FULL, sqlite3lib.SQLITE_CANTOPEN,
			sqlite3lib.SQLITE_READONLY, sqlite3lib.SQLITE_NOMEM, sqlite3lib.SQLITE_INTERRUPT, sqlite3lib.SQLITE_PROTOCOL,
		}, e.Code()&0xff)
	}
	// database/sql has no names for these.
	return err != nil && (err.Error() == "sql: database is closed" || strings.Contains(err.Error(), "sql: Scan error"))
}

// NotStored reports whether the database itself answered a write with an error.
// After a timeout or a lost connection nobody knows whether it is stored.
func NotStored(err error) bool {
	if _, ok := errors.AsType[*pgconn.PgError](err); ok {
		return true
	}
	e, ok := errors.AsType[*sqlite.Error](err)
	return ok && e.Code()&0xff != sqlite3lib.SQLITE_INTERRUPT
}
