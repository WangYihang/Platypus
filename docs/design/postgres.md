# PostgreSQL as a second server database (#423)

Phase 2 of #415. The server runs on **PostgreSQL** for high-availability,
multi-replica deployments while **SQLite** stays the default for
single-binary and small installs. #438 (zero-downtime rolling upgrades)
builds on this, so the design is constrained from the start:

> **Additive (expand/contract) migrations only.** During a rolling upgrade
> two server versions share one database. A migration may only *add* columns
> (nullable or with a default), tables and indexes. Dropping, renaming or
> rebuilding a table happens in a later release, after the old version is
> gone, and only when explicitly marked as a contract step.

This is the design reference; the operator view is
[docs/database.md](../database.md).

## 1. Starting point

`internal/storage` holds one repository per aggregate (hosts, sessions,
activities, security scans, …), the `Open()` entry point in `db.go` and 44
embedded migrations. It was SQLite-only (`modernc.org/sqlite`, pure Go,
CGO-free), wrapped by `otelsql` (#417) for tracing.

The whole server holds a concrete `*storage.DB` (embedding `*sql.DB`);
nothing builds its own connection. That single choke point is what makes a
second backend tractable: the backend is chosen once, in `OpenURL`, and the
call sites do not change.

The survey of SQLite-specific SQL found a small, bounded set:

| Construct | Where | Resolution |
|---|---|---|
| `?` placeholders | every repository | rebound to `$n` by the driver wrapper (§2) |
| `INSERT OR IGNORE` | `enrollment_presets.go` | `INSERT … ON CONFLICT DO NOTHING` (valid on both) |
| `ON CONFLICT(cols) DO UPDATE … excluded.x` | several | already portable |
| `res.LastInsertId()` | `activities.go` | `INSERT … RETURNING id` (SQLite ≥ 3.35 and PG) |
| reserved words as columns | `sessions.user`, `hosts.current_user` | quoted (`"user"`, `"current_user"`) on both |
| `LIKE` (case-insensitive on SQLite only) | `recordings.go`, `core/plugin/queries.go` | `LOWER(col) LIKE LOWER(?)` |
| `ORDER BY …, rowid DESC` tie-break | `security_scans.go` | prefer the scan just saved / the current latest-scan pointer (portable) |
| `0` as a false predicate | `activity_filter.go` | `1 = 0` |
| FTS5 `MATCH` over `activities_fts` | `activity_filter.go` | dialect branch: `search_vec @@ to_tsquery(…)` (§4) |
| `UNIQUE constraint failed` string matching | `resumable_jobs.go`, `pki.go`, API handlers | `storage.IsUniqueViolation` (SQLSTATE 23505 / SQLite constraint codes) |
| `unixepoch()`, `strftime`, `sqlite_master`, `PRAGMA`, `EXPLAIN QUERY PLAN` | migration runner, tests | `Dialect.Now()`; SQLite-only tests skip on PG |

## 2. Dialect layer and driver wrapper

No ORM. `Dialect` (`dialect.go`) is deliberately tiny — `Name`, `Rebind`,
`Now` — and `DB.Dialect` tells the few places that need per-backend SQL
(activity search, the migration runner, the copy tool) which one they run
on.

Most of the portability lives in a **driver wrapper** (`pgdriver.go`) around
the pgx stdlib connector, so the repositories' SQLite-flavoured SQL runs
unchanged on Postgres:

- **Placeholders.** A statement with arguments is rebound `?` → `$1, $2, …`,
  skipping string literals, quoted identifiers, comments and dollar-quoted
  bodies; every other `?` is a parameter (so jsonb's `?` operators are not
  usable from repository SQL). Statements
  without arguments (migration bodies, which contain dollar-quoted
  PL/pgSQL) pass through verbatim.
- **Booleans.** The schema keeps SQLite's 0/1 integer flags, so `bool`
  arguments become `1`/`0`. Scanning an integer into a `bool` already
  works in `database/sql`.
- **Timestamps.** `time.Time` arguments are truncated to the microsecond
  (TIMESTAMPTZ precision; PostgreSQL would otherwise round), so a stored
  time is always the Go time truncated.
- **Write serialisation.** SQLite's DSN sets `_txlock=immediate`: every
  `BEGIN` takes the database write lock, and read-modify-write paths
  (activity coalescing, single-use token redemption, the latest-scan
  pointer, …) rely on it. On Postgres every non-read-only transaction takes
  `pg_advisory_xact_lock(<fixed key>)` right after `BEGIN` — the same
  guarantee, database-wide and therefore across replicas. Plain reads,
  read-only transactions and autocommit statements do not take it.
  Invariants that must hold regardless of transactions (one active
  resumable job, one primary link key, unique names) are partial unique
  indexes on both backends.
- **One connection for writers.** The lock is taken on a connection, so
  writers that wait for it used to take the whole pool, and reads, which need
  no lock, had none left. Now `Pool` (`pool.go`) keeps one of the
  connections (`--database-max-connections`, 30) for write transactions: the
  writers of a server queue in `database/sql` before they hold a connection, at
  most one waits in PostgreSQL for another replica, and 29 stay for reads and
  autocommit statements. Nothing is lost, as writers run one after the other anyway.
  `Pool.BeginTx` chooses the connection, and `Pool` hides its `*sql.DB`, so no
  caller can go around it. `database/sql` frees the connection after a commit, a rollback, a
  dead connection or the end of the context (`TestWriterIsFreed`).

  With 160 writers at once and 30 connections on one machine, the slowest simple read took
  140–203 ms before and under 1 ms after; with the lock held for 3 s by another server, 3 s
  before and under 1 ms after. The 800 writes took as long or a little less. What
  writes, such as a sign-in, still waits for the lock.
- **Two lines before that connection.** `database/sql` gives a free connection
  to any of those that wait, at random. So only one writer waits there, and the
  others behind it in the order they came (`TestWritersKeepTheirOrder`). Work for which
  nobody waits, marked with `storage.InBackground` (the inventories and the plugins of
  a host that connects), has a line of its own, and only the first of it stands in the
  common one. With 5,000 hosts there are always 30 to 100 of them, and a person's
  write is behind one (`TestBackgroundWritersLetOthersPass`).
  The numbers are in [performance](performance.md#5000-hosts-and-the-bad-moments).

  A write transaction must not begin within another: it would wait for ever. In
  tests that ends the program with all stacks after 10 s (`StuckForTest`).
  One that uses another connection of the database, even to read, ends them at
  once, with the stack of the place (`RefuseNestedForTest`).
  SQLite keeps a single pool; its writers queue in the driver
  (`sqlitedriver.go`), and most tests give it one connection, so that a
  transaction that needs a second one is found there.

The global write lock is the conservative first step: it makes every
existing transaction exactly as serialised as on SQLite, without auditing
each for `SELECT … FOR UPDATE`. #425 measured it with several replicas
and kept it: it caps write *transactions* at about 3,000/s for the whole
cluster, and the hot writes are autocommit statements that do not take
it. See [multi-replica](multi-replica.md#the-global-write-lock).

`OpenURL(url)` dispatches on the scheme: empty / a path / `file:` /
`sqlite:` → `Open` (unchanged SQLite path); `postgres://` /
`postgresql://` → the wrapped pgx connector under the same `otelsql`
options (`db.system.name` is `sqlite` or `postgresql`).

## 3. Schema and migrations

Types follow the SQLite representation so the Go code and row scanners are
identical: `DATETIME` → `TIMESTAMPTZ`, `INTEGER`/`BOOLEAN` → `BIGINT` (flags
stay 0/1), `REAL` → `DOUBLE PRECISION`, `BLOB` → `BYTEA`,
`INTEGER PRIMARY KEY AUTOINCREMENT` → `BIGINT GENERATED BY DEFAULT AS
IDENTITY`.

**Baseline.** No Postgres database ever existed at versions 1–43, and the
SQLite chain contains table rebuilds that make no sense to replay. So
`migrations/postgres/000044_baseline.sql` is one file equivalent to the
SQLite chain at version 44 (tables in FK order, indexes, PL/pgSQL triggers,
the RBAC seed rows); a fresh Postgres database applies it and records
version 44. A Postgres database below 44 is rejected.
`TestPostgresSchemaMatchesSQLite` pins the equivalence: same tables,
columns (type class, nullability), named indexes (unique / partial),
triggers and seed rows.

**After the baseline** both backends share version numbers: version N is
`NNNNNN_name.sql`, or, where the SQL must differ, a sibling
`NNNNNN_name.postgres.sql` used on Postgres. The runner reads the current
version *inside* its write transaction (BEGIN IMMEDIATE / advisory lock),
so two processes starting together apply the pending set once.

## 4. Full-text search (#427 parity)

SQLite: FTS5 external-content index, `unicode61 remove_diacritics 2`
tokenizer; each search term becomes a quoted prefix phrase (`"etc pass"*`),
terms ANDed.

Postgres: `activities.search_vec tsvector`, a GIN index, and a
`BEFORE INSERT / UPDATE OF action, target_label, meta` trigger computing
`activities_search_vector(action, target_label, meta)`:
`to_tsvector('simple', regexp_replace(lower(unaccent(…)), '[^[:alnum:]]+', ' ', 'g'))`
— lower-cased, accent-folded, every letter/digit run one token, no stemming,
no stop words: the unicode61 behaviour. The query side splits each term into
the same runs and builds `'etc' <-> 'pass':*` (adjacent, in order, last
token a prefix), ANDing terms; lower-casing and `unaccent` run in SQL so
they match the index exactly. The coalescing `UPDATE` (count/last_at) does
not touch the vector, as on SQLite. `unaccent` is a trusted extension
(PG ≥ 13), created by the baseline.

## 5. Migration lint (first piece of #438) and drift guards

`task lint` runs `internal/storage/migrations/lint.sh`
(`TestMigrationLint` covers it with fixtures under
`internal/storage/testdata/migration-lint/`). It fails when:

- a new migration contains `DROP TABLE`, `DROP COLUMN`, `RENAME` or the
  SQLite rebuild idiom without a `-- platypus:contract` marker;
- a shared migration after the baseline (≥ 45) uses a SQLite-only construct
  (`INSERT OR`, `REPLACE INTO`, `AUTOINCREMENT`, `datetime(`, `strftime(`,
  `julianday(`, `unixepoch(`, `PRAGMA`, `WITHOUT ROWID`, FTS5 / `USING fts`,
  `GLOB`, backtick identifiers, the `DATETIME` / `BLOB` column types) and
  has no `.postgres.sql` sibling — shared files run verbatim on both;
- a `.postgres.sql` file has no base file, or a file name is malformed;
- version numbers have gaps or duplicates.

Migrations up to 44 are grandfathered by `.lint-grandfathered`. The Postgres
baseline is outside the checked directory (it is the one-off equivalent of
grandfathered history).

The other guards: the storage suite runs on both backends in every
`go test` / `task check` (§7) and fails when PostgreSQL is unavailable;
`TestPostgresSchemaMatchesSQLite` is part of that run; the driver wrapper
has unit tests (rebinding across quotes, comments and dollar quotes,
argument conversion) and a PostgreSQL test that write transactions take
the advisory lock and read-only ones do not. 

### Writing a migration that works on both databases

1. **Number**: the next free one after the highest file in
   `internal/storage/migrations/`.
2. **Write portable SQL** in `NNNNNN_name.sql` where you can: `CREATE TABLE`,
   `ALTER TABLE … ADD COLUMN`, `CREATE [UNIQUE] INDEX … [WHERE …]`,
   `INSERT … ON CONFLICT DO NOTHING`, `CURRENT_TIMESTAMP`, with `TEXT`,
   `BIGINT` (ids, counters, 0/1 flags) and `DOUBLE PRECISION` columns. The file
   runs unchanged on PostgreSQL.
3. **Otherwise add `NNNNNN_name.postgres.sql`** with the PostgreSQL body:
   timestamp columns (`DATETIME` / `TIMESTAMPTZ`), binary columns (`BLOB` /
   `BYTEA`), auto-increment ids, triggers and full-text search need it.
4. **Stay additive**, see below.
5. **Quote reserved words** (`"user"`, `"current_user"`). Repository SQL is
   written once with `?` placeholders; every bare `?` is a parameter on
   PostgreSQL, so jsonb's `?`/`?|`/`?&` operators are not available (use
   `jsonb_exists()`).
6. **Run both suites**: `go test ./internal/storage/`.

### The expand/contract rule (#438)

During a rolling upgrade two server versions share one database, so a
migration may only add: `ADD COLUMN` (nullable or with a default),
`CREATE TABLE`, `CREATE INDEX`, new triggers. `DROP TABLE`, `DROP COLUMN`,
renames and table rebuilds wait for a later release (*contract*), once no
replica of the old version runs any more. Such a migration marks itself:

```sql
-- platypus:contract the pre-v2.1 server that read this column is gone
ALTER TABLE hosts DROP COLUMN old_thing;
```

Applying it records in `schema_contracts` the oldest server that may run on
the result: the migration's own version, or the one given right after the
marker (`-- platypus:contract requires=000052 why`). A server whose newest
known migration is below that refuses to start and fails `/readyz`. Expand
migrations record nothing, so a server one release behind keeps running.

**What goes into the columns follows the same rule.** A new on-disk format is
written only after every replica can read it. A replica lists the formats it
reads in its `server_replicas` row (`formats`, trusted only from the boot that
wrote it, `formats_boot_id`). A writer asks `DB.FormatReady(ctx, format)` and
keeps the old format until every live replica lists the new one; a server
without `--cluster` switches at once. Readers accept both for good. To add
one: name it in `internal/storage/formats.go`, list it in `ReadableFormats` in
the release that learns to read it, and gate the writer on `FormatReady`. The
first was the compressed environment snapshot (#465, #484).

## 6. Migration tool

`platypus-server db migrate-to-postgres --from <sqlite> --to <url>`
(`storage.CopySQLiteToPostgres`): both databases are opened (so migrated to
the binary's schema) and must be at the same version; then, in **one target
transaction**, user triggers are disabled, tables are cleared children-first
and filled parents-first (FK order from `pg_constraint`) with multi-row
inserts, each table's count is verified against the source, activity search
vectors are rebuilt, identity sequences are moved past the copied ids and
triggers re-enabled. Seed tables (roles, permissions, role_permissions) are
replaced by the source's. A failed run changes nothing; a target holding
data is refused unless `--truncate`. An error names the table and the key of the row.

**Text.** PostgreSQL refuses a whole statement for one text with a NUL or broken UTF-8, and a
host can send both, in its shell history for example. Every argument of a statement goes
through `storableArg`, on both databases, which puts U+FFFD in their place; so no
repository has to do it. For 100 rows of the history that takes 0.015 ms of 3.4. The copy
does the same with what an older server stored in SQLite, and says how many texts it were.
JSON stays as it is: it is in TEXT columns, where `\u0000` is six plain characters, and no statement
reads it as JSON. One that does has to deal with that escape.

## 7. Tests

`internal/storage`'s `TestMain` (`pgtest.Main`) runs the suite on SQLite
while the same test binary runs concurrently with `PLATYPUS_TEST_DB=postgres`
against `PLATYPUS_TEST_POSTGRES_URL` or a throwaway `postgres:17` container
it starts; the wall time stays that of the slower SQLite pass. With no
server the run fails; `PLATYPUS_SKIP_POSTGRES=1` is the explicit, loudly
warned opt-out for machines without Docker. Each Postgres test gets its own
database cloned from a migrated template (named by a hash of the
migrations). `PLATYPUS_TEST_POSTGRES_IMAGE` replaces the image; the role of
`PLATYPUS_TEST_POSTGRES_URL` must be able to create databases. Tests open the
backend of the current pass with `storage.OpenTestDB`; those of SQLite-only
behaviour call `SkipOnPostgres`. `task test -- postgres` runs only the Postgres pass. Race tests run on both: concurrent coalescing, concurrent
single-use token redemption, concurrent creation of one active resumable job.

## 8. Deployment

Compose: optional `PLATYPUS_DATABASE_URL`. Helm: optional
`secrets.databaseUrl` (or a `database-url` key in an existing Secret). No
production Postgres is in the chart: use a managed service or an operator
(CloudNativePG, Zalando). Compose can run one beside the server
([`postgres.yml`](../deploy-compose.md#postgresql)). Several replicas need it
([multi-replica](multi-replica.md)).

## 9. Follow-ups

- Narrow the global write lock, path by path, if a measured workload is limited by it. A lock for
  each host was built, was slower for people, and was left out (see multi-replica.md).
- #438: rolling upgrades on top of the expand/contract lint.
- Native `boolean` columns are a possible contract-phase refinement; not
  needed for correctness.
