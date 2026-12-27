# Database

The server keeps all its state in one SQL database:

| Database | For | How to choose it |
|---|---|---|
| **SQLite** (default) | One server. A single file, nothing else to run. | Leave `--database-url` empty: the file is `<data-dir>/platypus.db`. For another place use `sqlite:/path/to.db` or `file:…`. |
| **PostgreSQL** | Several replicas (`--cluster`), or if you run PostgreSQL anyway. | Set `--database-url` to `postgres://user:pass@host:5432/dbname?sslmode=require`. |

The environment variable is `PLATYPUS_DATABASE_URL`, the key in the
configuration file `database-url`. The URL has a password in it, so in
containers put it in a file and set `PLATYPUS_DATABASE_URL_FILE`
(`--database-url-file`). The server never logs the URL.

## SQLite

Only the user of the server can read and write the files (`platypus.db`, `-wal`,
`-shm`), so run backups as this user or as root. At each start the server takes
access from others where the files are its own, and otherwise warns, as it does
when every user can open the data directory. On Windows it does not check this.

### The size of an SQLite file

When old data is deleted, the file does not get smaller. New data uses the free
space inside it first, so normally there is nothing to do.

To give the space back to the disk, make a
[backup](backup.md), stop the server, and run this as the
user of the server:

```sh
sqlite3 /var/lib/platypus/platypus.db 'VACUUM;'
```

It writes the database again and needs free space for up to two copies of the
data that is left: one in the folder for temporary files, one beside the
database. In a test, a file of 1.3 GB with 0.5 GB free inside became 0.7 GB in 4
seconds.

### When the disk of the server is full

The server warns before: when a disk that it writes to has less than a tenth free (at least 1 GB, at most 10 GB;
less on a very small disk), and again below 200 MB. Administrators see it in the status bar, and under
[*Admin → Server status*](observability.md#server-status-in-the-web-ui) what takes the space. New [server-wide channels](alerts.md#other-events) are told of
it, unless you switch `server.disk_low` off.

When it is full, the web UI shows a notice on every page, and administrators see how much is free. The log has one
line, `database.cannot_save`, and `/readyz` says [`degraded`](observability.md#health-checks) but
stays `200`, so that nothing restarts the server.

- **Goes on**: the agents stay connected, and their hosts online. Terminals, commands and downloads work.
- **Waits**: entries of the activity log, up to 4096 of them, in memory. They are written once there is room.
  Do not restart the server before that, or they are lost; each lost one is named in the log.
- **Does not work**: signing in, changing anything, uploading a file, making a backup. A terminal opens without
  a recording. Measurements of the usage in that time are missing.
- Nobody is told that hosts are offline because the server could not write.

Make room, and the server goes on by itself within half a minute. What is safe to remove, from the shell of the
server:

- What does not belong to Platypus, such as old container images (`docker image prune`) and logs.
- Old backups in the data directory, after you copied them elsewhere.

**Never delete `platypus.db` or `platypus.db-wal`**, nor empty them: they are the database, and the second has its
newest changes. Do not delete files of recordings by hand either: an administrator who is still signed in can delete recordings in the web UI, also while the
disk is full, one at a time.

A server that is started while its disk is full can fail with `the disk of the database is full`. Make room and start it
again.

With PostgreSQL the same happens when its own disk is full or it is read-only, such as during a failover.

## PostgreSQL

With Compose, [one line in `.env`](deploy-compose.md#postgresql) runs PostgreSQL beside the server. Or use a
managed one, one that a Kubernetes operator runs (such as [CloudNativePG](https://cloudnative-pg.io/) or the
[Zalando postgres-operator](https://github.com/zalando/postgres-operator)), or your own. Give its URL to
the server: in Compose `PLATYPUS_DATABASE_URL`, in the Helm chart
`secrets.databaseUrl`, or the key `database-url` in `secrets.existingSecret`.

- **Version** 13 or later; tested with 17.
- **Rights**: the user must be able to create tables, functions and triggers
  in its schema, and the extension `unaccent`. The owner of the database can.
  The first start creates everything. It also creates the extension `pg_trgm`, for a fast search in the
  command history. Without the right to do so that search is slow, and the log says at each start what to run:
  `database.search_index_missing`. Run these commands in `psql`, one after the other: all in one `psql -c` fail.
- **Connections**: a server opens at most 30 (`--database-max-connections`), and
  one more with `--cluster`. All replicas together, and one more replica during
  a rolling update, must stay below `max_connections` of the database (100 by
  default). When all are in use, queries wait.
  One of the 30 is for transactions that write, 29 are for the rest.
- **Few connections allowed**: set `--database-max-connections` to at most
  (`max_connections` − 3 reserved for superusers − those of other programs) ÷ (replicas + 1),
  and one less with `--cluster`. With 100 connections and nothing else, that is 31 for two replicas and 23
  for three. The smallest value is 5.
- **PgBouncer** works in its `session` mode, with a `default_pool_size` of at
  least the connections of all replicas as above. In `transaction` mode set
  `max_prepared_statements` to 200 or so (PgBouncer 1.21 or later), or add `default_query_exec_mode=exec` to
  the URL; otherwise requests fail with *prepared statement already exists*. A smaller pool is enough then: one connection for each
  replica, whose writer may wait, and as many as reads should run at once. `--cluster` cannot use the
  `transaction` mode: replicas would not hear from each other, as PgBouncer does not pass on `LISTEN`.
- **Writes** happen one after the other in the whole database, as on SQLite.
  Reads run at the same time, also while writes wait. If a server waits 2 seconds or longer for the writes of
  another one, its log says so: `database.write_waited`. How many writes wait now is the
  [metric](observability.md#server-metrics) `platypus_db_writers_waiting`.

### Settings of PostgreSQL

PostgreSQL comes set for a very small machine. These settings suit Platypus; the ones for
Compose follow from `PLATYPUS_POSTGRES_MEMORY`. Give a managed database the same, or
keep what its provider chose for its size.

| Setting | Value | 2 GB | 8 GB | 16 GB |
|---|---|---|---|---|
| `shared_buffers` | a quarter of the memory | 512MB | 2GB | 4GB |
| `effective_cache_size` | three quarters | 1536MB | 6GB | 12GB |
| `maintenance_work_mem` | a sixteenth | 128MB | 512MB | 1GB |
| `max_wal_size` | `4GB` | | | |
| `random_page_cost` | `1.1` with an SSD | | | |

Leave `synchronous_commit` and `fsync` on: without them a crash loses what the
server has already confirmed. With 1,000 hosts and a year of data the database takes about 14 GB.

## Migrating an existing SQLite deployment to PostgreSQL

1. Stop the server.
2. Copy the data, with the version of `platypus-server` that ran last, or a
   newer one:

   ```sh
   platypus-server db migrate-to-postgres \
     --from /var/lib/platypus/platypus.db \
     --to  'postgres://platypus:pass@db:5432/platypus?sslmode=require'
   ```

   To take the URL from a file, use `--to "$(cat /run/secrets/database-url)"`.
3. Set `--database-url` to the same URL and start the server.
4. Keep the SQLite file as a backup until you are sure that everything works.

In a test, 11 GB of 1,000 hosts took 6 minutes. The command brings both databases to the version of the program, copies
everything and compares the number of rows. PostgreSQL does not store the character NUL or broken UTF-8, which a shell
history can have: they become `�`, and the last line says in how many texts. If something fails, PostgreSQL keeps none
of the copied data: fix the cause and run it again. It refuses a database that
already has data; `--truncate` **replaces that data**.

## Upgrades

The server changes the structure of the database itself when a new version
starts. Make a [backup](backup.md) before: see [upgrading](upgrading.md).
