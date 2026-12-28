# Databases (PostgreSQL, MySQL, MariaDB, Redis)

A plugin of Platypus for Linux hosts, to install where you need it. It shows for each database on the host:

- the connections against the limit
- whether replication runs, and how far a replica is behind
- the size of each database, and for Redis the memory in use

It changes nothing, stores nothing, and looks when you ask.

## Install and use

The plugin comes with the server, but no host gets it by itself. Press **Install** beside it under **Plugins** on
the host, or start in the **Marketplace** under *Included with the server*. What it asks for is ticked
([more](USERS.md#included-with-the-server)). From a terminal:
`platypus-cli plugin install sys-databases-linux --host HOST`. Its report is then in the side list of the host. Installing needs `plugins:manage`, the
report `rpc:invoke`, and both an agent of v2.1.0 or later.

**Look at the commands before you approve.** The dialog shows each query the plugin can ever run, and as which
user. It cannot change them, and a new version with another query is not installed until somebody approves it ([more](SECURITY.md#fixed-commands-commands)).

## Where it works without a password

Platypus stores no password for a database, and the plugin asks for none. It gets in where the
database lets a local system user in by itself. The agent has to run as root for the first three.

| Database | Works | Does not work |
|---|---|---|
| PostgreSQL | on port 5432, as installed by Debian, Ubuntu and PGDG (`peer`) | where `pg_hba.conf` asks for a password on the socket |
| MariaDB | as installed by packages (`unix_socket`) | where root was given a password instead |
| MySQL | packages of Ubuntu (`auth_socket`) | packages of mysql.com, where root has a password |
| Redis | on port 6379 without `requirepass` | with a password, on another port, or only with TLS |

Where it does not work, the notes say *It lets nobody in without a password*. Do not take a password
away only for this page: for Redis that would open it to every local user.

**An agent that is not root shows nothing for PostgreSQL, MySQL and MariaDB**, and the notes say so: only root can become
the user that the database lets in. Redis works without root.

The client of the database (`psql`, `mysql`, `redis-cli`) has to be installed, in directories that only root can change. Otherwise the
agent does not start it, and the notes say that.

## What the numbers mean

| | Warning | Critical |
|---|---|---|
| Connections | from 80 % of the limit | from 95 % |
| Delay of a replica | from 60 seconds | from 600 seconds |
| Replication stopped | PostgreSQL | MySQL, MariaDB, Redis |

- **Delay** is how old the last change is that the replica applied, or 0 if it applied all. A PostgreSQL replica
  that lost its primary counts on, even if nothing changes there.
- **Data behind** is only known on the primary. Look there too: a primary lists its PostgreSQL and
  Redis replicas. MySQL and MariaDB show the delay on the replica only.
- **Sizes** of MySQL and MariaDB are their own estimates. The 100 largest databases are shown.

## What it does not see

- databases in containers, and other hosts, such as a managed database
- PostgreSQL before version 10, and sockets outside `/run/postgresql`
- PostgreSQL on another port than 5432: it is named, but not asked
