package storage

import (
	"context"
	"errors"
)

// Test-only exports for the external storage_test package.

// OpenTestDB opens a fresh migrated database on the backend the run
// targets; see openTestDB.
var OpenTestDB = openTestDB

// OnPostgres reports whether this run targets PostgreSQL.
var OnPostgres = onPostgres

// SkipOnPostgres skips a test of SQLite-only behaviour in a PostgreSQL run.
var SkipOnPostgres = skipOnPostgres

// EncodeCursorForTest makes a cursor of a key.
var EncodeCursorForTest = encodeCursor

// TimelineAuthKinds are the kinds of login events a timeline shows.
var TimelineAuthKinds = append(append([]string{}, authKindsLogins...), authKindsFailed...)

// SearchHistoryBothWays searches with the index and through the table, and
// says which way Search takes.
func SearchHistoryBothWays(ctx context.Context, db *DB, f CommandHistorySearch) (index, scan *CommandHistoryPage, scans bool, err error) {
	r := db.CommandHistory()
	where, args := f.where(AllHosts())
	var errs [3]error
	index, errs[0] = r.page(ctx, where, args, f.Limit, f.Offset, nil)
	scan, errs[1] = r.scanPage(ctx, where, args, f.Limit, f.Offset)
	scans, errs[2] = r.scans(ctx, f)
	return index, scan, scans, errors.Join(errs[:]...)
}

// HostUnlinkedSQL is the condition for a host without an open link.
var HostUnlinkedSQL = hostUnlinkedSQL

// HistorySearchWhere is the condition of a search over all hosts.
func HistorySearchWhere(f CommandHistorySearch) (string, []any) { return f.where(AllHosts()) }
