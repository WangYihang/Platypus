package storage

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/WangYihang/Platypus/internal/storage/pgtest"
)

// Rolling upgrades (#438): two releases open one database at the same
// time. These tests simulate the next releases with their own migration
// sets on top of the embedded one.

// release returns the embedded migrations plus extra (file name -> body):
// the migration set of a simulated later release.
func release(t *testing.T, extra map[string]string) fs.FS {
	t.Helper()
	m := fstest.MapFS{}
	err := fs.WalkDir(migrationsFS, "migrations", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(migrationsFS, p)
		m[p] = &fstest.MapFile{Data: b}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range extra {
		m["migrations/"+name] = &fstest.MapFile{Data: []byte(body)}
	}
	return m
}

// rollingURL is a fresh, empty database on the backend the run targets.
func rollingURL(t *testing.T) string {
	t.Helper()
	if pgtest.Enabled() {
		return pgtest.NewDatabase(t, "")
	}
	return filepath.Join(t.TempDir(), "rolling.db")
}

func openRelease(url string, files fs.FS) error {
	db, err := openURLWith(url, files)
	if err != nil {
		return err
	}
	return db.Close()
}

func TestRollingUpgradeMigrations(t *testing.T) {
	n, err := ExpectedSchemaVersion()
	if err != nil {
		t.Fatal(err)
	}
	expand := fmt.Sprintf("%06d_rolling_probe.sql", n+1)
	// N+1 adds a table and a row: applied twice, the CREATE fails and
	// the row count shows it.
	next := release(t, map[string]string{expand: `
CREATE TABLE rolling_probe (id INTEGER PRIMARY KEY, note TEXT);
INSERT INTO rolling_probe (id, note) VALUES (1, 'applied');
`})
	url := rollingURL(t)

	// Replicas of release N and N+1 start together on an empty database:
	// every open succeeds and each migration runs exactly once.
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := range 8 {
		files := fs.FS(migrationsFS)
		if i%2 == 1 {
			files = next
		}
		wg.Add(1)
		go func() { defer wg.Done(); errs <- openRelease(url, files) }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent start of N and N+1: %v", err)
		}
	}

	db, err := openURLWith(url, migrationsFS) // release N on the N+1 schema
	if err != nil {
		t.Fatalf("release N refused the expand-only N+1 schema: %v", err)
	}
	defer func() { _ = db.Close() }()
	ctx := t.Context()
	if v, _ := db.SchemaVersion(ctx); v != n+1 {
		t.Fatalf("schema version %d; want %d", v, n+1)
	}
	var rows, recorded int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM rolling_probe`).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("rolling_probe rows = %d (%v); want 1 (the migration ran once)", rows, err)
	}
	if err := db.QueryRowContext(ctx, db.Dialect.Rebind(`SELECT COUNT(*) FROM schema_migrations WHERE version = ?`), n+1).Scan(&recorded); err != nil || recorded != 1 {
		t.Fatalf("schema_migrations rows for %d = %d (%v); want 1", n+1, recorded, err)
	}
	baseRequires, err := db.SchemaRequires(ctx)
	if err != nil {
		t.Fatalf("SchemaRequires: %v", err)
	}
	if baseRequires > n {
		t.Fatalf("SchemaRequires = %d; must not exceed the current release %d without a newer contract", baseRequires, n)
	}

	// N+2 contracts what N+1 stopped using; requires=N+1 keeps N+1
	// running on it while release N is refused.
	contract := fmt.Sprintf("%06d_drop_rolling_probe.sql", n+2)
	n2 := release(t, map[string]string{expand: `CREATE TABLE rolling_probe (id INTEGER PRIMARY KEY, note TEXT);`,
		contract: fmt.Sprintf("-- platypus:contract requires=%06d rolling_probe unused since N+1\nDROP TABLE rolling_probe;\n", n+1)})
	if err := openRelease(url, n2); err != nil {
		t.Fatalf("N+2: %v", err)
	}
	if req, _ := db.SchemaRequires(ctx); req != n+1 {
		t.Fatalf("SchemaRequires = %d; want %d", req, n+1)
	}
	if err := openRelease(url, next); err != nil {
		t.Fatalf("N+1 on the N+2 schema (requires N+1): %v", err)
	}
	if err := openRelease(url, migrationsFS); !errors.Is(err, ErrSchemaTooNew) {
		t.Fatalf("N on a schema whose contract requires N+1: err = %v; want ErrSchemaTooNew", err)
	}
}

func TestContractRequires(t *testing.T) {
	for _, tc := range []struct {
		body string
		want int64
		ok   bool
	}{
		{"CREATE TABLE x (id INTEGER);", 0, false},
		{"-- platypus:contract x is unused\nDROP TABLE x;", 50, true},
		{"  -- platypus:contract requires=000047 x unused since 47\nDROP TABLE x;", 47, true},
		{"-- platypus:contract requires=junk\nDROP TABLE x;", 50, true},
	} {
		got, ok := contractRequires(migration{version: 50, body: tc.body})
		if got != tc.want || ok != tc.ok {
			t.Errorf("contractRequires(%q) = %d, %v; want %d, %v", tc.body, got, ok, tc.want, tc.ok)
		}
	}
}
