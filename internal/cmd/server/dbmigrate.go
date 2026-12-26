package server

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/WangYihang/Platypus/internal/storage"
)

// dbCmd groups the offline database maintenance subcommands.
type dbCmd struct {
	MigrateToPostgres migrateToPostgresCmd `cmd:"" name:"migrate-to-postgres" help:"Copy a stopped server's SQLite data into a PostgreSQL database."`
}

// migrateToPostgresCmd copies a stopped server's SQLite store into a
// PostgreSQL database in one transaction, verifying every table's row count.
// No server may be running against either database. A failed run changes
// nothing, so it can simply be re-run; a target that already holds data is
// refused unless --truncate is given. See docs/database.md.
type migrateToPostgresCmd struct {
	From     string `name:"from" required:"" placeholder:"PATH" help:"Source SQLite database file (the stopped server's <data-dir>/platypus.db)."`
	To       string `name:"to" required:"" placeholder:"URL" help:"Target PostgreSQL URL, e.g. postgres://user:pass@host:5432/platypus."`
	Truncate bool   `name:"truncate" help:"Replace any data already in the target. Without it, a target holding data aborts the migration."`
}

// runDBMigrate implements `platypus-server db migrate-to-postgres` and returns
// the process exit code.
func runDBMigrate(cmd migrateToPostgresCmd, out io.Writer) int {
	if err := migrateToPostgres(context.Background(), cmd, out); err != nil {
		fmt.Fprintln(os.Stderr, "platypus-server: migrate-to-postgres:", err)
		return 1
	}
	return 0
}

func migrateToPostgres(ctx context.Context, cmd migrateToPostgresCmd, out io.Writer) error {
	if !strings.HasPrefix(cmd.To, "postgres://") && !strings.HasPrefix(cmd.To, "postgresql://") {
		return fmt.Errorf("--to must be a postgres:// URL")
	}
	if _, err := os.Stat(cmd.From); err != nil {
		return fmt.Errorf("--from: %w", err)
	}
	// Opening runs the migrations on both sides, so they share this
	// binary's schema before any row moves.
	src, err := storage.Open(cmd.From)
	if err != nil {
		return fmt.Errorf("open source: %w", err)
	}
	defer src.Close()
	dst, err := storage.OpenURL(cmd.To)
	if err != nil {
		return fmt.Errorf("open target: %w", err)
	}
	defer dst.Close()

	report, err := storage.CopySQLiteToPostgres(ctx, src, dst, storage.CopyOptions{Overwrite: cmd.Truncate, Progress: out})
	if err != nil {
		return err
	}
	var rows int64
	for _, t := range report.Tables {
		rows += t.Rows
	}
	fmt.Fprintf(out, "done: %d tables, %d rows copied and verified\n", len(report.Tables), rows)
	if report.CleanedTexts > 0 {
		fmt.Fprintf(out, "%d texts had a NUL or broken UTF-8, which PostgreSQL does not store; they have U+FFFD there now\n", report.CleanedTexts)
	}
	return nil
}
