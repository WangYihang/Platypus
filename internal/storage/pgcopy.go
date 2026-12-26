package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"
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
// sequences moved past the copied ids.
func CopySQLiteToPostgres(ctx context.Context, src, dst *DB, opts CopyOptions) (*CopyReport, error) {
	if dialectOf(src) != dialectSQLite || dialectOf(dst) != dialectPostgres {
		return nil, errors.New("copy: source must be SQLite and target PostgreSQL")
	}
	if err := sameSchemaVersion(ctx, src, dst); err != nil {
		return nil, err
	}
	tx, err := dst.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	tables, err := copyOrder(ctx, tx)
	if err != nil {
		return nil, err
	}
	if err := checkSourceTables(ctx, src, tables); err != nil {
		return nil, err
	}
	if err := clearTarget(ctx, tx, tables, opts.Overwrite); err != nil {
		return nil, err
	}
	report := &CopyReport{}
	for _, t := range tables {
		n, err := copyTableRows(ctx, src, tx, t)
		if err != nil {
			return nil, fmt.Errorf("copy %s: %w", t, err)
		}
		report.Tables = append(report.Tables, TableCount{Table: t, Rows: n})
		if opts.Progress != nil {
			_, _ = fmt.Fprintf(opts.Progress, "copied %-30s %d rows\n", t, n)
		}
	}
	if err := finishCopy(ctx, tx, tables); err != nil {
		return nil, err
	}
	return report, tx.Commit()
}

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

// copyBatchParams bounds the placeholders of one multi-row INSERT, well
// under PostgreSQL's limit of 65535.
const copyBatchParams = 30000

// copyTableRows copies one table and verifies the target's count against
// the source's.
func copyTableRows(ctx context.Context, src *DB, tx *sql.Tx, table string) (int64, error) {
	cols, err := targetColumns(ctx, tx, table)
	if err != nil {
		return 0, err
	}
	names := make([]string, len(cols))
	for i, c := range cols {
		names[i] = quoteIdent(c.name)
	}
	rows, err := src.QueryContext(ctx, `SELECT `+strings.Join(names, ", ")+` FROM `+quoteIdent(table))
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	b := &rowBatcher{ctx: ctx, tx: tx, cols: cols,
		head: `INSERT INTO ` + quoteIdent(table) + ` (` + strings.Join(names, ", ") + `) VALUES `}
	if err := b.drain(rows); err != nil {
		return 0, err
	}
	return verifyCount(ctx, src, tx, table, b.total)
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

// rowBatcher accumulates source rows into multi-row INSERTs.
type rowBatcher struct {
	ctx   context.Context
	tx    *sql.Tx
	cols  []copyColumn
	head  string
	args  []any
	rows  int
	total int64
}

func (b *rowBatcher) drain(rows *sql.Rows) error {
	perBatch := max(1, copyBatchParams/len(b.cols))
	for rows.Next() {
		vals := make([]any, len(b.cols))
		ptrs := make([]any, len(b.cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		for i, v := range vals {
			b.args = append(b.args, copyValue(v, b.cols[i].dataType))
		}
		b.rows++
		if b.rows == perBatch {
			if err := b.flush(); err != nil {
				return err
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return b.flush()
}

func (b *rowBatcher) flush() error {
	if b.rows == 0 {
		return nil
	}
	var q strings.Builder
	q.WriteString(b.head)
	for r := 0; r < b.rows; r++ {
		if r > 0 {
			q.WriteString(", ")
		}
		q.WriteByte('(')
		for c := range b.cols {
			if c > 0 {
				q.WriteString(", ")
			}
			q.WriteByte('?')
		}
		q.WriteByte(')')
	}
	if _, err := b.tx.ExecContext(b.ctx, q.String(), b.args...); err != nil {
		return err
	}
	b.total += int64(b.rows)
	b.args, b.rows = b.args[:0], 0
	return nil
}

// copyValue adapts a SQLite value to the target column: SQLite's loose
// typing can hand back bytes for a TEXT column or text for a BLOB one.
func copyValue(v any, dataType string) any {
	switch x := v.(type) {
	case []byte:
		if dataType == "text" {
			return string(x)
		}
		return append([]byte(nil), x...)
	case string:
		if dataType == "bytea" {
			return []byte(x)
		}
	}
	return v
}

// finishCopy rebuilds what the disabled triggers would have maintained,
// moves identity sequences past the copied ids and re-enables triggers.
func finishCopy(ctx context.Context, tx *sql.Tx, tables []string) error {
	if _, err := tx.ExecContext(ctx,
		`UPDATE activities SET search_vec = activities_search_vector(action, target_label, meta),
			search_full = activities_search_full(action, target_label, meta, full_command)`); err != nil {
		return fmt.Errorf("rebuild activity search index: %w", err)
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
