package main

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/WangYihang/Platypus/internal/storage"
)

// dbCmd groups the offline database maintenance subcommands.
type dbCmd struct {
	MigrateToPostgres migrateToPostgresCmd `cmd:"" name:"migrate-to-postgres" help:"Copy a stopped server's SQLite data into a fresh PostgreSQL database."`
}

// migrateToPostgresCmd copies a stopped server's SQLite store into a
// PostgreSQL database, table by table, verifying row counts. The server must
// not be running against either database while this runs. The command is safe
// to re-run against an empty target; a non-empty target is refused unless
// --truncate is given. See docs/database.md.
type migrateToPostgresCmd struct {
	From     string `name:"from" required:"" placeholder:"PATH" help:"Source SQLite database file (the stopped server's <data-dir>/platypus.db)."`
	To       string `name:"to" required:"" placeholder:"URL" help:"Target PostgreSQL URL, e.g. postgres://user:pass@host:5432/platypus."`
	Truncate bool   `name:"truncate" help:"Empty each target table before copying. Without it, a non-empty target table aborts the migration."`
}

// runDBMigrate implements `platypus-server db migrate-to-postgres` and returns
// the process exit code.
func runDBMigrate(cmd migrateToPostgresCmd, out io.Writer) int {
	if !strings.HasPrefix(cmd.To, "postgres://") && !strings.HasPrefix(cmd.To, "postgresql://") {
		fmt.Fprintln(os.Stderr, "platypus-server: --to must be a postgres:// URL")
		return 1
	}
	if _, err := os.Stat(cmd.From); err != nil {
		fmt.Fprintf(os.Stderr, "platypus-server: --from %q: %v\n", cmd.From, err)
		return 1
	}

	src, err := storage.Open(cmd.From)
	if err != nil {
		fmt.Fprintln(os.Stderr, "platypus-server: open source sqlite:", err)
		return 1
	}
	defer src.Close()

	// OpenURL runs the Postgres migrations on the target, so the schema is in
	// place before any row is copied.
	dst, err := storage.OpenURL(cmd.To)
	if err != nil {
		fmt.Fprintln(os.Stderr, "platypus-server: open target postgres:", err)
		return 1
	}
	defer dst.Close()

	tables, err := migratableTables(src, dst)
	if err != nil {
		fmt.Fprintln(os.Stderr, "platypus-server:", err)
		return 1
	}

	for _, t := range tables {
		n, err := copyTable(src, dst, t, cmd.Truncate)
		if err != nil {
			fmt.Fprintf(os.Stderr, "platypus-server: copy %s: %v\n", t, err)
			return 1
		}
		fmt.Fprintf(out, "copied %-28s %d rows\n", t, n)
	}
	fmt.Fprintf(out, "done: %d tables copied\n", len(tables))
	return 0
}

// migratableTables returns the user tables present in both databases, in a
// deterministic order, excluding SQLite internals, the migration bookkeeping
// table (the target already has it from its own migrations) and FTS5 shadow
// tables (Postgres keeps full-text state in ordinary columns, not shadow
// tables).
func migratableTables(src, dst *storage.DB) ([]string, error) {
	have := make(map[string]bool)
	rows, err := dst.Query(
		`SELECT table_name FROM information_schema.tables WHERE table_schema = 'public'`)
	if err != nil {
		return nil, fmt.Errorf("list target tables: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		have[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	srcRows, err := src.Query(
		`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		return nil, fmt.Errorf("list source tables: %w", err)
	}
	defer srcRows.Close()
	var out []string
	for srcRows.Next() {
		var name string
		if err := srcRows.Scan(&name); err != nil {
			return nil, err
		}
		if name == "schema_migrations" || strings.Contains(name, "_fts") || !have[name] {
			continue
		}
		out = append(out, name)
	}
	if err := srcRows.Err(); err != nil {
		return nil, err
	}
	sort.Strings(out)
	return out, nil
}

// copyTable copies every row of one table from src to dst and returns the row
// count. The target table is optionally truncated first; otherwise a
// non-empty target table is an error so a half-done migration is never
// silently extended.
func copyTable(src, dst *storage.DB, table string, truncate bool) (int, error) {
	if truncate {
		if _, err := dst.Exec(`TRUNCATE TABLE ` + quoteIdent(table) + ` CASCADE`); err != nil {
			return 0, fmt.Errorf("truncate: %w", err)
		}
	} else if n, err := tableCount(dst, table); err != nil {
		return 0, err
	} else if n != 0 {
		return 0, fmt.Errorf("target not empty (%d rows); pass --truncate to overwrite", n)
	}

	rows, err := src.Query(`SELECT * FROM ` + quoteIdent(table))
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return 0, err
	}
	insert := insertStmt(dst.Dialect, table, cols)

	n := 0
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return 0, err
		}
		if _, err := dst.Exec(insert, vals...); err != nil {
			return 0, err
		}
		n++
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}

	if got, err := tableCount(dst, table); err != nil {
		return 0, err
	} else if got != n {
		return 0, fmt.Errorf("row count mismatch after copy: wrote %d, target has %d", n, got)
	}
	return n, nil
}

// insertStmt builds a positional INSERT for the given columns, rebound to the
// target dialect's placeholder style.
func insertStmt(d storage.Dialect, table string, cols []string) string {
	quoted := make([]string, len(cols))
	marks := make([]string, len(cols))
	for i, c := range cols {
		quoted[i] = quoteIdent(c)
		marks[i] = "?"
	}
	return d.Rebind(fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)",
		quoteIdent(table), strings.Join(quoted, ", "), strings.Join(marks, ", ")))
}

func tableCount(db *storage.DB, table string) (int, error) {
	var n int
	err := db.QueryRow(`SELECT COUNT(*) FROM ` + quoteIdent(table)).Scan(&n)
	return n, err
}

// quoteIdent double-quotes an SQL identifier (table or column). Identifiers
// come from the schema, not user input, but quoting keeps reserved words such
// as "current_user" (a hosts column) valid on both backends.
func quoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}
