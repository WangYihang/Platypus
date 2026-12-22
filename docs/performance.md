# Performance

What a server needs for 100 and 1,000 hosts, on SQLite and on PostgreSQL,
and what one agent costs. The targets and the method are in
[the design](design/performance.md).

**These numbers are preliminary.** They show commit `2022dbb` of
2026-12-22. 5,000 hosts are not measured yet, and work on what they show
has begun (#561, #562).

## Measure it yourself

```sh
scripts/task perf -- sqlite 1000     # or postgres 1000, agent, or agent-busy
scripts/task perf -- -compare build/perf/results/<run>/result.json sqlite 1000
scripts/task perf -- -hang 20 sqlite 1000   # 20 of them answer nothing
scripts/task perf -- -sooner 100 sqlite 200 # 100 have a suspicious login at once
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
- PostgreSQL 17 ran with its default settings, but 300 connections in place
  of 100.

## Results

A year of data. "Over" marks what misses its target.

| | Target 100 / 1,000 | SQLite 100 | PostgreSQL 100 | SQLite 1,000 | PostgreSQL 1,000 |
|---|---|---|---|---|---|
| People at once | | 3 | 3 | 10 | 10 |
| **Restart, all agents return at once** | | | | | |
| All hosts online | 60 s | 1.8 s | 2.1 s | 4.6 s | 118 s, over |
| Collections that failed | | 12 | 0 | 2,830 | 980 |
| Hosts not asked for everything in 10 minutes | | 0 | 0 | 0 | 359 |
| Server memory, highest | 256 MB / 1 GB | 192 MB | 203 MB | 1,473 MB, over | 397 MB |
| Server CPU time | | 17 s | 8 s | 134 s | 96 s |
| **Nobody works** | | | | | |
| Server CPU, cores | 0.05 / 0.25 | 0.02 | 0.01 | 0.31, over | 0.07 |
| Traffic of one host in a day | | 1.1 MB | 1.1 MB | 1.1 MB | 1.7 MB |
| **People work** | | | | | |
| Server CPU, cores | | 0.06 | 0.03 | 1.29 | 0.45 |
| Pages, median / p95 | 50 / 150 ms, 100 / 300 ms | 7 / 27 ms | 8 / 22 ms | 13 / 265 ms | 11 / 73 ms |
| Search, median / p95 | 0.3 / 1 s, 1 / 2 s | 0.2 / 0.6 s | 0.1 / 0.4 s | 0.1 / 25 s, over | 0.1 / 4.3 s, over |
| Live request to a host, p95 | 50 ms | 11 ms | 16 ms | 46 ms | 32 ms |
| Terminal, one key, p95 | 30 ms | 2 ms | 1 ms | 5 ms | 3 ms |
| The same during bulk commands | 30 ms | 22 ms | 3 ms | 14 ms | 5 ms |
| One command on every host, median | | 0.2 s | 0.5 s | 4.0 s | 8.6 s |
| **Database after a year** | 1 / 10 GB | 0.99 GB | 1.10 GB, over | 9.7 GB | 10.7 GB, over |

A restart at 1,000 hosts asks for 6,000 collections, six from each host. The
server CPU while nobody works includes a count of all inventory rows, which
runs a minute after the start and then once an hour. With only 3 people, p95
at 100 hosts rests on few requests.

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

### SQLite or PostgreSQL

From these runs:

- **Up to about 100 hosts** SQLite meets every target. After a restart 12 of
  600 collections failed. The server repeats a failed collection after 5
  minutes, then less and less often.
- **1,000 hosts** are too many for SQLite today, because most collections
  fail when all agents return at once. PostgreSQL loses fewer, but does not
  meet the targets either.
- Sizes in between are not measured.

This advice will change with #561.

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
| Network security | daily | 2.6 s | 0 | 1.5 s |
| Each of the other eight | daily, SSH hourly | under 1 s | under 0.01 MB | 0.1 to 0.5 s |

Only the failed logins miss the targets: they are 0.8% of a core and 168 MB
a day. A collection reads up to 50,000 events of a log and goes on in the
next hour, so more failed logins do not cost more. The config audit, which
only runs when somebody asks for it, takes 52 s on this host.

[What was done](design/agent-memory.md) about memory. Numbers before
December 2026 (83 MB) were measured without several collectors.

## The largest costs

For the server and the database (#561). The first three are fixed since the
runs above; the tables still show the numbers from before.

1. **PostgreSQL connections have no limit.** With 1,000 agents returning,
   the server opened more than the 300 that PostgreSQL allowed. The rest was
   refused ("too many clients already"): 2,065 handshakes failed, and so
   did collections. *Fixed*: a server opens at most 30. With PostgreSQL's
   own limit of 100, all hosts were online after 16 s instead of 142 s.
2. **Everything is collected at once after a restart.** The server asks all
   hosts at the same time. On SQLite, 4,135 writes gave up because the
   database was busy. A failed collection is repeated after 5 minutes, but
   only if the failure itself could be stored. Else, and for hosts that were
   never asked, it waits for its usual turn, an hour or a day. *Fixed*: 8 at
   a time. Of all collections after a restart, 100% were stored on
   PostgreSQL in 190 s (67.5% before), and all but one of 6,000 on SQLite in
   127 s (53.6% before). Hosts that are connected but answer nothing do not
   slow this down: with 200 such hosts, the other 800 took 135 s on SQLite.
3. **SQLite's log (WAL) grows without a limit while many hosts write.** With
   1,000 new hosts, 8 at a time and nothing else on the disk, it reached
   7.7 GB in 5 minutes, beside a database of 1.9 GB. The file stays that
   large until the server stops. No long read holds it back: each checkpoint
   copies almost everything, but new writes arrive before it ends, so the
   log never starts from its beginning again. *Fixed*: the server's writes
   wait in line, so a checkpoint can finish between two of them. The same
   run now needs 25 MB, and no write gives up.
4. **PostgreSQL runs one write transaction at a time.** Each takes the same
   lock (`internal/storage/pgdriver.go`). While 10 people worked, 3,474
   transactions waited 107 ms for it on average.
5. **Search in the shell history reads every command of the project.** It is
   64% of the server's CPU while people work (SQLite, 1,000 hosts). Alone, a
   search without a match takes 4.7 s on SQLite and 1.0 s on PostgreSQL.
   Values of the environment are the next: 2.4 and 3.8 s, because every
   snapshot is unpacked.
6. **The unchanged shell history is written again on every connect.** At 100
   hosts on SQLite that is 47% of the server's CPU after a restart.
7. **A metric counts all inventory rows once an hour.** That is 84% of the
   CPU in the quiet minute (SQLite, 1,000 hosts), over 11 s.

For the agent (#562): its highest memory was 168 MB, 200 MB on a busy host.
*Fixed*: 91 and 99 MB. Running plugins is the largest cost left: two thirds
of their CPU is a check for the time limit in every turn of every loop.
