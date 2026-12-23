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
[backup](deploy-compose.md#backup-and-restore), stop the server, and run this as the
user of the server:

```sh
sqlite3 /var/lib/platypus/platypus.db 'VACUUM;'
```

It writes the database again and needs free space for up to two copies of the
data that is left: one in the folder for temporary files, one beside the
database. In a test, a file of 1.3 GB with 0.5 GB free inside became 0.7 GB in 4
seconds.

## PostgreSQL

Platypus brings no PostgreSQL of its own. Use a managed one, one that a
Kubernetes operator runs (such as [CloudNativePG](https://cloudnative-pg.io/) or the
[Zalando postgres-operator](https://github.com/zalando/postgres-operator)), or your own. Give its URL to
the server: in Compose `PLATYPUS_DATABASE_URL`, in the Helm chart
`secrets.databaseUrl`, or the key `database-url` in `secrets.existingSecret`.

- **Version** 13 or later; tested with 17.
- **Rights**: the user must be able to create tables, functions and triggers
  in its schema, and the extension `unaccent`. The owner of the database can.
  The first start creates everything.
- **Connections**: a server opens at most 30 (`--database-max-connections`), and
  one more with `--cluster`. All replicas together, and one more replica during
  a rolling update, must stay below `max_connections` of the database (100 by
  default). When all are in use, queries wait.
- **Writes** happen one after the other in the whole database, as on SQLite.
  Reads run at the same time.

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

The command brings both databases to the version of the program, copies
everything and compares the number of rows. If something fails, PostgreSQL keeps none
of the copied data: fix the cause and run it again. It refuses a database that
already has data; `--truncate` **replaces that data**.

## Upgrades

The server changes the structure of the database itself when a new version
starts. Make a backup before: see [upgrading](upgrading.md).
