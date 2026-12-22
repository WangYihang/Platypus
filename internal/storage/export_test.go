package storage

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
