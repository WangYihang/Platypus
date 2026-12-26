package storage

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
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
	// CleanedTexts had a NUL or broken UTF-8, which an older server stored in
	// SQLite; they have U+FFFD in its place now.
	CleanedTexts int64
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
		n, cleaned, err := copyTableRows(ctx, src, conn, tx, t)
		if err != nil {
			return nil, fmt.Errorf("copy %s: %w", t, err)
		}
		report.Tables = append(report.Tables, TableCount{Table: t, Rows: n})
		report.CleanedTexts += cleaned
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
func copyTableRows(ctx context.Context, src *DB, conn *sql.Conn, tx *sql.Tx, table string) (copied, cleaned int64, err error) {
	cols, err := targetColumns(ctx, tx, table)
	if err != nil {
		return 0, 0, err
	}
	names, quoted := make([]string, len(cols)), make([]string, len(cols))
	for i, c := range cols {
		names[i], quoted[i] = c.name, quoteIdent(c.name)
	}
	query := `SELECT ` + strings.Join(quoted, ", ") + ` FROM ` + quoteIdent(table)
	rows, err := src.QueryContext(ctx, query)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = rows.Close() }()
	source := newCopySource(rows, cols)
	err = conn.Raw(func(c any) error {
		pg, err := pgxConn(c)
		if err != nil {
			return err
		}
		copied, err = pg.CopyFrom(ctx, pgx.Identifier{table}, names, pgx.CopyFromFunc(source.next))
		return err
	})
	if err != nil {
		return 0, 0, source.explain(ctx, src, query, table, err)
	}
	copied, err = verifyCount(ctx, src, tx, table, copied)
	return copied, source.cleaned, err
}

// copySource gives rows of SQLite the types of cols.
type copySource struct {
	rows          *sql.Rows
	cols          []copyColumn
	vals, ptrs    []any
	read, cleaned int64
}

func newCopySource(rows *sql.Rows, cols []copyColumn) *copySource {
	c := &copySource{rows: rows, cols: cols, vals: make([]any, len(cols)), ptrs: make([]any, len(cols))}
	for i := range c.vals {
		c.ptrs[i] = &c.vals[i]
	}
	return c
}

func (c *copySource) next() ([]any, error) {
	if !c.rows.Next() {
		return nil, c.rows.Err()
	}
	c.read++
	if err := c.rows.Scan(c.ptrs...); err != nil {
		return nil, err
	}
	for i, v := range c.vals {
		v = copyValue(v, c.cols[i].dataType)
		if s, ok := v.(string); ok && !isStorable(s) {
			v = storableText(s)
			c.cleaned++
		}
		c.vals[i] = pgValue(v)
	}
	return c.vals, nil
}

const pgQueryCanceled = "57014"

var copyLine = regexp.MustCompile(`, line (\d+)`)

// explain adds to err which row it is about: the one PostgreSQL names by its
// number, or the last one read when pgx could not send it and broke off.
func (c *copySource) explain(ctx context.Context, src *DB, query, table string, err error) error {
	row := c.read
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok {
		if at := copyLine.FindStringSubmatch(pg.Where); at != nil {
			row, _ = strconv.ParseInt(at[1], 10, 64)
		} else if pg.Code != pgQueryCanceled {
			return err
		}
	}
	_ = c.rows.Close() // it may have the only connection
	keys, kerr := primaryKey(ctx, src, table)
	if kerr != nil || len(keys) == 0 || row < 1 {
		return err
	}
	// The same query gives the same order, as nothing else writes the source.
	if src.QueryRowContext(ctx, query+` LIMIT 1 OFFSET ?`, row-1).Scan(c.ptrs...) != nil {
		return err
	}
	for i, col := range c.cols {
		if at := slices.Index(keys, col.name); at >= 0 {
			keys[at] = fmt.Sprintf("%s = %q", col.name, fmt.Sprint(c.vals[i]))
		}
	}
	return fmt.Errorf("row with %s: %w", strings.Join(keys, ", "), err)
}

// primaryKey names the columns of a table's key in SQLite.
func primaryKey(ctx context.Context, db *DB, table string) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT name FROM pragma_table_info(?) WHERE pk > 0 ORDER BY pk`, table)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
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
