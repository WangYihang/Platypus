package storage_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// copySource is a SQLite database with a host and one command, whose row fill
// changes past the server's own driver, as an older server could.
func copySource(t *testing.T, fill string, args ...any) *storage.DB {
	t.Helper()
	if !storage.OnPostgres() {
		t.Skip("PostgreSQL run only (PLATYPUS_TEST_DB=postgres)")
	}
	path := t.TempDir() + "/source.db"
	src, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = src.Close() })
	seedCopySource(t, src)
	h := storagetest.History(3, 10, false)
	var host, project string
	if err := src.QueryRow(`SELECT id, project_id FROM hosts`).Scan(&host, &project); err != nil {
		t.Fatal(err)
	}
	rec := src.CommandHistory().Recorder(host, project, 1)
	if err := rec.Add(t.Context(), h); err != nil {
		t.Fatal(err)
	}
	if err := rec.Close(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	if _, err := raw.Exec(fill, args...); err != nil {
		t.Fatal(err)
	}
	return src
}

// What an older server stored in SQLite with a NUL or broken UTF-8 is copied
// with U+FFFD in its place, and counted.
func TestCopyCleansText(t *testing.T) {
	src := copySource(t, `UPDATE host_command_history SET command = ? WHERE entry_index < 2`, "a\x00b\xff")
	dst := storage.OpenTestDB(t, "")
	report, err := storage.CopySQLiteToPostgres(t.Context(), src, dst, storage.CopyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := dst.QueryRow(`SELECT COUNT(*) FROM host_command_history WHERE command = ?`, "a\uFFFDb\uFFFD").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 || report.CleanedTexts != 2 {
		t.Errorf("%d clean rows, %d counted; want 2 and 2", n, report.CleanedTexts)
	}
}

// An error of the copy names the table and the key of the row, whether the
// value does not fit its column or PostgreSQL refuses the row.
func TestCopyErrorNamesTheRow(t *testing.T) {
	for name, fill := range map[string]string{
		"type":   `UPDATE host_command_history SET id = 'the-row', line_no = 'x' WHERE entry_index = 1`,
		"unique": `UPDATE host_command_history SET id = 'the-row', entry_index = 0, command_hash = (SELECT command_hash FROM host_command_history WHERE entry_index = 0), source_path = source_path || char(0) || 'x' WHERE entry_index = 1`,
	} {
		t.Run(name, func(t *testing.T) {
			src := copySource(t, fill)
			if name == "unique" { // the same path once it is clean
				if _, err := src.Exec(`UPDATE host_command_history SET source_path = source_path || ? WHERE id <> 'the-row' AND entry_index = 0`, "\uFFFDx"); err != nil {
					t.Fatal(err)
				}
			}
			_, err := storage.CopySQLiteToPostgres(context.Background(), src, storage.OpenTestDB(t, ""), storage.CopyOptions{})
			if err == nil || !strings.Contains(err.Error(), "copy host_command_history: row with id = \"the-row\"") {
				t.Errorf("error = %v; want the table and the row", err)
			}
		})
	}
}
