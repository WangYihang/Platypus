# PostgreSQL as a second server database (#423)

Phase 2 of #415. The goal is to let the server run on **PostgreSQL** for
high-availability, multi-replica deployments while keeping **SQLite** as the
default for single-binary and small installs. #438 (zero-downtime rolling
upgrades) builds on this, so the design is constrained from the start:

> **Additive (expand/contract) migrations only.** During a rolling upgrade
> two server versions share one database. A migration may only *add* columns
> (nullable or with a default), tables and indexes. Dropping, renaming or
> rebuilding a table happens in a later release, after the old version is
> gone, and only when explicitly marked as a contract step.

This document is the plan and the survey of what has to change. It is kept in
the tree as the living design reference.

## 1. Survey of the current storage layer

`internal/storage` is ~16k LOC: one repository file per aggregate (hosts,
sessions, activities, security scans, …), a single `Open()` entry point in
`db.go`, and 44 embedded migrations under `migrations/`. Everything is
SQLite-only today via `modernc.org/sqlite` (pure Go, CGO-free). `otelsql`
(#417) wraps the driver for tracing.

The whole server holds a concrete `*storage.DB` (which embeds `*sql.DB` by
struct promotion); nothing constructs its own connection. That single choke
point is what makes a second backend tractable — the dialect lives on `DB`
and the ~70 call sites do not change.

### 1.1 SQLite-specific SQL in the repositories

A grep of `internal/storage/*.go` (excluding tests) finds a small, bounded set
of dialect-sensitive constructs:

| Construct | Where | Postgres equivalent |
|---|---|---|
| `?` placeholders | 44 files | `$1,$2,…` — rewritten by a rebind helper |
| `INSERT OR IGNORE` | `enrollment_presets.go`, `mesh_stats.go` (×2) | `INSERT … ON CONFLICT DO NOTHING` |
| `ON CONFLICT(cols) DO UPDATE SET … excluded.x` | `admin_settings.go`, `host_plugins.go`, `plugin_install_blocks.go`, `projects.go`, `security_scans.go` | identical syntax; `excluded` is the same in PG. Needs an explicit conflict target (SQLite accepts it too), so these are already portable except for the `INSERT OR` form above |
| `RETURNING id` | `resumable_jobs.go:407` | identical in PG ≥ 12 |
| `res.LastInsertId()` | `activities.go:190` | PG has no `LastInsertId`; use `RETURNING id` + `QueryRow` |
| `unixepoch()` / `datetime('now')` / `strftime(...)` | `db.go` (schema_migrations), tests | `extract(epoch from now())::bigint`, `now()`, `to_char(...)` |
| FTS5 `MATCH` over `activities_fts` | `activity_filter.go` | `tsvector @@ to_tsquery(...)` (see §3) |
| `rowid` (FTS subquery) | `activity_filter.go` | FTS carries the real `id`, not a rowid, on PG |

Time and timestamp representation: columns are declared `DATETIME` /
`INTEGER` and the Go code mostly stores RFC3339 strings or unix seconds, so
the representation is already explicit rather than relying on SQLite affinity.
Booleans are stored as `0/1` integers. Both are portable if the Postgres
schema uses `TEXT`/`BIGINT`/`SMALLINT` with the same stored values rather than
native `timestamptz`/`boolean`. **Decision: match the SQLite representation on
Postgres** (TEXT timestamps, 0/1 booleans, `BIGINT` ids) so the repository Go
code and the row scanners are identical on both. Native PG types are a later,
contract-phase refinement, not needed for correctness.

### 1.2 Concurrency-sensitive code

- **`_txlock=immediate`** (db.go): every SQLite `BEGIN` takes the write lock
  up front so contenders serialise on `busy_timeout` instead of failing with
  `SQLITE_BUSY_SNAPSHOT`. #427 activity coalescing relies on this. Postgres
  has MVCC and real row locks, so the equivalent is `SELECT … FOR UPDATE` on
  the row being coalesced into, inside the coalescing transaction.
- **Activity coalescing** (`activity_coalesce.go`): "find the latest open row
  for this coalesce_key and bump its count, else insert". On SQLite the
  immediate-lock serialises the read-modify-write. On Postgres the lookup must
  `FOR UPDATE SKIP LOCKED` / `FOR UPDATE` the candidate row, or rely on the
  partial unique index + `ON CONFLICT`.
- **One-active resumable job** (`resumable_jobs.go`): a partial unique index
  enforces at most one active job per host; the claim uses `RETURNING`. On
  Postgres a partial unique index + `INSERT … ON CONFLICT DO NOTHING
  RETURNING` or `SELECT … FOR UPDATE` gives the same guarantee.
- **Leases / `host_list_revs`** (#435, migration 000044): triggers bump a
  per-project revision. Trigger *syntax* differs (see §3).

These need race tests on both backends (`-race`, N goroutines contending),
which already exist for SQLite (`*_scaling_test.go`, `activity_coalesce_test.go`).

### 1.3 Migrations

44 files, `NNNNNN_name[.up].sql`, replayed in one transaction by
`runMigrations`. Several are **destructive** and would violate the
expand/contract rule if written today — `000008_drop_listeners`,
`000009_drop_agent_sessions`, `000014_drop_refresh_tokens`,
`000017_drop_aat`, `000016_rename_enrollment_tokens`, and the
`resumable_jobs` rebuild (000037/000042). These predate the rule and are
**grandfathered** (§4). New migrations (version > 44) must be additive unless
marked as a contract step.

SQLite-specific migration DDL that has no direct PG translation:
- **FTS5 virtual table + sync triggers** (000041) → `tsvector` column + GIN
  index + a PL/pgSQL trigger (§3).
- **`CREATE TRIGGER … BEGIN … END`** SQLite body syntax (000041, 000044) →
  Postgres needs `CREATE FUNCTION … RETURNS trigger` + `CREATE TRIGGER …
  EXECUTE FUNCTION`.
- **`ALTER TABLE ADD COLUMN`** is fine on both.
- Partial indexes (`… WHERE col IS NOT NULL`) are supported by both.

## 2. Dialect layer

No ORM. A small explicit `Dialect` interface plus per-dialect SQL where the
two differ. `DB` carries its `Dialect`; repositories ask the dialect for the
handful of things that vary.

```
type Dialect interface {
    Name() string                 // "sqlite" | "postgres"
    Rebind(query string) string   // ? -> $1,$2 for postgres; identity for sqlite
    Now() string                  // SQL expression for "unix seconds now"
    // upsert / conflict helpers added as repositories are converted
}
```

- `Open(path)` keeps its exact current behaviour (SQLite, the embedded DSN
  with the WAL/foreign_keys/busy_timeout/synchronous pragmas and
  `_txlock=immediate`). **SQLite behaviour is unchanged.**
- `OpenURL(url)` dispatches on the URL scheme: a bare path or `file:`/
  `sqlite:` URL → the SQLite path; `postgres://` / `postgresql://` → the pgx
  stdlib driver (`github.com/jackc/pgx/v5/stdlib`), wrapped in the same
  `otelsql` options (#417 tracing on both).
- The migration runner is dialect-aware: `schema_migrations`'s timestamp uses
  `dialect.Now()`, and migration files may have a per-dialect override —
  `NNNNNN_name.up.sql` is the shared/SQLite body; an optional
  `NNNNNN_name.postgres.sql` replaces it on Postgres. Same version numbers.

Repositories convert incrementally: a converted repository wraps its SQL in
`db.Dialect.Rebind(...)` and uses the dialect helpers for upserts/time. Until
a repository is converted it still runs on SQLite exactly as before.

## 3. Full-text search on Postgres (#427 parity)

SQLite FTS5 gives a **word-prefix AND** search: every token the user typed
must match as a prefix. On Postgres the equivalent is a `tsvector` column
(generated from `action || target_label || meta`) with a **GIN** index, queried
with `to_tsquery` built as `tok1:* & tok2:* & …`. `pg_trgm` is the fallback if
prefix semantics need loosening. The sync that SQLite does with FTS triggers is
done on PG with a single `BEFORE INSERT OR UPDATE` trigger maintaining the
`tsvector` column — cheaper than the external-content FTS5 triggers and, like
them, untouched by the coalescing `UPDATE` (which only writes `count`/`last_at`).
The query builder (`activity_filter.go`) picks the FTS predicate by dialect.

## 4. Destructive-migration lint (first piece of #438)

`task lint` rejects destructive statements in **new** migrations
(`DROP TABLE`, `DROP COLUMN`, `ALTER … RENAME`, `RENAME COLUMN`, and the
SQLite table-rebuild idiom) unless the migration is explicitly marked a
contract step with a `-- platypus:contract` comment. Existing migrations
(version ≤ 44 at the time the rule lands) are grandfathered by a baseline
version in the checker. This is implemented as a shell checker wired into
`_lint:go` so it runs under `task check`, matching the existing
`deploy/compose/check-config.sh` / `deploy/helm/check.sh` pattern. The rule is
documented in `docs/database.md`.

## 5. Migration tool

`platypus-server db migrate-to-postgres --from <sqlite> --to <url>` copies a
stopped server's SQLite data into a fresh Postgres database: it runs the
Postgres migrations on the target, then copies every table in FK-safe order
inside one transaction, verifies row counts, and is safe to re-run against an
empty target (it refuses a non-empty target unless `--truncate`). Documented in
`docs/database.md`.

## 6. Configuration

`database.url` (`--database-url` / `PLATYPUS_DATABASE_URL`) selects the
backend; empty keeps the SQLite file at `<data-dir>/platypus.db`. A
`--database-url-file` sibling (`_FILE` secret support, #419) reads the URL —
which carries the Postgres password — from a file for Docker/Kubernetes
secrets. Surfaced through the existing config system and regenerated into
`docs/configuration.md`.

## 7. Deployment

- **Compose** (`deploy/compose`): an optional `PLATYPUS_DATABASE_URL` wired
  from a secret; no bundled production Postgres (documented: use a managed DB
  or an external container).
- **Helm** (`deploy/helm/platypus`, #422): an optional external Postgres URL
  from the existing secret. The chart does **not** bundle a production
  Postgres — documented to use an operator (CloudNativePG / Zalando) or a
  managed service. Replicas stay pinned to 1 until #425.

## 8. Phasing of the work

1. **Foundation (this change):** dialect layer + `OpenURL` + pgx wiring +
   per-dialect migration loader; config (`database.url`, `_FILE`); the
   destructive-migration lint; docs (`database.md`, this design doc);
   Compose/Helm Postgres knob; the `db migrate-to-postgres` command.
   **SQLite behaviour unchanged; `task check` green.**
2. **Postgres schema:** author the 44 equivalent Postgres migrations
   (`.postgres.sql`), including the `tsvector`/GIN FTS and PL/pgSQL triggers.
3. **Repository conversion:** rebind placeholders, dialect upserts/time, the
   FTS predicate, and the concurrency-sensitive paths (coalescing,
   one-active job) with `FOR UPDATE` / unique-index semantics on PG.
4. **Dual test suite:** run the full storage suite against both — SQLite
   always, Postgres via a pinned `postgres:17` container or
   `PLATYPUS_TEST_POSTGRES_URL`, skipped with a clear notice when neither is
   available so `task check` stays green without docker; `task test -- postgres`
   requires it. Race tests on both.
