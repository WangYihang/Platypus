# Database

The server stores all its state in a SQL database. Two backends are
supported:

| Backend | For | Selected by |
|---|---|---|
| **SQLite** (default) | Single-binary and small deployments: one file, no server to run. | Empty `--database-url`; the store is `<data-dir>/platypus.db`. |
| **PostgreSQL** | High-availability, multi-replica deployments. | `--database-url` set to a `postgres://…` URL. |

This is phase 2 of the deployment work (#415, #423). SQLite stays the default
so "drop one binary on a box" keeps working unchanged.

## Choosing the backend

`--database-url` (env `PLATYPUS_DATABASE_URL`, config key `database-url`)
selects the backend:

- **Empty** — SQLite at `<data-dir>/platypus.db`. This is the default.
- **`postgres://user:pass@host:5432/dbname?sslmode=require`** — PostgreSQL via
  the pgx driver.
- **`sqlite:/path/to.db`** or **`file:…`** — SQLite at an explicit path.

The SQLite files (`platypus.db`, `-wal`, `-shm`) are readable and writable by
the server's user only (`0600`). At every start the server takes group and
other access from existing ones that it owns, and warns about those it does
not own and about a data directory open to every user. So a backup job
needs to run as the server's user or root. Windows has no such modes.

Because the Postgres URL carries a password, use the `_FILE` secret variant in
containers: `--database-url-file` / `PLATYPUS_DATABASE_URL_FILE` reads the URL
from a mounted file (Docker/Kubernetes secret). The server never logs the URL;
startup logs only `Storage: postgres` or the SQLite path.

Tracing (OpenTelemetry, #417) and the `/readyz` database probe work the same on
both backends.

### Requirements and behaviour on PostgreSQL

- PostgreSQL 13 or later (tested with 17). The role needs to create tables,
  functions and triggers in its schema, and the `unaccent` extension
  (trusted since PostgreSQL 13, so a database owner can create it) — the
  first start creates the schema and the extension.
- The first start on an empty database creates the whole schema in one
  step; later upgrades apply migrations as on SQLite.
- Write transactions are serialised database-wide with an advisory lock,
  exactly as SQLite serialises writers, so every code path behaves the same
  on both backends; reads run concurrently.
- A server opens at most 30 connections (`--database-max-connections`);
  queries beyond that wait for a free one. All replicas together, and one
  more during a rolling update, must stay below `max_connections` of the
  database (100 by default). Each replica of a cluster keeps one more
  connection for events between replicas.
- Timestamps are stored with microsecond precision (SQLite keeps what Go
  produces).
- Activity search has the same semantics on both backends: case- and
  accent-insensitive, every word must match, the last word of a phrase as a
  prefix.

## Migrations and the expand/contract rule

Schema migrations live in `internal/storage/migrations/` as
`NNNNNN_name.sql`, replayed in order on startup; the highest applied version is
recorded in `schema_migrations`. On PostgreSQL an empty database starts from
`migrations/postgres/000044_baseline.sql`, the equivalent of the SQLite chain up
to version 44, and later versions are shared. Where the SQL of a version must
differ (full-text search, trigger syntax), a `NNNNNN_name.postgres.sql` sibling
with the **same version number** is used on PostgreSQL; the plain `.sql` file is
the SQLite (and default) body. A new migration that needs one adds both.

To support **zero-downtime rolling upgrades** (#438), where two server versions
share one database during a rollout, new migrations must be **additive
(expand/contract)**:

- **Allowed:** `ADD COLUMN` (nullable or with a default), `CREATE TABLE`,
  `CREATE INDEX`, new triggers.
- **Not allowed in a normal migration:** `DROP TABLE`, `DROP COLUMN`,
  `ALTER … RENAME`, `RENAME COLUMN`, or a table rebuild (create-copy-drop).
  These wait for a later release — the *contract* phase — after every replica
  running the old version is gone.

A contract-phase migration that genuinely must drop or rename marks itself with
a comment line:

```sql
-- platypus:contract the pre-v2.1 server that read this column is gone
ALTER TABLE hosts DROP COLUMN old_thing;
```

The marker also tells older servers to stay away. Applying a contract
migration records it in `schema_contracts` with the oldest server version
that may run on the result: the migration's own version, or the one given
as `requires=NNNNNN` right after the marker
(`-- platypus:contract requires=000052 why`). A server whose newest known
migration is below that refuses to start and fails `/readyz`. Expand
migrations record nothing, so a server one release behind keeps running on
a schema with more tables and columns than it knows: that is what lets two
versions share the database during a rollout. Hence the **two-release
rule**: release N adds the new shape (expand), a later release removes the
old one (contract), and an upgrade across a contract migration needs every
older server stopped first. See [upgrading](upgrading.md#the-two-release-rule).

The same holds for what goes **into** the columns: a new on-disk format
(a compressed payload, a new encoding) is written only after every
replica can read it. A replica advertises the formats it reads in its
`server_replicas` row (`formats`, trusted only from the boot that wrote
it, `formats_boot_id`). A writer asks `DB.FormatReady(ctx, format)` and
keeps the old format until every live replica lists the new one; a
single server (no `--cluster`) has no gate and switches at once. Readers
accept both formats for good. To add one: name it in
`internal/storage/formats.go`, list it in `ReadableFormats` in the
release that learns to read it, and gate the writer on `FormatReady`.
The first user is the compressed environment snapshot (#465, #484).
See [upgrading](upgrading.md#new-on-disk-formats).

Migrations run once: the whole run, including reading the current version,
happens in one transaction holding the write lock (a PostgreSQL advisory
lock, `BEGIN IMMEDIATE` on SQLite). Replicas that start together wait for
each other and the later ones find nothing to do.

`task lint` runs `internal/storage/migrations/lint.sh`, which rejects an
unmarked destructive statement in any migration added after this rule landed
(earlier migrations are grandfathered via the `.lint-grandfathered` manifest).
It is part of #438.

### Writing a migration that works on both databases

1. **Number.** Take the next free number after the highest file in
   `internal/storage/migrations/`; the lint fails on gaps and duplicates.
2. **Write portable SQL** in `NNNNNN_name.sql` where you can: `CREATE TABLE`,
   `ALTER TABLE … ADD COLUMN`, `CREATE [UNIQUE] INDEX … [WHERE …]`,
   `INSERT … ON CONFLICT DO NOTHING`, `CURRENT_TIMESTAMP`, with `TEXT`,
   `BIGINT` (ids, counters, 0/1 flags) and `DOUBLE PRECISION` columns. A shared
   file runs verbatim on PostgreSQL — nothing translates it — so timestamp
   columns (`DATETIME` here, `TIMESTAMPTZ` there), binary columns (`BLOB` /
   `BYTEA`), auto-increment ids and anything trigger- or FTS-related need an
   override.
3. **Otherwise add a `NNNNNN_name.postgres.sql` sibling** with the same version
   and the PostgreSQL body. The lint rejects SQLite-only constructs in a shared
   file that has no sibling: `INSERT OR …`, `REPLACE INTO`, `AUTOINCREMENT`,
   `datetime(`/`strftime(`/`julianday(`/`unixepoch(`, `PRAGMA`,
   `WITHOUT ROWID`, FTS5 / `USING fts…`, `GLOB`, backtick identifiers and the
   `DATETIME` / `BLOB` types. A
   `.postgres.sql` file without its base file fails too.
4. **Stay additive** (above); a contract step needs `-- platypus:contract`.
5. **Name reserved words** in double quotes (`"user"`, `"current_user"`).
   Repository SQL is written once with `?` placeholders; every bare `?` is a
   parameter on PostgreSQL, so jsonb's `?`/`?|`/`?&` operators are not
   available (use `jsonb_exists()`).
6. **Run both suites**: `go test ./internal/storage/` covers SQLite and
   PostgreSQL, and `TestPostgresSchemaMatchesSQLite` fails when the two schemas
   differ in tables, columns, indexes (unique / partial), triggers or seed rows.

## Full-text search parity

Activity search (#427) uses SQLite FTS5 (word-prefix AND matching). The
Postgres equivalent is the `activities.search_vec` `tsvector` column with a GIN
index, kept by a trigger and queried with `to_tsquery`, tokenised the same way
(lower-cased, accents folded, letter/digit runs). See
[docs/design/postgres.md](design/postgres.md).

## Migrating an existing SQLite deployment to PostgreSQL

Stop the server, then copy the data with the built-in tool:

```sh
platypus-server db migrate-to-postgres \
  --from /var/lib/platypus/platypus.db \
  --to  'postgres://platypus:pass@db:5432/platypus?sslmode=require'
```

Before copying it brings both databases to this binary's schema (the source
SQLite file is migrated exactly as starting the server would). The copy is one
transaction on the target: every table, the activity search index and the id
sequences, with each table's row count verified against the source. If
anything fails, nothing is written, so fix the cause and run it again. A target
that already holds data is refused unless `--truncate` is given, which replaces
it. Then point the server at the same `--database-url` and start it; keep the
SQLite file as a backup until you are satisfied.

Run the command with the same server version that last ran on the SQLite file
(or a newer one). The database URL can also come from a file:
`--to "$(cat /run/secrets/database-url)"`.

## The size of an SQLite file

When old data is deleted, by a retention setting for example, the file
`platypus.db` stays as large as it was. The space inside it is free, and new
data uses it before the file grows again. So there is normally nothing to do.

To give the space back to the disk, stop the server and run, as the user the
server runs as:

```sh
sqlite3 /var/lib/platypus/platypus.db 'VACUUM;'
```

It writes the whole database again, so it needs free space for up to two more
copies of the data that is left: one in the folder for temporary files, one
beside the database. In a test with 100 hosts, login events older than 90 days
were deleted from a file of 1.3 GB, which left 0.5 GB free inside it. `VACUUM`
then took 4 seconds and made the file 0.7 GB. Larger files were not measured;
expect at least as many times longer as there is more data. Make a
[backup](deploy-compose.md#backup-and-restore) before.

PostgreSQL uses freed space again in the same way, and its autovacuum looks
after that.

## Running PostgreSQL

Platypus does **not** bundle a production PostgreSQL in its Compose file or
Helm chart — operating a database is a deployment decision. Use one of:

- a **managed** database (Amazon RDS / Aurora, Google Cloud SQL, Azure
  Database, …);
- a Postgres run by a Kubernetes **operator** such as
  [CloudNativePG](https://cloudnative-pg.io/) or the
  [Zalando postgres-operator](https://github.com/zalando/postgres-operator);
- for Compose, an external Postgres container or host you manage.

Point `--database-url` at it. In the Helm chart set `secrets.databaseUrl` (or a
`database-url` key in `secrets.existingSecret`); in Compose set
`PLATYPUS_DATABASE_URL`. PostgreSQL is required to run several replicas
(`--cluster`, `replicaCount > 1` in the chart); see
[multi-replica](design/multi-replica.md).

## Testing against PostgreSQL

`go test ./internal/storage/...` (and so `task check`) runs the storage suite
on SQLite and, concurrently, on PostgreSQL: against
`PLATYPUS_TEST_POSTGRES_URL` (a role that may create databases, e.g.
`postgres://postgres:secret@127.0.0.1:5432/postgres?sslmode=disable`) or, when
that is unset, a throwaway `postgres:17` container the harness starts itself
(`PLATYPUS_TEST_POSTGRES_IMAGE` overrides the image). **When neither works the
run fails** — the backends must not drift silently. On a machine without Docker,
`PLATYPUS_SKIP_POSTGRES=1` opts out with a loud warning; don't use it for a
change that touches storage. `scripts/task test -- postgres` runs only the
PostgreSQL pass (storage suite and `migrate-to-postgres`). Each test gets its
own database, cloned from a migrated template and dropped afterwards.

The multi-replica tests (`TestMultiReplicaCluster`, `TestRollingUpgrade`)
need PostgreSQL and S3 (MinIO) together. S3 follows the same rule: no
service fails the run, `PLATYPUS_SKIP_S3=1` opts out with a warning (see
[object storage](object-storage.md#testing)).

In tests, `storage.OpenTestDB` (via `newTestDB` / `newTestDBFile`) opens the
backend of the current pass; tests of SQLite-only behaviour (query plans,
pragmas, FTS5 internals) call `SkipOnPostgres`.
