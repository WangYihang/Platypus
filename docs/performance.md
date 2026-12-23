# Performance

What a server needs for 100 and 1,000 hosts, on SQLite and on PostgreSQL,
and what one agent costs. The targets and the method are in
[the design](design/performance.md).

The numbers show commit `5fab3597` of 2026-12-22, one run each. Two targets
are missed:

- **The database after a year** is 27 to 63% larger than it should be, on
  both databases, since the server also keeps how busy each host is.
- **Search with 1,000 hosts on SQLite**: 5 of 100 searches take 2.4 s or
  longer, and should take at most 2 s.

5,000 hosts are not measured. The numbers of the agent are older (commit
`2022dbb`), and #562 works on them.

## Measure it yourself

```sh
scripts/task perf -- sqlite 1000     # or postgres 1000, or agent
scripts/task perf -- -compare build/perf/results/<run>/result.json sqlite 1000
scripts/task perf -- -hang 20 sqlite 1000   # 20 of them answer nothing
scripts/task perf -- -sooner 100 sqlite 200 # 100 have a suspicious login at once
scripts/task perf -- -more sqlite 1000      # large exports, every alert rule at once
```

Linux only; PostgreSQL and the agent need Docker. The first run for a size
makes the data: 2 minutes for 100 hosts, more than an hour for 1,000, which
also takes 13 GB (SQLite) and 16 GB (PostgreSQL), and as much again while
it runs. After
that a run takes 5 to 15 minutes. It prints a table like those below and
keeps it with the JSON, the server's log and the CPU and memory profiles in
`build/perf/results`.

## The machine

A virtual machine with 4 cores (Intel Xeon, 2.10 GHz), 16 GB of memory and
a slow disk. Server, database, all simulated agents and the people at work
share it, so:

- The agents took up to 0.4 cores in the restart, and PostgreSQL its share,
  that a server of its own would have for itself.
- The times have no network in them. Add your own.
- PostgreSQL 17 ran with its default settings.

## Results

A year of data. "Over" marks what misses its target.

| | Target 100 / 1,000 | SQLite 100 | PostgreSQL 100 | SQLite 1,000 | PostgreSQL 1,000 |
|---|---|---|---|---|---|
| People at once | | 3 | 3 | 10 | 10 |
| **Restart, all agents return at once** | | | | | |
| All hosts online | 60 s | 1.9 s | 1.9 s | 2.6 s | 3.9 s |
| Everything collected and stored | | 5 s | 17 s | 65 s | 222 s |
| Collections that failed | | 0 | 0 | 0 | 0 |
| Host list meanwhile, median / p95 | | 14 / 17 ms | 24 / 35 ms | 27 / 62 ms | 25 / 47 ms |
| Server memory, highest | 256 MB / 1 GB | 187 MB | 153 MB | 376 MB | 333 MB |
| Server CPU time | | 9 s | 8 s | 119 s | 98 s |
| **Nobody works** | | | | | |
| Server CPU, cores | 0.05 / 0.25 | 0.02 | 0.01 | 0.07 | 0.04 |
| Traffic of one host in a day | | 1.7 MB | 1.7 MB | 1.7 MB | 1.7 MB |
| **People work** | | | | | |
| Server CPU, cores | | 0.04 | 0.02 | 0.54 | 0.19 |
| Server memory, highest | 256 MB / 1 GB | 182 MB | 161 MB | 411 MB | 352 MB |
| Pages, median / p95 | 50 / 150 ms, 100 / 300 ms | 3 / 13 ms | 6 / 18 ms | 5 / 160 ms | 6 / 41 ms |
| Search, median / p95 | 0.3 / 1 s, 1 / 2 s | 0.08 / 0.16 s | 0.05 / 0.13 s | 0.05 / 2.4 s, over | 0.06 / 1.1 s |
| Live request to a host, p95 | 50 ms | 5 ms | 10 ms | 25 ms | 28 ms |
| Terminal, one key, p95 | 30 ms | 1 ms | 1 ms | 1 ms | 1 ms |
| The same during bulk commands | 30 ms | 2 ms | 2 ms | 4 ms | 3 ms |
| One command on every host, median | | 0.06 s | 0.16 s | 2.0 s | 1.8 s |
| **Database after a year** | 1 / 10 GB | 1.29 GB, over | 1.63 GB, over | 12.7 GB, over | 16.1 GB, over |

Once an hour the server counts all inventory rows. That was not in the
minute without work above. In a run where it was, the SQLite server with
1,000 hosts used 0.23 cores in that minute. With only 3 people, p95 at 100
hosts rests on few requests.

The PostgreSQL size is somewhat too low: the test data gets its indexes
built at once, and those are smaller than indexes that grew row by row.

### Large recordings and exports

With 1,000 hosts, somebody reads a recording of 1 GB or makes the largest
export of each kind, first one person, then five at once. The highest memory
of the server, target 1 GB:

| | Size | SQLite: memory, longest | PostgreSQL: memory, longest |
|---|---|---|---|
| Recording, played or downloaded | 1.07 GB | 358 MB, 4 s | 334 MB, 4 s |
| Environment, 10,000 rows | 2.5 MB | 446 MB, 0.4 s | 462 MB, 0.5 s |
| Shell history, 10,000 rows | 3.6 MB | 493 MB, 1.5 s | 484 MB, 0.4 s |
| Login events, 10,000 rows | 3.4 MB | 474 MB, 1.2 s | 467 MB, 1.4 s |
| Activity log, all | 0.5 GB | 486 MB, 31 s | 488 MB, 32 s |

The size of a recording or of the activity log makes no difference, because
the server passes them on piece by piece. In a trial with 100 hosts on SQLite
the server reached 277 MB (login events) and 294 MB (activity log), more than
the 256 MB it should need.

### Something new on every host at once

Every alert rule is on. All 1,000 hosts return after an outage, each with a
new SSH key, three new autostart entries, a login after 12 failed ones, and
every third with a new container:

| | SQLite | PostgreSQL |
|---|---|---|
| Everything collected and stored | 87 s | 298 s |
| Last of the 5,334 alerts | 138 s | 361 s |
| Server CPU time | 241 s | 201 s |
| Server memory, highest | 437 MB | 410 MB |

No alert was missing. The rules look at one host after the other, so the last
alert comes about a minute after the last collection. The rule for high usage
was on but had nothing to report.

### Growth of the database

For an average host in a year, with indexes:

| | SQLite | PostgreSQL |
|---|---|---|
| Login events | 7.1 MB | 8.1 MB |
| Usage, a row for each hour | 1.4 MB | 2.4 MB |
| Activity log | 1.2 MB | 1.1 MB |
| Reports, bulk commands, recordings, alerts, transfers | 0.1 MB | 0.1 MB |

At 100 hosts the daily bulk command reaches every host and adds 0.2 MB. What
a host has only once, such as its shell history, adds 1.2 to 1.5 MB and does
not grow with time. Usage by the minute is kept for 7 days and then takes
1.6 MB (SQLite) or 2.8 MB (PostgreSQL).

Login events are kept for ever unless you set a limit, and they are half of
the database or more. One takes about 1 kB. The test data gives a host
10 events a day, about 4 MB a year, and one host in 100 is open to the
internet with 1,000 events a day, about 360 MB a year. (Both are calculated
from the size of the table and its rows.) If many of your hosts are open to
the internet, set
`inventory.auth_events_retention_days`: see
[host inventory](host-inventory.md).

### Known limits

- **The first seconds after a restart.** Signing in takes about 2 s while
  1,000 agents connect.
- **A server that starts slowly**, because it migrates a large database for
  example. Agents try again at least every 20 seconds. After a start of 30 s
  all 1,000 hosts were online 49.5 s after its beginning. Agents from before
  this change wait up to a minute.
- **Search in the shell history** reads every command of the project. With
  1.5 million commands it takes 1.5 to 1.9 s alone on SQLite, 0.4 s on PostgreSQL,
  and longer as they grow. An index for it would take 78 MB (SQLite) or
  112 MB (PostgreSQL), and does not help much with common words, so there
  is none.
- **Search for a value in the environment that no host has** reads the
  environment of every host: 0.7 s with 1,000 hosts on SQLite, 1.2 s on
  PostgreSQL. It takes longer for people who may not see the values.
- **The size of the database.** Limit how long login events are kept, see
  above. An SQLite file does not get smaller by itself:
  [database](database.md#the-size-of-an-sqlite-file).

### SQLite or PostgreSQL

SQLite needs less space, and has everything collected and every alert sent
sooner after a restart. PostgreSQL needs less CPU, is faster when people
search in 1,000 hosts, and is needed for several server replicas. More than 1,000
hosts are not measured.

### One agent

The released agent in a container with few processes and logs. A real host
costs more, above all when the server collects from it.

| | Target | Measured |
|---|---|---|
| CPU, average of a day | 0.5% of a core | 0.07% |
| Traffic in a day | 10 MB | 2.0 MB |
| Memory, nobody works | | 32 MB |
| Memory, highest | 100 MB | 83 MB |
| First connect, with its plugins | | 6.9 s of CPU, 7.1 MB, 6.6 s |
| Later connect, everything collected | | 2.5 s of CPU, 0.07 MB, 2.7 s |
| A page, first time in 5 minutes | | 0.1 s longer, config audit 0.6 s |

Measured again after the agent learned to unload plugins that nobody uses
([how](design/agent-memory.md)); before, it needed 100 MB and 168 MB.

## The largest costs

For the server and the database, what #561 changed. Before and after are
single runs with 1,000 hosts.

| | Before | After |
|---|---|---|
| Connections to the database had no limit; now 30. PostgreSQL: all hosts online | 142 s | 16 s |
| The same with SQLite: memory after a restart | 886 MB | 348 MB |
| Everything was collected at once after a restart; now 8 at a time. Stored, SQLite / PostgreSQL | 54 / 68% | 100% |
| SQLite's log (WAL) with 1,000 new hosts; now writes wait in line | 7.7 GB | 25 MB |
| Shell history was written again on every connect; now only what changed. Written for one host, SQLite | 16.2 MB | 2.0 MB |
| All hosts reported at the same moment every 20 s; now spread. Host list during a restart, p95, SQLite | 1.8 s | 0.1 s |

What costs most now:

1. **Search in the shell history**: half of the server's CPU while people
   work, on SQLite.
2. **Search in the environment**: 38% of it on PostgreSQL. Every snapshot
   is read and unpacked.
3. **PostgreSQL runs one write transaction at a time.** Each takes the same
   lock (`internal/storage/pgdriver.go`). That is the likely reason why it
   takes longer than SQLite to store what is collected after a restart; it
   is not measured by itself.
4. **A metric counts all inventory rows once an hour**, on SQLite over some
   seconds.

For the agent (#562): its highest memory was 168 MB. *Fixed*: 83 MB.
