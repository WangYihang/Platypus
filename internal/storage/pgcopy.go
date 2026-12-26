package storage

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// CopyOptions tunes CopySQLiteToPostgres.
type CopyOptions struct {
	// Overwrite empties every target table first. Without it a target
	// that holds data beyond the seed rows its migrations insert is
	// refused, so a populated database is never silently merged into.
	Overwrite bool
	// Progress, when set, receives one line per copied table.
	Progress io.Writer
}

// CopyReport lists the copied tables and their row counts, in copy order.
type CopyReport struct {
	Tables []TableCount
}

// TableCount is one table's verified row count.
type TableCount struct {
	Table string
	Rows  int64
}

// ErrTargetNotEmpty is returned by CopySQLiteToPostgres when the target
// already holds data and CopyOptions.Overwrite is not set.
var ErrTargetNotEmpty = errors.New("target database is not empty")

// seedTables are filled by the migrations themselves; their rows are
// replaced by the source's (which may carry edited or custom roles).
var seedTables = map[string]bool{"permissions": true, "roles": true, "role_permissions": true}

// CopySQLiteToPostgres copies every row, for `platypus-server db
// migrate-to-postgres`. Both databases must be open, thus migrated, and no
// server may use them.
//
// It is one transaction on the target with every count checked, so a failed
// run can simply be repeated. Triggers are off, as the source already has what
// they would derive; afterwards the search vectors are rebuilt and the
// sequences moved past the copied ids. Indexes and foreign keys are made anew
// after the rows, which takes a fraction of the time that each row would.
func CopySQLiteToPostgres(ctx context.Context, src, dst *DB, opts CopyOptions) (*CopyReport, error) {
	if dialectOf(src) != dialectSQLite || dialectOf(dst) != dialectPostgres {
		return nil, errors.New("copy: source must be SQLite and target PostgreSQL")
	}
	if err := sameSchemaVersion(ctx, src, dst); err != nil {
		return nil, err
	}
	conn, err := dst.writer.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	progress := opts.Progress
	if progress == nil {
		progress = io.Discard
	}
	report, err := copyAll(ctx, src, conn, tx, opts.Overwrite, progress)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	// Until autovacuum comes to it, PostgreSQL would plan for empty tables.
	if _, err := conn.ExecContext(ctx, "VACUUM ANALYZE"); err != nil {
		_, _ = fmt.Fprintf(progress, "all is copied, but VACUUM ANALYZE failed; run it yourself: %v\n", err)
	}
	return report, nil
}

// copyAll copies every table within tx, whose connection is conn.
func copyAll(ctx context.Context, src *DB, conn *sql.Conn, tx *sql.Tx, overwrite bool, progress io.Writer) (*CopyReport, error) {
	tables, err := copyOrder(ctx, tx)
	if err != nil {
		return nil, err
	}
	if err := checkSourceTables(ctx, src, tables); err != nil {
		return nil, err
	}
	if err := clearTarget(ctx, tx, tables, overwrite); err != nil {
		return nil, err
	}
	rebuild, err := dropForCopy(ctx, tx)
	if err != nil {
		return nil, err
	}
	report := &CopyReport{}
	for _, t := range tables {
		n, err := copyTableRows(ctx, src, conn, tx, t)
		if err != nil {
			return nil, fmt.Errorf("copy %s: %w", t, err)
		}
		report.Tables = append(report.Tables, TableCount{Table: t, Rows: n})
		_, _ = fmt.Fprintf(progress, "copied %-30s %d rows\n", t, n)
	}
	_, _ = fmt.Fprintf(progress, "building %d indexes and foreign keys\n", len(rebuild))
	return report, finishCopy(ctx, tx, tables, rebuild)
}

// dropForCopy drops the foreign keys, and the indexes that no constraint
// needs, and returns the statements that make them again.
func dropForCopy(ctx context.Context, tx *sql.Tx) (rebuild []string, err error) {
	const schema = `current_schema()::regnamespace`
	for _, kind := range []struct{ drop, create string }{
		{
			`SELECT format('ALTER TABLE %s DROP CONSTRAINT %I', conrelid::regclass, conname) FROM pg_constraint WHERE contype = 'f' AND connamespace = ` + schema + ` ORDER BY oid`,
			`SELECT format('ALTER TABLE %s ADD CONSTRAINT %I %s', conrelid::regclass, conname, pg_get_constraintdef(oid)) FROM pg_constraint WHERE contype = 'f' AND connamespace = ` + schema + ` ORDER BY oid`,
		},
		{
			`SELECT format('DROP INDEX %s', indexrelid::regclass) FROM ` + looseIndexes + ` ORDER BY indexrelid`,
			`SELECT pg_get_indexdef(indexrelid) FROM ` + looseIndexes + ` ORDER BY indexrelid`,
		},
	} {
		create, err := txStrings(ctx, tx, kind.create)
		if err != nil {
			return nil, err
		}
		drop, err := txStrings(ctx, tx, kind.drop)
		if err != nil {
			return nil, err
		}
		// The keys come after the indexes, which they are checked with.
		rebuild = append(create, rebuild...)
		if len(drop) == 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, strings.Join(drop, ";\n")); err != nil {
			return nil, err
		}
	}
	return rebuild, nil
}

const looseIndexes = `pg_index JOIN pg_class c ON c.oid = indexrelid WHERE c.relnamespace = current_schema()::regnamespace
	AND NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conindid = indexrelid)`

func sameSchemaVersion(ctx context.Context, src, dst *DB) error {
	sv, err := src.SchemaVersion(ctx)
	if err != nil {
		return fmt.Errorf("source: %w", err)
	}
	dv, err := dst.SchemaVersion(ctx)
	if err != nil {
		return fmt.Errorf("target: %w", err)
	}
	se, sev, err := src.Edition(ctx)
	if err != nil {
		return fmt.Errorf("source: %w", err)
	}
	de, dev, err := dst.Edition(ctx)
	if err != nil {
		return fmt.Errorf("target: %w", err)
	}
	if sv != dv || se != de || sev != dev {
		return fmt.Errorf("schema versions differ: source %s, target %s (run both with the same server version)", describeSchema(sv, se, sev), describeSchema(dv, de, dev))
	}
	return nil
}

func describeSchema(version int64, edition string, own int64) string {
	if edition == "" {
		return strconv.FormatInt(version, 10)
	}
	return fmt.Sprintf("%d with %s %d", version, edition, own)
}

// copyOrder returns the target's tables (minus the bookkeeping of migrations) so that
// every table comes after the tables its foreign keys reference.
func copyOrder(ctx context.Context, tx *sql.Tx) ([]string, error) {
	tables, err := txStrings(ctx, tx, `SELECT table_name FROM information_schema.tables
		WHERE table_schema = current_schema() AND table_type = 'BASE TABLE'
		  AND table_name NOT LIKE 'schema\_migrations%' AND table_name NOT LIKE 'schema\_contracts%' ORDER BY table_name`)
	if err != nil {
		return nil, err
	}
	edges, err := txStrings(ctx, tx, `SELECT c.conrelid::regclass::text || ' ' || c.confrelid::regclass::text
		  FROM pg_constraint c JOIN pg_namespace n ON n.oid = c.connamespace
		 WHERE c.contype = 'f' AND n.nspname = current_schema() AND c.conrelid != c.confrelid`)
	if err != nil {
		return nil, err
	}
	deps := make(map[string][]string)
	for _, e := range edges {
		child, parent, _ := strings.Cut(e, " ")
		child = strings.Trim(child, `"`)
		deps[child] = append(deps[child], strings.Trim(parent, `"`))
	}
	return topoSort(tables, deps)
}

// topoSort orders tables parents-first, alphabetically among equals.
func topoSort(tables []string, deps map[string][]string) ([]string, error) {
	done := make(map[string]bool, len(tables))
	var out []string
	for len(out) < len(tables) {
		progressed := false
		for _, t := range tables {
			if done[t] || !allDone(deps[t], done) {
				continue
			}
			done[t], progressed = true, true
			out = append(out, t)
		}
		if !progressed {
			return nil, errors.New("copy: foreign keys form a cycle")
		}
	}
	return out, nil
}

func allDone(ts []string, done map[string]bool) bool {
	for _, t := range ts {
		if !done[t] {
			return false
		}
	}
	return true
}

// checkSourceTables requires every target table in the source; the source
// may additionally hold SQLite-only tables (the FTS5 index), which are
// rebuilt rather than copied.
func checkSourceTables(ctx context.Context, src *DB, tables []string) error {
	have := make(map[string]bool)
	rows, err := src.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return err
		}
		have[n] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, t := range tables {
		if !have[t] {
			return fmt.Errorf("source has no table %s", t)
		}
	}
	return nil
}

// clearTarget disables user triggers and deletes every row, children
// first. Without overwrite only the migrations' seed rows may be there.
func clearTarget(ctx context.Context, tx *sql.Tx, tables []string, overwrite bool) error {
	for _, t := range tables {
		if _, err := tx.ExecContext(ctx, `ALTER TABLE `+quoteIdent(t)+` DISABLE TRIGGER USER`); err != nil {
			return err
		}
		if overwrite || seedTables[t] {
			continue
		}
		var hasRows bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM `+quoteIdent(t)+`)`).Scan(&hasRows); err != nil {
			return err
		}
		if hasRows {
			return fmt.Errorf("%w: table %s has rows (pass --truncate to replace them)", ErrTargetNotEmpty, t)
		}
	}
	for _, table := range slices.Backward(tables) {
		//nolint:gosec // G202: identifier from the catalog, quoted
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+quoteIdent(table)); err != nil {
			return fmt.Errorf("clear %s: %w", table, err)
		}
	}
	return nil
}

// copyTableRows copies one table and verifies the target's count against
// the source's. conn is the connection of tx.
func copyTableRows(ctx context.Context, src *DB, conn *sql.Conn, tx *sql.Tx, table string) (int64, error) {
	cols, err := targetColumns(ctx, tx, table)
	if err != nil {
		return 0, err
	}
	names, quoted := make([]string, len(cols)), make([]string, len(cols))
	for i, c := range cols {
		names[i], quoted[i] = c.name, quoteIdent(c.name)
	}
	rows, err := src.QueryContext(ctx, `SELECT `+strings.Join(quoted, ", ")+` FROM `+quoteIdent(table))
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	var copied int64
	err = conn.Raw(func(c any) error {
		pg, err := pgxConn(c)
		if err != nil {
			return err
		}
		copied, err = pg.CopyFrom(ctx, pgx.Identifier{table}, names, rowsForCopy(rows, cols))
		return err
	})
	if err != nil {
		return 0, err
	}
	return verifyCount(ctx, src, tx, table, copied)
}

// rowsForCopy gives rows of SQLite the types of cols.
func rowsForCopy(rows *sql.Rows, cols []copyColumn) pgx.CopyFromSource {
	vals, ptrs := make([]any, len(cols)), make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	return pgx.CopyFromFunc(func() ([]any, error) {
		if !rows.Next() {
			return nil, rows.Err()
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		for i, v := range vals {
			vals[i] = pgValue(copyValue(v, cols[i].dataType))
		}
		return vals, nil
	})
}

// pgxConn is what is within a connection of the pool.
func pgxConn(c any) (*pgx.Conn, error) {
	if traced, ok := c.(interface{ Raw() driver.Conn }); ok {
		c = traced.Raw()
	}
	pg, ok := c.(*pgConn)
	if !ok {
		return nil, fmt.Errorf("copy: %T is no connection to PostgreSQL", c)
	}
	return pg.Conn.Conn(), nil
}

func verifyCount(ctx context.Context, src *DB, tx *sql.Tx, table string, copied int64) (int64, error) {
	var want, got int64
	if err := src.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+quoteIdent(table)).Scan(&want); err != nil {
		return 0, err
	}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+quoteIdent(table)).Scan(&got); err != nil {
		return 0, err
	}
	if want != got || got != copied {
		return 0, fmt.Errorf("row count mismatch: source %d, copied %d, target %d", want, copied, got)
	}
	return got, nil
}

type copyColumn struct {
	name, dataType string
}

// targetColumns lists the target table's columns, minus the generated
// search vector (rebuilt by finishCopy).
func targetColumns(ctx context.Context, tx *sql.Tx, table string) ([]copyColumn, error) {
	rows, err := tx.QueryContext(ctx, `SELECT column_name, data_type FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = ? AND data_type != 'tsvector'
		ORDER BY ordinal_position`, table)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var cols []copyColumn
	for rows.Next() {
		var c copyColumn
		if err := rows.Scan(&c.name, &c.dataType); err != nil {
			return nil, err
		}
		cols = append(cols, c)
	}
	return cols, rows.Err()
}

// copyValue adapts a SQLite value to the target column: SQLite's loose
// typing can hand back bytes for a TEXT column or text for a BLOB one.
func copyValue(v any, dataType string) any {
	switch x := v.(type) {
	case []byte:
		if dataType == "text" {
			return string(x)
		}
		return x
	case string:
		if dataType == "bytea" {
			return []byte(x)
		}
	}
	return v
}

// finishCopy rebuilds what was dropped and what the disabled triggers would
// have maintained, moves identity sequences past the copied ids and re-enables triggers.
func finishCopy(ctx context.Context, tx *sql.Tx, tables, rebuild []string) error {
	if _, err := tx.ExecContext(ctx,
		`UPDATE activities SET search_vec = activities_search_vector(action, target_label, meta),
			search_full = activities_search_full(action, target_label, meta, full_command)`); err != nil {
		return fmt.Errorf("rebuild activity search index: %w", err)
	}
	for _, q := range rebuild {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("%s: %w", q, err)
		}
	}
	idents, err := txStrings(ctx, tx, `SELECT table_name || ' ' || column_name FROM information_schema.columns
		WHERE table_schema = current_schema() AND is_identity = 'YES'`)
	if err != nil {
		return err
	}
	sort.Strings(idents)
	for _, ic := range idents {
		t, c, _ := strings.Cut(ic, " ")
		//nolint:gosec // G202: identifiers from the catalog, quoted
		if _, err := tx.ExecContext(ctx, `SELECT setval(pg_get_serial_sequence(?, ?),
			COALESCE((SELECT MAX(`+quoteIdent(c)+`) FROM `+quoteIdent(t)+`), 0) + 1, false)`, t, c); err != nil {
			return fmt.Errorf("reset %s.%s sequence: %w", t, c, err)
		}
	}
	for _, t := range tables {
		if _, err := tx.ExecContext(ctx, `ALTER TABLE `+quoteIdent(t)+` ENABLE TRIGGER USER`); err != nil {
			return err
		}
	}
	return nil
}

func txStrings(ctx context.Context, tx *sql.Tx, query string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// quoteIdent double-quotes an identifier from the schema; quoting keeps
// reserved words such as "user" and "current_user" valid.
func quoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}
