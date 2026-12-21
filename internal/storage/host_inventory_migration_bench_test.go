package storage

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage/pgtest"
)

// BenchmarkInventoryMigrations times opening a database, which runs
// every pending migration (#480): an empty one (all migrations), and
// one holding a fleet's inventory, where the inventory migrations
// (000053 adds columns and indexes, 000055 and 000065 add indexes) run
// over the seeded tables. Part of
// `scripts/task bench:inventory`.
func BenchmarkInventoryMigrations(b *testing.B) {
	engine := "sqlite"
	if onPostgres() {
		engine = "postgres"
	}
	newURL := func(b *testing.B) string {
		if onPostgres() {
			return pgtest.NewDatabase(b, "")
		}
		return filepath.Join(b.TempDir(), "migrate.db")
	}
	open := func(b *testing.B, url string) {
		db, err := OpenURL(url)
		if err != nil {
			b.Fatal(err)
		}
		_ = db.Close()
	}
	b.Run(engine+"/empty", func(b *testing.B) {
		for b.Loop() {
			b.StopTimer()
			url := newURL(b)
			b.StartTimer()
			open(b, url)
		}
	})
	// From schema 52 every inventory migration runs over the seeded
	// tables; from 64, only 000065 (#480).
	const hosts, rows = 1000, 200
	for _, from := range []string{"000053", "000065"} {
		b.Run(fmt.Sprintf("%s/seeded/hosts=%d/history=%d/from=%s", engine, hosts, hosts*rows, from), func(b *testing.B) {
			for b.Loop() {
				b.StopTimer()
				url := newURL(b)
				seedAtSchema52(b, url, hosts, rows)
				if db, err := openURLWith(url, migrationsBefore(b, from)); err != nil {
					b.Fatal(err)
				} else {
					_ = db.Close()
				}
				b.StartTimer()
				open(b, url)
			}
		})
	}
}

// seedAtSchema52 migrates url to schema 52 and writes hosts hosts, each
// with a 30 KiB environment snapshot and rows history entries.
func seedAtSchema52(b *testing.B, url string, hosts, rows int) {
	b.Helper()
	start := time.Now()
	db, err := openURLWith(url, migrationsBefore(b, "000053"))
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC()
	exec := func(q string, args ...any) {
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			b.Fatalf("%.60s: %v", q, err)
		}
	}
	exec(`INSERT INTO users (id, username, password_hash, role, created_at) VALUES ('u1', 'u1', 'x', 'admin', ?)`, now)
	exec(`INSERT INTO projects (id, name, slug, created_at, created_by) VALUES ('p1', 'p1', 'p1', ?, 'u1')`, now)
	payload := `{"processes":[{"pid":1,"environment":{"V":"` + strings.Repeat("v", 30<<10) + `"}}]}`
	const perStmt = 100 // history rows per INSERT, under SQLite's bound-parameter limit
	for h := range hosts {
		id := fmt.Sprintf("h%05d", h)
		exec(`INSERT INTO hosts (id, project_id, fingerprint, fingerprint_fallback, first_seen_at, last_seen_at) VALUES (?, 'p1', ?, 0, ?, ?)`, id, id, now, now)
		exec(`INSERT INTO host_env_snapshots (host_id, project_id, collected_at_unix, updated_at_unix, payload) VALUES (?, 'p1', 1, 1, ?)`, id, payload)
		for i := 0; i < rows; i += perStmt {
			var (
				vals []string
				args []any
			)
			for j := i; j < min(i+perStmt, rows); j++ {
				vals = append(vals, "(?, ?, 'p1', ?, ?, ?, ?, ?, ?)")
				args = append(args, fmt.Sprintf("%s-%d", id, j), id, "/root/.bash_history", j, fmt.Sprintf("echo %d %s", j, strings.Repeat("x", 50)), fmt.Sprint(j), 1_700_000_000+h, 1_700_000_000+h)
			}
			exec(`INSERT INTO host_command_history (id, host_id, project_id, source_path, entry_index, command, command_hash, first_seen_at_unix, last_seen_at_unix) VALUES `+strings.Join(vals, ", "), args...)
		}
	}
	if err := tx.Commit(); err != nil {
		b.Fatal(err)
	}
	b.Logf("seeded %d hosts, %d history rows at schema 52 in %s", hosts, hosts*rows, time.Since(start))
}
