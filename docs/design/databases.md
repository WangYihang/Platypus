# Databases: connections, replication, size (#605)

**Status: built**, for v2.1.0, as the plugin `com.platypus.sys-databases-linux`. It is in the server like
the other system plugins, but no host gets it by itself. How to use it is in
[Databases](../plugins/DATABASES.md); how it is shown in [plugins with a report](optional-plugin-pages.md).

One method, `report`, for PostgreSQL, MySQL, MariaDB and Redis that are installed on the host.

## Without a password

Platypus stores no password for a database, asks for none and reads none from a file. So the plugin only
gets in where the database lets a local user in by itself:

| Database | How | Works | Does not work |
|---|---|---|---|
| PostgreSQL | `psql` over the socket in `/run/postgresql`, port 5432, as the system user `postgres` | as installed by Debian, Ubuntu and PGDG: `peer` | where `pg_hba.conf` asks for a password on the socket |
| MariaDB | client over the socket, as root | as installed by packages: `unix_socket` | where root was given a password instead |
| MySQL | the same | packages of Ubuntu: `auth_socket` | packages of mysql.com and the Docker image: root has a password |
| Redis | `redis-cli INFO` on 127.0.0.1:6379 | no `requirepass` | with a password, only TLS, or another port |

Where it does not work, the page says *lets nobody in without a password*. That is an answer, not an error.
The home directory is `/dev/null` for all of them, and `--no-defaults` and `passfile=/dev/null` are set, so that a password in `~/.pgpass`, `~/.my.cnf` or `/etc/mysql`
is never used by chance.

## What is asked

- **PostgreSQL**: `pg_stat_activity`, `pg_stat_replication`, `pg_stat_wal_receiver`, `pg_database_size`,
  in a session that is read-only and ends a query after 5 seconds. Its search path is `pg_catalog` only: before PostgreSQL 15
  every user may create a function in `public`, which would otherwise run as the superuser.
- **MySQL, MariaDB**: `Threads_connected`, `max_connections`, `SHOW REPLICA STATUS`, `information_schema.tables`.
  MySQL 8 would store the sizes it looks up; `information_schema_stats_expiry=0` prevents that.
- **Redis**: `INFO`. Size is the memory in use.

The delay of a replica is the time of the last change it applied, or 0 when it applied all it received *and* is connected:
a replica that lost its primary looks up to date otherwise.

*Warning* from 80 % of the connections or 60 seconds of delay, *critical* from 95 % or 600 seconds, or when replication stopped.

## Decisions taken for the owner

| Decision | Price |
|---|---|
| [Fixed commands](fixed-commands.md) in the manifest, not `exec` with `runuser` and `psql` | The agent has to be root for PostgreSQL, MySQL and MariaDB, and of this release. Without root the page says why it shows nothing. The queries stand in `plugin.yaml`, and a new query has to be approved |
| PostgreSQL on port 5432 only | Other servers in `/run/postgresql` are named, not asked |
| No password anywhere | No answer from MySQL as mysql.com packages it, nor from most Redis with a password |
| Redis on port 6379 only | Other instances are not seen. Asking other ports would send `INFO` to programs that are not Redis |
| PostgreSQL only in its usual directory, not `/tmp` | Anybody could put a socket into `/tmp` and answer. MySQL and MariaDB are asked where their own client looks |
| Text of errors stays on the host | The page has a code for *no access* and one for *no answer*; the log of the database has the rest |

## For the changelog

- **Databases** (#605), a plugin to install where it is needed: connections against the limit, replication delay and size of
  PostgreSQL, MySQL, MariaDB and Redis. It stores no password and changes nothing.
