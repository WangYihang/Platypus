// Package storage wraps the database connection and schema migrations used
// by the rest of the server. SQLite (the default, single-binary backend) and
// PostgreSQL are both supported; Open (SQLite path) and OpenURL (either
// backend, chosen by the URL) are the entry points. Both run every pending
// migration before returning, so callers never see a partially-migrated
// database. See docs/database.md and docs/design/postgres.md.
package storage

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/XSAM/otelsql"
	"modernc.org/sqlite" // pure-Go driver; keeps the server CGO-free for cross-compiles
	sqlite3 "modernc.org/sqlite/lib"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// postgresBaselineFS holds the PostgreSQL baseline: the schema the SQLite
// chain reaches at pgBaselineVersion, in one step. A fresh Postgres database
// applies it instead of migrations 1..pgBaselineVersion; see
// migrations/postgres/000044_baseline.sql.
//
//go:embed migrations/postgres/*.sql
var postgresBaselineFS embed.FS

// pgBaselineVersion is the migration version the PostgreSQL baseline
// stands for.
const pgBaselineVersion = 44

// DB wraps *sql.DB so we can add lifecycle helpers later without changing
// call-sites. It exposes the embedded *sql.DB directly via struct promotion.
//
// Dialect carries which backend this handle talks to (SQLite by default,
// PostgreSQL when opened from a postgres:// URL). Repositories use it for the
// few SQL constructs that differ between the two; see dialect.go and
// docs/design/postgres.md.
type DB struct {
	*sql.DB
	Dialect Dialect
	// ReplicaID names the server replica using this handle in a
	// multi-replica deployment (#425); rows that only that replica can
	// close (open terminal recordings, agent sessions) are stamped with
	// it. Empty on a single server. Set once at startup.
	ReplicaID string
	// formatGate decides when a new on-disk format may be written
	// (#484); nil on a single server. See formats.go.
	formatGate FormatGate
	// commonKeys is what SSHAudits knows of keys on many hosts.
	commonKeys *commonSSHKeys
	relayNews  *relayNews
}

// memDBCounter gives each ":memory:" Open() call a process-unique name so
// multiple sql.DB connections share one in-memory DB (required once
// MaxOpenConns isn't pinned to 1) while different DB instances stay
// isolated.
var memDBCounter atomic.Uint64

// Open opens a SQLite database at path (":memory:" is fine for tests),
// runs every pending migration, and returns a handle. Pragmas are encoded
// in the DSN via modernc.org/sqlite's _pragma query param so they're
// applied to every connection the pool opens — WAL requires concurrent
// readers, and foreign-keys/busy-timeout are per-connection in SQLite, so
// the single-conn pinning the previous version used is no longer needed.
// If anything fails mid-setup the partially-opened connection is closed
// and an error is returned — callers never see half-migrated state.
func Open(path string) (*DB, error) { return open(path, migrationsFS, FillForTest) }

// openWith is Open with the migration files taken from files (tests
// simulate another release with their own set).
func openWith(path string, files fs.FS) (*DB, error) { return open(path, files, nil) }

// FillForTest, which only storagetest sets, puts the migrated schema into a
// database that Open finds empty. conn is a connection of the SQLite driver.
var FillForTest func(raw *sql.DB, conn driver.Conn) error

// open calls fill, if there is one, before it runs the pending migrations.
func open(path string, files fs.FS, fill func(*sql.DB, driver.Conn) error) (*DB, error) {
	createPrivate(path)
	connector, err := newSQLiteConnector(buildDSN(path))
	if err != nil {
		return nil, fmt.Errorf("open sqlite %q: %w", path, err)
	}
	raw := otelsql.OpenDB(connector, dbTraceOptions(sqliteDialect{})...)
	limitConns(raw, DefaultMaxConns)
	if err := pingSQLite(raw); err != nil {
		return nil, closeWith(raw, fmt.Errorf("ping sqlite %q: %w", path, err))
	}
	if fill != nil {
		conn, err := connector.Connect(context.Background())
		if err == nil {
			err = errors.Join(fill(raw, conn.(*sqliteConn).sqliteDriverConn), conn.Close())
		}
		if err != nil {
			return nil, closeWith(raw, err)
		}
	}
	dialect := Dialect(sqliteDialect{})
	if err := runMigrationsFrom(raw, dialect, files); err != nil {
		return nil, closeWith(raw, err)
	}
	return &DB{DB: raw, Dialect: dialect, commonKeys: &commonSSHKeys{}, relayNews: &relayNews{}}, nil
}

// createPrivate creates a new database file as 0600: SQLite would take the
// umask's mode, and gives the -wal and -shm files that of the database. An
// existing file keeps its mode. On an error SQLite reports the better one.
func createPrivate(path string) {
	if path == ":memory:" || strings.HasPrefix(path, "file:") {
		return
	}
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600); err == nil { //nolint:gosec // G304: operator-given path
		_ = f.Close()
	}
}

// OpenURL opens the database named by a configuration URL and runs every
// pending migration, the one entry point that understands both backends.
//
// A postgres:// (or postgresql://) URL opens PostgreSQL through the pgx
// stdlib driver, wrapped (pgdriver.go) so the SQLite-flavoured repository
// SQL runs unchanged; anything else — a bare filesystem path, a file: URI or
// a sqlite: URL — is treated as a SQLite path and delegates to Open, so the
// single-binary default is byte-for-byte the historical behaviour. Both are
// wrapped in the same otelsql options, keeping #417 tracing on both backends.
func OpenURL(url string) (*DB, error) {
	if _, isSQLite := dialectForURL(url); isSQLite {
		return Open(sqlitePathFromURL(url))
	}
	return openURLWith(url, migrationsFS)
}

// openURLWith is OpenURL with the migration files taken from files.
func openURLWith(url string, files fs.FS) (*DB, error) {
	dialect, isSQLite := dialectForURL(url)
	if isSQLite {
		return openWith(sqlitePathFromURL(url), files)
	}
	connector, err := newPGConnector(url)
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}
	raw := otelsql.OpenDB(connector, dbTraceOptions(dialect)...)
	limitConns(raw, DefaultMaxConns)
	if err := raw.Ping(); err != nil {
		return nil, closeWith(raw, fmt.Errorf("ping postgres: %w", err))
	}
	if err := runMigrationsFrom(raw, dialect, files); err != nil {
		return nil, closeWith(raw, err)
	}
	return &DB{DB: raw, Dialect: dialect, commonKeys: &commonSSHKeys{}, relayNews: &relayNews{}}, nil
}

// DefaultMaxConns is how many database connections a server opens at most:
// two replicas and a third during a rolling update fit in the 100 that
// PostgreSQL allows by default. SQLite has no limit of its own, but each
// connection has a page cache, and many opened at once hold each other up.
const DefaultMaxConns = 30

// LimitConnections changes how many connections are open at most. Calls
// beyond that wait for one.
func (db *DB) LimitConnections(most int) { limitConns(db.DB, most) }

func limitConns(raw *sql.DB, most int) {
	raw.SetMaxOpenConns(most)
	// As many may stay: opening one costs more than a query.
	raw.SetMaxIdleConns(most)
	raw.SetConnMaxIdleTime(5 * time.Minute)
	raw.SetConnMaxLifetime(time.Hour)
}

// sqlitePathFromURL strips a sqlite: scheme prefix so callers may write
// sqlite:/var/lib/platypus.db; a bare path or a file: URI is passed through
// to Open unchanged (Open's buildDSN handles file:).
func sqlitePathFromURL(url string) string {
	switch {
	case strings.HasPrefix(url, "sqlite://"):
		return strings.TrimPrefix(url, "sqlite://")
	case strings.HasPrefix(url, "sqlite:"):
		return strings.TrimPrefix(url, "sqlite:")
	default:
		return url
	}
}

// buildDSN turns a caller-facing path ("/var/lib/platypus.db" or
// ":memory:") into a modernc.org/sqlite URI with the PRAGMAs the server
// relies on baked in:
//
//   - journal_mode=WAL:   concurrent readers, single writer. Persistent
//     across restarts (written to the DB header); setting it every
//     connection is a no-op after the first.
//   - foreign_keys=ON:    ON DELETE CASCADE edges in the schema require
//     this; SQLite defaults it to off, per-connection.
//   - busy_timeout=5000:  block up to 5s on a RESERVED write lock before
//     returning SQLITE_BUSY.
//   - journal_size_limit: the log file shrinks to 64 MB when it starts
//     from its beginning again. Without it, it keeps its largest size.
//   - synchronous=NORMAL: safe with WAL (fsync on checkpoint, not on
//     every commit). The durability window is "power loss within the
//     last few seconds", which is acceptable for our workload.
//
// plus a _txlock=immediate driver option. Default BEGIN is "deferred":
// the transaction starts as a reader and upgrades to a writer on the
// first write. Two concurrent deferred transactions that both try to
// upgrade race against the write lock and one gets SQLITE_BUSY_SNAPSHOT
// (517) — even with busy_timeout. _txlock=immediate makes every BEGIN
// acquire the write lock up front; contenders wait on the busy_timeout
// properly and serialise cleanly.
//
// ":memory:" DBs get a process-unique shared-cache name so multiple
// connections in the pool actually point at the same in-memory DB —
// default ":memory:" gives every new connection its own empty DB, which
// breaks once MaxOpenConns isn't pinned to 1. Tests opening independent
// in-memory instances still get isolation via the per-Open counter.
func buildDSN(path string) string {
	const params = "_txlock=immediate" +
		"&_pragma=journal_mode(WAL)" +
		"&_pragma=foreign_keys(ON)" +
		"&_pragma=busy_timeout(5000)" +
		"&_pragma=journal_size_limit(67108864)" +
		"&_pragma=synchronous(NORMAL)"
	if path == ":memory:" {
		n := memDBCounter.Add(1)
		return fmt.Sprintf("file:platypus-mem-%d?mode=memory&cache=shared&%s", n, params)
	}
	// file:... accepts a bare path; strings.HasPrefix guard keeps callers
	// that already built their own URI from being double-prefixed.
	if strings.HasPrefix(path, "file:") {
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		return path + sep + params
	}
	return "file:" + path + "?" + params
}

// closeWith closes db, joining any close error with the original so we don't
// silently drop either failure. Keeps the setup paths in Open() straight-line.
func closeWith(db *sql.DB, orig error) error {
	if cerr := db.Close(); cerr != nil {
		return errors.Join(orig, fmt.Errorf("close after error: %w", cerr))
	}
	return orig
}

// runMigrations replays every pending NNNNNN_*.sql under migrations/
// against db, in lexicographic order. The leading 6-digit prefix is the
// migration's version; schema_migrations records the highest version
// applied so reopening a migrated DB is a no-op.
//
// All pending migrations execute inside a single transaction. SQLite
// serialises writers anyway and our migrations are pure DDL — running
// 23 of them in 23 separate BEGIN/COMMIT pairs is pure overhead,
// especially under -race where each transaction commit pays the full
// fsync + WAL bookkeeping cost. Bundling them halves the wall-clock
// time of a fresh Open() and makes the test suite tractable under the
// race detector. Failure semantics improve too: a broken migration
// leaves the DB at the previous version cleanly instead of in a
// partially-applied state.
//
// We dropped golang-migrate/v4 here because its sqlite driver leaked
// one io.Pipe writer goroutine per Open() call (the prefetch ring is
// never drained on early Up() exit, and the driver's Close() helpfully
// closes the *sql.DB the caller still owns). Under -race those leaked
// goroutines accumulated until the suite deadlocked at 120s.
func runMigrations(db *sql.DB, dialect Dialect) error {
	return runMigrationsFrom(db, dialect, migrationsFS)
}

// runMigrationsFrom is runMigrations over the migration files in files.
//
// Rolling upgrades (#438): two releases share the database while one
// replaces the other, so the database may be AHEAD of this binary. That
// is fine while every migration ahead is additive (expand); the server
// starts and runs on the newer schema. A migration marked
// `-- platypus:contract` (a drop or rename) is recorded in
// schema_contracts with the oldest schema a server must know to run on
// it; a server older than that refuses to start (ErrSchemaTooNew).
func runMigrationsFrom(db *sql.DB, dialect Dialect, files fs.FS) error {
	if dialect.Name() == dialectSQLite {
		return runSQLiteMigrations(db, dialect, files)
	}
	return runPostgresMigrations(db, dialect, files)
}

func runPostgresMigrations(db *sql.DB, dialect Dialect, files fs.FS) error {
	// The bookkeeping tables are created and the version read inside the
	// write transaction: on SQLite BEGIN IMMEDIATE, on Postgres the
	// advisory write lock (pgdriver.go), so two processes starting at
	// once (two releases during a rolling upgrade) apply the pending set
	// exactly once.
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin migration tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	applied, err := applyPendingMigrations(tx, dialect, files)
	if err != nil || !applied {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migrations: %w", err)
	}
	return nil
}

// runSQLiteMigrations runs pending migrations on one pinned connection
// with foreign_keys temporarily OFF. Table-rebuild migrations (SQLite
// cannot drop CHECK/NOT NULL constraints in place) need to DROP the old
// parent table while child tables still reference it; the standard
// SQLite procedure is to disable foreign_keys outside the transaction
// and verify integrity with PRAGMA foreign_key_check before re-enabling.
func runSQLiteMigrations(db *sql.DB, dialect Dialect, files fs.FS) error {
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire migration connection: %w", err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys=OFF"); err != nil {
		return fmt.Errorf("disable sqlite foreign_keys for migration: %w", err)
	}
	defer func() { _, _ = conn.ExecContext(ctx, "PRAGMA foreign_keys=ON") }()

	tx, err := beginSQLiteMigrationTx(ctx, conn)
	if err != nil {
		return fmt.Errorf("begin migration tx: %w", err)
	}
	rollback := true
	defer func() {
		if rollback {
			_ = tx.Rollback()
		}
	}()
	applied, err := applyPendingMigrations(tx, dialect, files)
	if err != nil || !applied {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migrations: %w", err)
	}
	rollback = false
	if err := checkSQLiteForeignKeys(ctx, conn); err != nil {
		return err
	}
	return nil
}

// applyPendingMigrations creates the bookkeeping tables, reads the
// current schema version, and applies every pending migration inside
// tx. It reports whether anything was applied (false leaves the caller
// to roll back or commit as before).
func applyPendingMigrations(tx *sql.Tx, dialect Dialect, files fs.FS) (bool, error) {
	if err := createBookkeeping(tx); err != nil {
		return false, err
	}

	var current int64
	if err := tx.QueryRow(
		`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`,
	).Scan(&current); err != nil {
		return false, fmt.Errorf("read current schema version: %w", err)
	}
	if err := checkContracts(tx, files); err != nil {
		return false, err
	}

	pending, err := pendingMigrations(files, current, dialect.Name())
	if err != nil {
		return false, err
	}
	if len(pending) == 0 {
		return false, nil
	}

	for _, mig := range pending {
		if err := applyMigration(tx, dialect, mig); err != nil {
			return false, err
		}
	}
	return true, nil
}

// checkSQLiteForeignKeys runs PRAGMA foreign_key_check after a SQLite
// migration batch and reports the first dangling reference.
func checkSQLiteForeignKeys(ctx context.Context, conn *sql.Conn) error {
	rows, err := conn.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("sqlite foreign_key_check: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if rows.Next() {
		var (
			table  string
			rowid  sql.NullInt64
			parent string
			fkid   sql.NullInt64
		)
		if err := rows.Scan(&table, &rowid, &parent, &fkid); err != nil {
			return fmt.Errorf("scan sqlite foreign_key_check: %w", err)
		}
		return fmt.Errorf("sqlite foreign_key_check: table %s row %v references missing %s (fk %d)",
			table, rowid, parent, fkid.Int64)
	}
	return rows.Err()
}

// applyMigration runs one migration and records it (and, for a
// contract step, what it requires).
func applyMigration(tx *sql.Tx, dialect Dialect, mig migration) error {
	if _, err := tx.Exec(mig.body); err != nil {
		return fmt.Errorf("apply migration %06d_%s: %w", mig.version, mig.name, err)
	}
	record := dialect.Rebind(
		`INSERT INTO schema_migrations(version, applied_at) VALUES (?, ` + dialect.Now() + `)`)
	if _, err := tx.Exec(record, mig.version); err != nil {
		return fmt.Errorf("record migration %06d_%s: %w", mig.version, mig.name, err)
	}
	if req, ok := contractRequires(mig); ok {
		contract := dialect.Rebind(`INSERT INTO schema_contracts(version, requires) VALUES (?, ?)`)
		if _, err := tx.Exec(contract, mig.version, req); err != nil {
			return fmt.Errorf("record contract %06d_%s: %w", mig.version, mig.name, err)
		}
	}
	return nil
}

func createBookkeeping(tx *sql.Tx) error {
	if _, err := tx.Exec(`
        CREATE TABLE IF NOT EXISTS schema_migrations (
            version    INTEGER PRIMARY KEY,
            applied_at INTEGER NOT NULL
        )`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}
	// One row per applied contract migration: requires is the oldest
	// schema version a server must know to run on the database after it.
	if _, err := tx.Exec(`
        CREATE TABLE IF NOT EXISTS schema_contracts (
            version  INTEGER PRIMARY KEY,
            requires INTEGER NOT NULL
        )`); err != nil {
		return fmt.Errorf("create schema_contracts: %w", err)
	}
	return nil
}

// ErrSchemaTooNew means the database holds a contract migration (a drop
// or rename) this server predates: running on it could break. Upgrade
// the server, or restore the backup taken before the upgrade.
var ErrSchemaTooNew = errors.New("database schema is newer than this server supports")

// checkContracts refuses a database whose contract migrations need a
// newer server than this one (the highest version in files).
func checkContracts(q interface {
	QueryRow(string, ...any) *sql.Row
}, files fs.FS) error {
	known, err := highestVersion(files)
	if err != nil {
		return err
	}
	var requires int64
	if err := q.QueryRow(`SELECT COALESCE(MAX(requires), 0) FROM schema_contracts`).Scan(&requires); err != nil {
		return fmt.Errorf("read schema contracts: %w", err)
	}
	if requires > known {
		return fmt.Errorf("%w: a contract migration needs a server that knows schema %d, this one knows %d (see docs/upgrading.md)",
			ErrSchemaTooNew, requires, known)
	}
	return nil
}

// contractMarker starts the line that marks a migration as a contract
// step (lint.sh enforces it on drops and renames):
//
//	-- platypus:contract [requires=NNNNNN] <why this is safe now>
//
// requires is the oldest schema version a server must know to run on
// the result; it defaults to the migration's own version, i.e. every
// older server refuses to start. Under the two-release rule it names
// the first migration of the release that stopped using what is
// dropped, so that release keeps running during the upgrade.
const contractMarker = "-- platypus:contract"

func contractRequires(m migration) (int64, bool) {
	for _, line := range strings.Split(m.body, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, contractMarker) {
			continue
		}
		for _, f := range strings.Fields(line[len(contractMarker):]) {
			if v, ok := strings.CutPrefix(f, "requires="); ok {
				if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
					return n, true
				}
			}
		}
		return m.version, true
	}
	return 0, false
}

// highestVersion is the highest migration version in files.
func highestVersion(files fs.FS) (int64, error) {
	all, err := loadMigrationsFrom(files, 0, dialectSQLite)
	if err != nil || len(all) == 0 {
		return 0, err
	}
	return all[len(all)-1].version, nil
}

// pendingMigrations returns the migrations to apply to a database at
// version current. On PostgreSQL an empty database starts from the
// baseline; a Postgres database below the baseline cannot exist (none was
// ever created that way) and is rejected.
func pendingMigrations(files fs.FS, current int64, dialect string) ([]migration, error) {
	if dialect != dialectPostgres || current >= pgBaselineVersion {
		return loadMigrationsFrom(files, current, dialect)
	}
	if current != 0 {
		return nil, fmt.Errorf("postgres schema at version %d predates the baseline %d", current, pgBaselineVersion)
	}
	body, err := fs.ReadFile(postgresBaselineFS, fmt.Sprintf("migrations/postgres/%06d_baseline.sql", pgBaselineVersion))
	if err != nil {
		return nil, fmt.Errorf("read postgres baseline: %w", err)
	}
	rest, err := loadMigrationsFrom(files, pgBaselineVersion, dialect)
	if err != nil {
		return nil, err
	}
	base := migration{version: pgBaselineVersion, name: "baseline", body: string(body)}
	return append([]migration{base}, rest...), nil
}

type migration struct {
	version int64
	name    string
	body    string
}

// loadMigrations returns every migration with version > after, ordered by
// version ascending, for the given dialect ("sqlite" or "postgres").
//
// Filenames must match `NNNNNN_name.sql`; anything else is rejected loudly so
// a typo doesn't silently get skipped. A file whose name (after the version
// prefix) ends in `.postgres` is a Postgres-specific override for that
// version: 000045_foo.postgres.sql replaces 000045_foo.sql on PostgreSQL.
// The shared `.sql` file is the canonical/SQLite body and must always exist;
// the `.postgres.sql` sibling is optional and used only when dialect is
// "postgres". Version numbers are the same across both backends (Postgres
// starts from the baseline, see pendingMigrations). See
// docs/design/postgres.md.
func loadMigrations(after int64, dialect string) ([]migration, error) {
	return loadMigrationsFrom(migrationsFS, after, dialect)
}

// loadMigrationsFrom is loadMigrations over the files under
// migrations/ in files.
func loadMigrationsFrom(files fs.FS, after int64, dialect string) ([]migration, error) {
	entries, err := fs.ReadDir(files, "migrations")
	if err != nil {
		return nil, fmt.Errorf("read embedded migrations: %w", err)
	}
	byVersion, err := collectMigrationVariants(entries)
	if err != nil {
		return nil, err
	}
	out := make([]migration, 0, len(byVersion))
	for v, vr := range byVersion {
		if v <= after {
			continue
		}
		mig, err := vr.resolve(files, v, dialect)
		if err != nil {
			return nil, err
		}
		out = append(out, mig)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].version < out[j].version })
	return out, nil
}

// migVariants holds the files that make up one migration version: the shared
// (canonical/SQLite) body and an optional Postgres override.
type migVariants struct {
	name string // canonical name (from the shared body)
	base string // filename of the shared/SQLite body
	pg   string // filename of the postgres override, or ""
}

// collectMigrationVariants groups the embedded migration files by version.
func collectMigrationVariants(entries []fs.DirEntry) (map[int64]*migVariants, error) {
	byVersion := make(map[int64]*migVariants)
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".sql") {
			continue
		}
		v, mName, isPG, err := parseMigrationName(ent.Name())
		if err != nil {
			return nil, err
		}
		vr := byVersion[v]
		if vr == nil {
			vr = &migVariants{}
			byVersion[v] = vr
		}
		if isPG {
			vr.pg = ent.Name()
		} else {
			vr.base, vr.name = ent.Name(), mName
		}
	}
	return byVersion, nil
}

// parseMigrationName splits NNNNNN_name[.postgres].sql into its version, its
// name (without the .sql suffix) and whether it is a Postgres override.
func parseMigrationName(fname string) (version int64, name string, isPG bool, err error) {
	trimmed := strings.TrimSuffix(fname, ".sql")
	i := strings.IndexByte(trimmed, '_')
	if i <= 0 {
		return 0, "", false, fmt.Errorf("malformed migration filename %q (want NNNNNN_name.sql)", fname)
	}
	v, err := strconv.ParseInt(trimmed[:i], 10, 64)
	if err != nil {
		return 0, "", false, fmt.Errorf("malformed migration version in %q: %w", fname, err)
	}
	mName := trimmed[i+1:]
	return v, mName, strings.HasSuffix(mName, ".postgres"), nil
}

// resolve reads the body for this version appropriate to the dialect: the
// Postgres override when present and asked for, otherwise the shared body.
func (vr *migVariants) resolve(files fs.FS, v int64, dialect string) (migration, error) {
	if vr.base == "" {
		return migration{}, fmt.Errorf("migration %06d has a .postgres override but no shared .sql body", v)
	}
	file := vr.base
	if dialect == dialectPostgres && vr.pg != "" {
		file = vr.pg
	}
	body, err := fs.ReadFile(files, path.Join("migrations", file))
	if err != nil {
		return migration{}, fmt.Errorf("read migration %q: %w", file, err)
	}
	return migration{version: v, name: vr.name, body: string(body)}, nil
}

// pingSQLite opens the first connection, retrying while the file is
// busy. The DSN pragmas run on that connection, and switching a fresh
// database to WAL needs an exclusive lock that SQLite does not wait for
// through busy_timeout: two processes opening a new file at the same
// moment (a rolling upgrade, tests) would otherwise fail at once.
func pingSQLite(raw *sql.DB) error {
	deadline := time.Now().Add(10 * time.Second)
	wait := 5 * time.Millisecond
	for {
		err := raw.Ping()
		if err == nil || !isSQLiteBusy(err) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(wait)
		wait = min(2*wait, 250*time.Millisecond)
	}
}

// beginSQLiteMigrationTx takes the write lock for the migration
// transaction, retrying while another process holds it. busy_timeout
// (5s) covers one ordinary write, but several processes starting on a
// new file each run the whole migration set in turn under that lock,
// which on a loaded machine adds up to more than 5s for the last one.
func beginSQLiteMigrationTx(ctx context.Context, conn *sql.Conn) (*sql.Tx, error) {
	deadline := time.Now().Add(2 * time.Minute)
	wait := 50 * time.Millisecond
	for {
		tx, err := conn.BeginTx(ctx, nil)
		if err == nil || !isSQLiteBusy(err) || time.Now().After(deadline) {
			return tx, err
		}
		time.Sleep(wait)
		wait = min(2*wait, time.Second)
	}
}

func isSQLiteBusy(err error) bool {
	var se *sqlite.Error
	if errors.As(err, &se) {
		code := se.Code() & 0xff
		return code == sqlite3.SQLITE_BUSY || code == sqlite3.SQLITE_LOCKED
	}
	return false
}
