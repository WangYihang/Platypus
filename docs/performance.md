# Performance

What a server needs for 100 and 1,000 hosts, on SQLite and on PostgreSQL,
and what one agent costs. The targets and the method are in
[the design](design/performance.md).

The numbers show commit `d8c70c1d` of 2026-12-22, one run each. Every target
for 100 and 1,000 hosts is met except one: a PostgreSQL database is 7 to 10%
larger after a year than it should be. 5,000 hosts are not measured. The
numbers of the agent are older (commit `2022dbb`), and #562 works on them.

## Measure it yourself

```sh
scripts/task perf -- sqlite 1000     # or postgres 1000, agent, or agent-busy
scripts/task perf -- -compare build/perf/results/<run>/result.json sqlite 1000
scripts/task perf -- -hang 20 sqlite 1000   # 20 of them answer nothing
scripts/task perf -- -sooner 100 sqlite 200 # 100 have a suspicious login at once
```

The web UI has a measurement of its own, 15 minutes:

```sh
scripts/task perf:web                # tables, and JSON in build/perf/web
```

Linux only; PostgreSQL and the agent need Docker. The first run for a size
makes the data: 2 minutes for 100 hosts, more than an hour for 1,000, which
also takes 10 GB for each database and as much again while it runs. After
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
| All hosts online | 60 s | 1.7 s | 3.7 s | 2.6 s | 2.2 s |
| Everything collected and stored | | 5 s | 13 s | 56 s | 206 s |
| Collections that failed | | 0 | 0 | 0 | 0 |
| Host list meanwhile, median / p95 | | 12 / 13 ms | 17 / 28 ms | 21 / 39 ms | 21 / 35 ms |
| Server memory, highest | 256 MB / 1 GB | 182 MB | 149 MB | 352 MB | 325 MB |
| Server CPU time | | 9 s | 7 s | 100 s | 84 s |
| **Nobody works** | | | | | |
| Server CPU, cores | 0.05 / 0.25 | 0.01 | 0.01 | 0.23 | 0.04 |
| Traffic of one host in a day | | 1.1 MB | 1.1 MB | 1.1 MB | 1.1 MB |
| **People work** | | | | | |
| Server CPU, cores | | 0.04 | 0.02 | 0.46 | 0.20 |
| Server memory, highest | 256 MB / 1 GB | 178 MB | 156 MB | 349 MB | 342 MB |
| Pages, median / p95 | 50 / 150 ms, 100 / 300 ms | 3 / 13 ms | 6 / 17 ms | 5 / 140 ms | 6 / 44 ms |
| Search, median / p95 | 0.3 / 1 s, 1 / 2 s | 0.08 / 0.15 s | 0.06 / 0.12 s | 0.03 / 1.8 s | 0.06 / 1.3 s |
| Live request to a host, p95 | 50 ms | 4 ms | 10 ms | 14 ms | 33 ms |
| Terminal, one key, p95 | 30 ms | 1 ms | 1 ms | 1 ms | 1 ms |
| The same during bulk commands | 30 ms | 1 ms | 5 ms | 3 ms | 3 ms |
| One command on every host, median | | 0.06 s | 0.14 s | 1.6 s | 2.1 s |
| **Database after a year** | 1 / 10 GB | 0.99 GB | 1.10 GB, over | 9.7 GB | 10.7 GB, over |

The SQLite server at 1,000 hosts is close to its target for CPU while nobody
works: 0.23 of 0.25 cores. Two fifths of that is a count of all inventory
rows, which runs a minute after the start and then once an hour. With only 3
people, p95 at 100 hosts rests on few requests.

The PostgreSQL size is somewhat too low: the test data gets its indexes
built at once, and those are smaller than indexes that grew row by row. For
100 hosts we saw 1.3 GB with grown indexes.

### Growth of the database

For an average host in a year, with indexes:

| | SQLite | PostgreSQL |
|---|---|---|
| Login events | 7.1 MB | 8.1 MB |
| Activity log | 1.1 MB | 1.1 MB |
| Reports, bulk commands, recordings, alerts, transfers | 0.1 MB | 0.1 MB |

At 100 hosts the daily bulk command reaches every host and adds 0.2 MB. What
a host has only once, such as its shell history, adds 1.2 to 1.5 MB and does
not grow with time.

Login events are kept for ever unless you set a limit, and they are three
quarters of the database. One takes about 1 kB. The test data gives a host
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
  1.5 million commands it takes 1.4 s alone on SQLite, 0.4 s on PostgreSQL,
  and longer as they grow. An index for it would take 78 MB (SQLite) or
  112 MB (PostgreSQL), and does not help much with common words, so there
  is none.
- **Search for a value in the environment that no host has** reads the
  environment of every host: 0.7 s with 1,000 hosts on SQLite, 1.2 s on
  PostgreSQL. It takes longer for people who may not see the values.
- **The size of a PostgreSQL database.** Limit how long login events are
  kept, see above.

### SQLite or PostgreSQL

SQLite meets every target with up to 1,000 hosts, and has everything
collected sooner after a restart. PostgreSQL needs less CPU, is faster when
people search, and is needed for several server replicas. More than 1,000
hosts are not measured.

### One agent

The agent in a container with few processes and logs, and on a busy host:
2,000 processes, 50 users with 10,000 commands each in their history,
200,000 files in one home, 4 GB of logs and 1.2 million failed logins a day.

| | Target | Small | Busy |
|---|---|---|---|
| CPU, average of a day | 0.5% of a core | 0.09% | **0.96%** |
| Traffic in a day | 10 MB | 1.8 MB | **178 MB** |
| Memory, nobody works | | 32 MB | 33 MB |
| Memory, highest | 100 MB | 87 to 91 MB | 99 MB |
| First connect, with its plugins | | 5.3 s of CPU, 9.3 MB, 4.6 s | 86 s, 23 MB, 94 s |
| Later connect, everything collected | | 4.0 s of CPU, 0.07 MB, 3.7 s | 60 s, 8.3 MB, 63 s |
| A page, first time in 5 minutes | | 0.1 s longer, config audit 0.6 s | the same |

What the collections cost on the busy host, each alone. While one runs, the
agent uses about one core:

| | How often | CPU | Traffic | Took |
|---|---|---|---|---|
| Logins | hourly | 29 s | 7.0 MB | 36 s |
| Shell history | daily | 19 s | 0.8 MB | 18 s |
| Environment | daily | 7.6 s | 0.5 MB | 5.7 s |
| Network security | hourly, was daily | 2.6 s | 0 | 1.5 s |
| Each of the other eight | daily, SSH hourly | under 1 s | under 0.01 MB | 0.1 to 0.5 s |

Network security became hourly after these measurements. At 2.6 s that adds
0.07% of a core to the busy host's average of a day; since then a collection
follows fewer open files (#453).

Only the failed logins miss the targets. With one line in `auth.log` and one
record in `btmp` for each, an agent on an otherwise small host meets them up
to about this many failed logins a day:

| | Target | Failed logins a day |
|---|---|---|
| Traffic | 10 MB | 40,000 |
| CPU | 0.5% of a core | 400,000 |

That is calculated from one hour's collection at rates from 500 to 550,000 a
day. 100,000 a day cost 2.7 to 3.4 s of CPU and 0.8 MB in each. With 1.2
million, an hour that has only new events takes 44 s of CPU and 9 MB, more
than in the table above, where most were read before: that would be 1.3% of
a core and 220 MB a day. A collection reads up to 50,000 events of a log, as
many again for each gap, and goes on in the next hour, so the traffic does
not grow further. The CPU time does, to 62 s with 5 million a day, because
the rest of sshd's log is searched for successful logins and sudo. The config audit, which
only runs when somebody asks for it, takes 52 s on this host.

[What was done](design/agent-memory.md) about memory. Numbers before
December 2026 (83 MB) were measured without several collectors.

### The web UI

On a slow line (1.4 Mbit/s, 0.56 s for an answer) and with a processor four
times slower than the machine above, before and after #562. Targets: 5 s for
a first visit, 3 s after that.

| Until usable | First visit | | Again | | Code sent | |
|---|---|---|---|---|---|---|
| | before | now | before | now | before | now |
| Log in | 10.3 s | 4.4 s | 1.4 s | 1.3 s | 1,441 kB | 320 kB |
| Overview | 11.1 s | 4.4 s | 2.1 s | 2.0 s | 1,532 kB | 289 kB |
| Host list | 14.3 s | 5.5 s, over | 3.2 s | 2.6 s | 1,785 kB | 397 kB |
| One host | 17.5 s | 6.2 s, over | 2.7 s | 2.4 s | 2,501 kB | 515 kB |
| Files of a host | 18.0 s | 7.3 s, over | 3.0 s | 3.5 s, over | 2,501 kB | 515 kB |
| Alerts | 12.1 s | 5.2 s, over | 2.5 s | 2.4 s | 1,612 kB | 326 kB |

"Now" is the middle one of three runs, which differ by up to 0.8 s.

Opening the first terminal takes 2.3 s there, and a text file of 300 kB
4.3 s. The browser does not slow down the terminal's own connection, so what
the line adds to each key is not in these numbers.

With 1,000 hosts and the slow processor, without a line. Three runs, except
the last four rows, which are one:

| | Target | Before | Now |
|---|---|---|---|
| Tick a host, all 1,000 shown | 0.2 s | 1.9 s | 0.09 to 0.17 s |
| A key in the search box, all 1,000 shown | 0.2 s | 2.5 s | 0.17 to 0.26 s, over |
| Longest pause while the search result replaces them | 1 s | 1.4 to 1.9 s | 0.2 s |
| Topology of 1,000 hosts, until it shows | | froze for minutes | 1.4 to 2.2 s |
| Its longest pause | 1 s | | 0.8 to 1.6 s, over |
| 1,000 hosts back within a minute: work of the host list | | 10 s | 4.8 s |
| The same with all 1,000 shown | | 51 s | 7 s |
| Its longest pause | 1 s | 2.9 s | 0.1 s |
| Memory an hour of events adds | 10 MB | 4.3 MB | 2.3 MB |

A table draws only the rows in view, so its length costs little. What is
left of a first visit is the line: the code, and the requests that wait for
one another.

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

For the agent (#562): its highest memory was 168 MB, 200 MB on a busy host.
*Fixed*: 91 and 99 MB. Running plugins is the largest cost left: two thirds
of their CPU is a check for the time limit in every turn of every loop.
