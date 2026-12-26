package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"hash/crc32"
	"io/fs"
	"regexp"
)

// EditionSchema is what an edition has in the database besides the open one.
type EditionSchema struct {
	// Name is of small letters. The bookkeeping of the migrations is in
	// schema_migrations_<name> and schema_contracts_<name>.
	Name string
	// Files are migrations/NNNNNN_name[.postgres].sql, numbered from 1. They
	// run after those of the open edition, in the same transaction, and may
	// refer to its tables. Without files the database stays as it is.
	Files fs.FS
	// KeepActivity is a condition on a row of activities that retention
	// leaves alone, or "".
	KeepActivity string
}

// edition is nil in the open edition.
var edition *EditionSchema

var editionName = regexp.MustCompile(`^[a-z]{1,20}$`)

// UseEdition sets the edition of this program, or nil. It is called once,
// before a database is opened.
func UseEdition(e *EditionSchema) {
	if e != nil && !editionName.MatchString(e.Name) {
		panic("storage: the name of an edition is of small letters: " + e.Name)
	}
	edition = e
}

// ErrOtherEdition means that the database has tables, and maybe triggers and
// rules on who has access, that this program knows nothing of.
var ErrOtherEdition = errors.New("this database belongs to another edition of Platypus: start it with the program of that edition")

// editionMark is the version of the row in schema_contracts that an edition
// writes. What it requires stands for the name of the edition, and is higher
// than every schema, so that servers from before there were editions refuse
// the database too.
const editionMark = 1_000_000_000

func (e *EditionSchema) mark() int64 {
	if e == nil {
		return 0
	}
	return editionMark + int64(crc32.ChecksumIEEE([]byte(e.Name))%editionMark)
}

type rowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// editionOf is the mark in the database, 0 without one.
func editionOf(ctx context.Context, q rowQuerier) (int64, error) {
	var mark int64
	err := q.QueryRowContext(ctx, fmt.Sprintf(`SELECT COALESCE(MAX(requires), 0) FROM schema_contracts WHERE version = %d`, editionMark)).Scan(&mark)
	if err != nil {
		return 0, fmt.Errorf("read the edition of the database: %w", err)
	}
	if mark != 0 && mark != edition.mark() {
		return 0, ErrOtherEdition
	}
	return mark, nil
}

// Edition is the edition that the database belongs to and its schema there,
// "" for the open one. It fails with ErrOtherEdition when that is not the one
// of this program; a program of an edition takes a database of the open one.
func (db *DB) Edition(ctx context.Context) (name string, schema int64, err error) {
	mark, err := editionOf(ctx, db)
	if err != nil || mark == 0 {
		return "", 0, err
	}
	schema, err = schemaVersion(ctx, db, edition.suffix())
	return edition.Name, schema, err
}

// ExpectedEdition is the edition of this program and the schema that it
// migrates to, "" in the open edition.
func ExpectedEdition() (name string, schema int64, err error) {
	if edition == nil || edition.Files == nil {
		return "", 0, nil
	}
	schema, err = highestVersion(edition.Files)
	return edition.Name, schema, err
}

func (e *EditionSchema) suffix() string { return "_" + e.Name }

// applyEdition applies the pending migrations of the edition.
func applyEdition(ctx context.Context, tx *sql.Tx, dialect Dialect) (bool, error) {
	name, schema, err := ExpectedEdition()
	if err != nil || schema == 0 {
		return false, err
	}
	suffix := edition.suffix()
	if err := createBookkeeping(ctx, tx, suffix); err != nil {
		return false, err
	}
	current, err := schemaVersion(ctx, tx, suffix)
	if err != nil {
		return false, err
	}
	if err := checkContracts(ctx, tx, edition.Files, suffix); err != nil {
		return false, err
	}
	pending, err := loadMigrationsFrom(edition.Files, current, dialect.Name())
	if err != nil {
		return false, err
	}
	for _, mig := range pending {
		if err := applyMigration(ctx, tx, dialect, mig, suffix); err != nil {
			return false, fmt.Errorf("edition %s: %w", name, err)
		}
	}
	if current == 0 {
		insert := dialect.Rebind(`INSERT INTO schema_contracts(version, requires) VALUES (?, ?)`)
		if _, err := tx.ExecContext(ctx, insert, editionMark, edition.mark()); err != nil {
			return false, fmt.Errorf("mark the database as of edition %s: %w", name, err)
		}
	}
	return len(pending) > 0, nil
}

// notKept is the condition for the rows of the log that retention may delete.
func notKept() string {
	if edition == nil || edition.KeepActivity == "" {
		return ""
	}
	return ` AND NOT (` + edition.KeepActivity + `)`
}
