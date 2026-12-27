// Package storage is the database, SQLite or PostgreSQL. Open and OpenURL run
// all pending migrations before they return. See docs/database.md and
// docs/design/postgres.md.
package storage

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"embed"
	"errors"
	"fmt"
	"io"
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

	"github.com/WangYihang/Platypus/internal/log"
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

// DB is a Pool and which backend it is. Repositories use the Dialect where
// the SQL of the two differs, see dialect.go.
type DB struct {
	*Pool
	Dialect Dialect
	// ReplicaID names the server replica using this handle in a
	// multi-replica deployment; rows that only that replica can
	// close (open terminal recordings, agent sessions) are stamped with
	// it. Empty on a single server. Set once at startup.
	ReplicaID string
	// formatGate decides when a new on-disk format may be written
	// nil on a single server. See formats.go.
	formatGate FormatGate
	// commonKeys is what SSHAudits knows of keys on many hosts.
	commonKeys *commonSSHKeys
	// permissionUses is not yet written: see PermissionUses.
	permissionUses *PermissionUses
	relayNews      *relayNews
	// unsaved are the heartbeats that could not be saved, and saving knows
	// whether the database takes writes at all; nil where nobody asks.
	unsaved *unsavedBeats
	saving  *saving
}

// newDB is the handle of an open and migrated database.
func newDB(pool *Pool, dialect Dialect, s *saving) *DB {
	return s.opened(&DB{
		Pool: pool, Dialect: dialect, commonKeys: &commonSSHKeys{}, permissionUses: newPermissionUses(pool), relayNews: &relayNews{},
		unsaved: &unsavedBeats{}, saving: s,
	})
}

// memDBCounter gives each ":memory:" Open() call a process-unique name so
// multiple sql.DB connections share one in-memory DB (required once
// MaxOpenConns isn't pinned to 1) while different DB instances stay
// isolated.
var memDBCounter atomic.Uint64

// Open opens a SQLite database at path (":memory:" for tests), runs every
// pending migration and returns a handle. It closes the database when anything
// fails.
func Open(path string) (*DB, error) { return OpenContext(context.Background(), path) }

// OpenContext is Open that gives up when ctx ends, also within a migration.
func OpenContext(ctx context.Context, path string) (*DB, error) {
	return open(ctx, path, migrationsFS, FillForTest)
}

// openWith is Open with the migration files taken from files (tests
// simulate another release with their own set).
func openWith(path string, files fs.FS) (*DB, error) {
	return open(context.Background(), path, files, nil)
}

// FillForTest, which only storagetest sets, puts the migrated schema into a
// database that Open finds empty. conn is a connection of the SQLite driver.
var FillForTest func(raw *sql.DB, conn driver.Conn) error

// open calls fill, if there is one, before it runs the pending migrations.
func open(ctx context.Context, path string, files fs.FS, fill func(*sql.DB, driver.Conn) error) (*DB, error) {
	createPrivate(path)
	saves := newSaving()
	connector, err := newSQLiteConnector(buildDSN(path), saves)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %q: %w", path, err)
	}
	raw := otelsql.OpenDB(connector, dbTraceOptions(sqliteDialect{})...)
	limitConns(raw, DefaultMaxConns)
	if err := pingSQLite(raw); err != nil {
		return nil, closeWith(raw, fmt.Errorf("ping sqlite %q: %w", path, err))
	}
	if fill != nil {
		conn, err := connector.Connect(ctx)
		if err == nil {
			err = errors.Join(fill(raw, conn.(*sqliteConn).sqliteDriverConn), conn.Close())
		}
		if err != nil {
			return nil, closeWith(raw, err)
		}
	}
	dialect := Dialect(sqliteDialect{})
	if err := runMigrationsFrom(ctx, raw, dialect, files); err != nil {
		return nil, closeWith(raw, err)
	}
	return newDB(newPool(raw, raw, saves.holding()), dialect, saves), nil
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

// OpenURL opens the database of a configuration URL and runs every pending
// migration. postgres:// and postgresql:// open PostgreSQL (see pgdriver.go),
// anything else is a path for Open.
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
	saves := newSaving()
	connector, err := newPGConnector(url, saves)
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}
	pool := openPGPool(connector, saves.holding())
	if err := pool.Ping(); err != nil {
		return nil, closeWith(pool, fmt.Errorf("ping postgres: %w", err))
	}
	if err := runMigrationsFrom(context.Background(), pool.writer, dialect, files); err != nil {
		return nil, closeWith(pool, err)
	}
	warnSlowSearch(context.Background(), pool)
	return newDB(pool, dialect, saves), nil
}

// warnSlowSearch says that migration 000158 could not make the index for the
// search in commands.
func warnSlowSearch(ctx context.Context, pool *Pool) {
	var missing bool
	err := pool.QueryRowContext(ctx, `SELECT to_regclass('host_command_history') IS NOT NULL AND to_regclass('idx_host_command_history_command') IS NULL`).Scan(&missing)
	if err == nil && missing {
		log.L.WarnContext(ctx, "database.search_index_missing", "hint", "the search in the command history is slow without it; as the owner of the database run in psql, one after the other and not all in one psql -c: "+
			"CREATE EXTENSION IF NOT EXISTS pg_trgm; CREATE INDEX CONCURRENTLY idx_host_command_history_command ON host_command_history USING gin (LOWER(command) gin_trgm_ops); ANALYZE host_command_history;")
	}
}

// DefaultMaxConns is how many database connections a server opens at most:
// two replicas and a third during a rolling update fit in the 100 that
// PostgreSQL allows by default. SQLite has no limit of its own, but each
// connection has a page cache, and many opened at once hold each other up.
const DefaultMaxConns = 30

// openPGPool opens nothing yet.
func openPGPool(connector driver.Connector, held *holding) *Pool {
	open := func() *sql.DB { return otelsql.OpenDB(connector, dbTraceOptions(postgresDialect{})...) }
	pool := newPool(open(), open(), held)
	pool.LimitConnections(DefaultMaxConns)
	return pool
}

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

// buildDSN returns the SQLite URI for path. The pragmas are in it because
// SQLite sets most of them for each connection:
//
//   - journal_mode=WAL: readers do not wait for the writer.
//   - foreign_keys=ON: off by default; the schema cascades.
//   - busy_timeout=5000: wait for another process's write lock.
//   - journal_size_limit: shrink the log to 64 MB when it starts again,
//     else it keeps its largest size.
//   - synchronous=NORMAL: a power loss may cost the last few seconds.
//
// _txlock=immediate takes the write lock at BEGIN. A transaction that starts
// as a reader fails with SQLITE_BUSY_SNAPSHOT when two want to write, whatever
// the timeout.
//
// ":memory:" gets a name of its own, so that the connections of a pool share
// one database and two calls of Open do not.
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
func closeWith(db io.Closer, orig error) error {
	if cerr := db.Close(); cerr != nil {
		return errors.Join(orig, fmt.Errorf("close after error: %w", cerr))
	}
	return orig
}

// runMigrations runs every pending NNNNNN_*.sql in order. The number is the
// version, and schema_migrations has the highest one applied. All of them run
// in one transaction: that is faster, and a broken one leaves the database as
// it was.
func runMigrations(db *sql.DB, dialect Dialect) error {
	return runMigrationsFrom(context.Background(), db, dialect, migrationsFS)
}

// runMigrationsFrom is runMigrations over the files in files.
//
// During a rolling upgrade the database may be ahead of this binary.
// That is fine for migrations that only add. One marked `-- platypus:contract`
// (a drop or rename) records the oldest schema a server must know, and an
// older server refuses to start (ErrSchemaTooNew).
func runMigrationsFrom(ctx context.Context, db *sql.DB, dialect Dialect, files fs.FS) error {
	if dialect.Name() == dialectSQLite {
		return runSQLiteMigrations(ctx, db, dialect, files)
	}
	return runPostgresMigrations(ctx, db, dialect, files)
}

func runPostgresMigrations(ctx context.Context, db *sql.DB, dialect Dialect, files fs.FS) error {
	// The bookkeeping tables are created and the version read inside the
	// write transaction: on SQLite BEGIN IMMEDIATE, on Postgres the
	// advisory write lock (pgdriver.go), so two processes starting at
	// once (two releases during a rolling upgrade) apply the pending set
	// exactly once.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	applied, err := applyPendingMigrations(ctx, tx, dialect, files)
	if err != nil || !applied {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migrations: %w", err)
	}
	return nil
}

// runSQLiteMigrations runs the migrations on one connection with foreign_keys
// OFF: SQLite can change a constraint only by building the table anew, while
// others refer to it. Before it is on again, PRAGMA foreign_key_check must
// pass.
func runSQLiteMigrations(ctx context.Context, db *sql.DB, dialect Dialect, files fs.FS) error {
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
	applied, err := applyPendingMigrations(ctx, tx, dialect, files)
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
func applyPendingMigrations(ctx context.Context, tx *sql.Tx, dialect Dialect, files fs.FS) (bool, error) {
	if err := createBookkeeping(ctx, tx, ""); err != nil {
		return false, err
	}
	if _, err := editionOf(ctx, tx); err != nil {
		return false, err
	}
	current, err := schemaVersion(ctx, tx, "")
	if err != nil {
		return false, err
	}
	if err := checkContracts(ctx, tx, files, ""); err != nil {
		return false, err
	}

	pending, err := pendingMigrations(files, current, dialect.Name())
	if err != nil {
		return false, err
	}
	for _, mig := range pending {
		if err := applyMigration(ctx, tx, dialect, mig, ""); err != nil {
			return false, err
		}
	}
	more, err := applyEdition(ctx, tx, dialect)
	return more || len(pending) > 0, err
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
// contract step, what it requires) in the bookkeeping with the suffix, that
// of an edition or "".
func applyMigration(ctx context.Context, tx *sql.Tx, dialect Dialect, mig migration, suffix string) error {
	if _, err := tx.ExecContext(ctx, mig.body); err != nil {
		return fmt.Errorf("apply migration %06d_%s: %w", mig.version, mig.name, err)
	}
	record := dialect.Rebind(
		`INSERT INTO schema_migrations` + suffix + `(version, applied_at) VALUES (?, ` + dialect.Now() + `)`)
	if _, err := tx.ExecContext(ctx, record, mig.version); err != nil {
		return fmt.Errorf("record migration %06d_%s: %w", mig.version, mig.name, err)
	}
	if req, ok := contractRequires(mig); ok {
		contract := dialect.Rebind(`INSERT INTO schema_contracts` + suffix + `(version, requires) VALUES (?, ?)`)
		if _, err := tx.ExecContext(ctx, contract, mig.version, req); err != nil {
			return fmt.Errorf("record contract %06d_%s: %w", mig.version, mig.name, err)
		}
	}
	return nil
}

func createBookkeeping(ctx context.Context, tx *sql.Tx, suffix string) error {
	if _, err := tx.ExecContext(ctx, `
        CREATE TABLE IF NOT EXISTS schema_migrations`+suffix+` (
            version    INTEGER PRIMARY KEY,
            applied_at INTEGER NOT NULL
        )`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}
	// One row per applied contract migration: requires is the oldest
	// schema version a server must know to run on the database after it.
	if _, err := tx.ExecContext(ctx, `
        CREATE TABLE IF NOT EXISTS schema_contracts`+suffix+` (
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
func checkContracts(ctx context.Context, q rowQuerier, files fs.FS, suffix string) error {
	known, err := highestVersion(files)
	if err != nil {
		return err
	}
	requires, err := schemaRequires(ctx, q, suffix)
	if err != nil {
		return err
	}
	if requires > known {
		return fmt.Errorf("%w: a contract migration needs a server that knows schema %d, this one knows %d (see docs/upgrading.md)",
			ErrSchemaTooNew, requires, known)
	}
	return nil
}

// contractMarker marks a migration that drops or renames something, which
// lint.sh requires:
//
//	-- platypus:contract [requires=NNNNNN] <why this is safe now>
//
// requires is the oldest schema a server must know to run on the result, by
// default this migration itself. Name the first migration of the release that
// stopped using what is dropped, so that this release keeps running during the
// upgrade.
const contractMarker = "-- platypus:contract"

func contractRequires(m migration) (int64, bool) {
	for line := range strings.SplitSeq(m.body, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, contractMarker) {
			continue
		}
		for f := range strings.FieldsSeq(line[len(contractMarker):]) {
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

// loadMigrations returns the migrations with version > after, in order, for
// the dialect ("sqlite" or "postgres"). A file that is not named
// `NNNNNN_name.sql` is an error, so that a typo is not skipped. On PostgreSQL
// 000045_foo.postgres.sql replaces 000045_foo.sql, which must exist. See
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
	if se, ok := errors.AsType[*sqlite.Error](err); ok {
		code := se.Code() & 0xff
		return code == sqlite3.SQLITE_BUSY || code == sqlite3.SQLITE_LOCKED
	}
	return false
}
