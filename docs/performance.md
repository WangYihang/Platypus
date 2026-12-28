# Performance

What a server needs for 100, 1,000 and 5,000 hosts, and what an agent costs. More
than 5,000 hosts are not measured.

The numbers come from a virtual machine with 4 cores (2.10 GHz), 16 GB of memory and a slow
disk, in December 2026. The server, the database and the simulated agents and users shared it. Add
your own network to the times. All results, and how to measure it yourself, are in
[the design note](design/performance.md#results).

## The server

With a year of data, and 3 or 10 people at work:

| | SQLite 100 | PostgreSQL 100 | SQLite 1,000 | PostgreSQL 1,000 |
|---|---|---|---|---|
| Memory, highest | 187 MB | 161 MB | 411 MB | 352 MB |
| CPU cores, nobody works | 0.02 | 0.01 | 0.07 | 0.04 |
| CPU cores, people work | 0.04 | 0.02 | 0.54 | 0.19 |
| Database after a year | 1.1 GB | 1.5 GB | 10.6 GB | 14.4 GB |
| A page opens, 95 of 100 times within | 13 ms | 18 ms | 160 ms | 41 ms |
| A search ends, 95 of 100 times within | 0.16 s | 0.13 s | 2.5 s | 1.1 s |
| After a restart, all hosts online | 1.9 s | 1.9 s | 2.6 s | 3.9 s |
| After a restart, everything collected again | 5 s | 17 s | 65 s | 222 s |

The memory of PostgreSQL itself is not in the table. For large exports and recordings of 1 GB,
five at once, the server with 1,000 hosts took up to 493 MB.

### 5,000 hosts

One server carries 5,000 hosts, with PostgreSQL. That was measured once each, with simulated hosts on a new
server: with everything they report at first, but not with a year of data. Server, PostgreSQL and simulated hosts
shared 4 cores, here of 2.80 GHz:

| | |
|---|---|
| Memory of the server, highest | 2.3 GB |
| CPU cores, nobody works | 0.75, and 0.32 for PostgreSQL and the system |
| Signing in, 95 of 100 times within; the longest in an hour | 0.35 s; 1.1 s |
| Host list, terminal or command on one host, the longest in an hour | 0.6 s |
| One command on 500 hosts | 3.3 s |
| After a restart, all hosts online | 14 s |

**The first seconds after a restart are slow**: the server answers after about 4 s, and signing in took
up to 4.5 s while all hosts connected.

**New hosts need time.** When all 5,000 enrol within 5 minutes, each has a terminal and files within 4 s.
The first inventories of all take about an hour, and the server can be used meanwhile.

### SQLite or PostgreSQL

- **Up to 500 hosts, SQLite is enough.** It needs less space and is ready sooner after a restart.
- **From 500 hosts on we advise PostgreSQL.** SQLite works with 1,000, but with a year of data searches
  and pages are slower there: see the table [above](#the-server).
- **Above 1,000 hosts, use PostgreSQL.** SQLite was not measured there.
- Several replicas of the server need PostgreSQL.

SQLite stores one change at a time, which shows most when many hosts enrol at once. On a new server,
measured once each, all hosts enrolling within a minute:

| SQLite | 200 | 500 | 1,000 |
|---|---|---|---|
| A new host has a terminal and files, the longest | 2.0 s | 5.6 s | 10.9 s |
| Host list meanwhile, the longest | 0.3 s | 1.8 s | 3.1 s |
| First inventories of all hosts | 1.5 min | 4 min | 8 min |
| After that: host list, terminal or command, the longest in a minute | 0.03 s | 0.06 s | 0.12 s |

### Growth of the database

An average host adds about 8 MB a year on SQLite and 10 MB on PostgreSQL:

| | SQLite | PostgreSQL |
|---|---|---|
| Login events | 5.1 MB | 6.4 MB |
| Usage, a row for each hour | 1.4 MB | 2.4 MB |
| Activity log | 1.2 MB | 1.1 MB |
| Reports, bulk commands, recordings, alerts, transfers | 0.1 MB | 0.1 MB |

In addition, each host has up to 1.5 MB that does not grow, and up to 2.8 MB of usage by the minute.
The files of the recordings are not counted.

So plan this much for PostgreSQL after a year. The numbers for 100 and 1,000 are measured, the others
are calculated from them:

| Hosts | Database | Disk for it |
|---|---|---|
| 100 | 1.5 GB | 5 GB |
| 1,000 | 14.4 GB | 30 GB |
| 5,000 | 72 GB | 150 GB |
| 10,000 | 144 GB | 300 GB |

The disk has room for the database twice, which an upgrade can need when it builds large tables or indexes
anew. Backups on the same disk come on top.

**If many of your hosts are open to the internet, limit how long login events are
kept**: set `inventory.auth_events_retention_days` ([host inventory](host-inventory.md)). They
are kept for ever by default, and 1,000 a day for a year are about 260 MB on SQLite and 370 MB
on PostgreSQL; a failed login that two logs record counts twice. After a month failed logins are
[summed by hour](inventory/access.md#sums-of-old-failed-logins). In a test with many addresses and names a
quarter of the rows was left.

An SQLite file does not get smaller by itself:
[database](database.md#the-size-of-an-sqlite-file).

[Watched files](inventory/changes.md#file-integrity) take about 0.25 MB for a host with 200 of
them, and 2 kB for each change of a small file.

### Known limits

- **After a restart**, signing in takes about 2 s while 1,000 agents connect. Agents try
  again at least every 20 seconds.
- **Search in the shell history** reads every command of the project on SQLite. With 1 million commands it
  takes 0.4 to 1 s, twice that with 2 million, and longest for a word that is rare. The first search after a
  restart of the machine can take 1.5 s. PostgreSQL has an index for it since v2.9.0: with 1.5 million commands a word
  that is in none takes 16 ms, and one in 15% of them 0.17 s. The index does not help for words of two letters. For people
  who may not see passwords in commands a search takes longer: 2 s on SQLite, and 0.7 s on PostgreSQL before v2.9.0.
  PostgreSQL is the better choice from about 2 million commands on.
- **Search for a value in the environment that no host has** takes about 1 s with 1,000 hosts, and longer for
  people who may not see the values.
- **Alerts after a large outage**: when all 1,000 hosts came back with something new
  on each, the last of 5,334 alerts came after 138 s on SQLite and 361 s on
  PostgreSQL. None was missing.

## One agent

On a small host, and on a busy one with 2,000 processes, 50 users, 4 GB of logs and
1.2 million failed logins a day:

| | Small | Busy |
|---|---|---|
| CPU, average of a day | 0.09% of a core | 0.96% of a core |
| Traffic in a day | 1.8 MB | 178 MB |
| Memory, normally | 32 MB | 33 MB |
| Memory, highest | 91 MB | 99 MB |
| First connection, with its plugins | 9.3 MB, 4.6 s | 23 MB, 94 s |
| Later connections | 0.07 MB, 3.7 s | 8.3 MB, 63 s |

The first connection was measured before v2.9.0. Since then the server sends the plugins compressed,
which is about a third of their traffic.

While it collects something, the agent uses about one core. On the busy host the logins take
36 s each hour, and the shell history 18 s each day.

**Failed logins cost the most.** Up to about 40,000 a day, the agent stays below 10 MB
of traffic a day, and up to 400,000 below 0.5% of a core. With more, close SSH to the internet or
block the addresses that try.

## The web UI

On a slow line (1.4 Mbit/s) and a slow computer, measured with v2.8.0:

| Until usable | First visit | Again |
|---|---|---|
| Log in | 3.9 s | 1.1 s |
| Overview | 4.5 s | 2.0 s |
| Host list | 5.9 s | 2.4 s |
| One host | 6.5 s | 2.5 s |
| Files of a host | 8.0 s | 3.4 s |
| Alerts | 5.7 s | 2.3 s |

The first terminal opens in 1.8 to 1.9 s there. With 1,000 hosts in the table, a click is shown after
0.2 to 0.4 s, and a search of 8 keys takes about 0.9 s. The slowest single input was answered in 0.2 s.

v2.9.0 was measured against v2.8.0 in the same way, and no page was slower. The topology of 5,000 hosts opens with a
longest pause of 0.24 to 0.28 s, in v2.8.0 of 0.69 to 0.74 s.
