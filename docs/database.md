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

Because the Postgres URL carries a password, use the `_FILE` secret variant in
containers: `--database-url-file` / `PLATYPUS_DATABASE_URL_FILE` reads the URL
from a mounted file (Docker/Kubernetes secret). The server never logs the URL;
startup logs only `Storage: postgres` or the SQLite path.

Tracing (OpenTelemetry, #417) and the `/readyz` database probe work the same on
both backends.

> **Status.** The dialect layer, driver selection, configuration and the
> rolling-upgrade migration lint are in place. The Postgres schema migrations
> and the per-repository query conversion are being landed incrementally
> (`docs/design/postgres.md`); until they ship, a `postgres://` URL connects
> but the migrations step reports that the Postgres schema is not yet bundled.
> The SQLite path is unaffected.

## Migrations and the expand/contract rule

Schema migrations live in `internal/storage/migrations/` as
`NNNNNN_name.sql`, replayed in order on startup; the highest applied version is
recorded in `schema_migrations`. A Postgres-specific body for a version, where
the SQL genuinely differs (full-text search, trigger syntax), is a
`NNNNNN_name.postgres.sql` sibling with the **same version number**; the plain
`.sql` file is the canonical/SQLite body.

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

`task lint` runs `internal/storage/migrations/lint.sh`, which rejects an
unmarked destructive statement in any migration added after this rule landed
(earlier migrations are grandfathered via the `.lint-grandfathered` manifest).
This is the first piece of #438.

## Full-text search parity

Activity search (#427) uses SQLite FTS5 (word-prefix AND matching). The
Postgres equivalent is a `tsvector` column with a GIN index, queried with a
`tok:*` prefix `to_tsquery`, giving the same search semantics. The query layer
picks the predicate by dialect. See `docs/design/postgres.md`.

## Migrating an existing SQLite deployment to PostgreSQL

Stop the server, then copy the data with the built-in tool:

```sh
platypus-server db migrate-to-postgres \
  --from /var/lib/platypus/platypus.db \
  --to  'postgres://platypus:pass@db:5432/platypus?sslmode=require'
```

It runs the Postgres migrations on the target, copies every table (verifying
row counts), and refuses a non-empty target unless `--truncate` is given, so it
is safe to re-run against an empty database. Point the server at the same
`--database-url` and start it.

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
`PLATYPUS_DATABASE_URL`. The chart keeps `replicaCount: 1` until multi-replica
support lands (#425); PostgreSQL is the prerequisite that makes lifting that
possible.
