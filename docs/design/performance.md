# Performance: targets and how they are measured (#560)

**Status: built.** What a user needs to know is in [performance](../performance.md);
all numbers are [below](#results).
Part of #559. #561 (server, database) and #562 (web
UI, agent, plugins) fix what the measurements show.

## Targets

For a server and database on one machine of 4 cores and 8 GB, with a year
of data, and as many people working at once as the first line says.

| | 100 hosts | 1,000 hosts | 5,000 hosts | Why |
|---|---|---|---|---|
| People at once | 3 | 10 | 25 | one for about 100 hosts, fewer in large fleets |
| Pages (overview, host list, one host, activity, alerts), each request: median / p95 | 50 / 150 ms | 100 / 300 ms | 100 / 300 ms | up to 0.1 s feels immediate; a page makes several requests and needs time to draw |
| Search over all hosts (history, environment, logins): median / p95 | 0.3 / 1 s | 1 / 2 s | 1 / 3 s | people keep their train of thought up to about 1 s |
| Live request to a host (process list): added by the server, p95 | 50 ms | 50 ms | 100 ms | the host's own time and the line come on top |
| Terminal: echo of a key, p95 | 30 ms | 30 ms | 50 ms | with 50 ms of line it stays under the 0.1 s one notices |
| All hosts online again after a restart | 60 s | 60 s | 120 s | the web UI shows a host as offline after 60 s |
| Server memory, highest | 256 MB | 1 GB | 2 GB | what the Helm chart requests, and its limit |
| Server CPU, nobody working (cores) | 0.05 | 0.25 | 1 | leaves three of four cores for people and peaks |
| Database after a year | 1 GB | 10 GB | 50 GB | 10 MB a host: a small volume, a backup within the hour |

An agent, whatever the fleet: at most 0.5% of one core on average while
nobody uses the host, 100 MB of memory, and 10 MB of traffic a day (at
5,000 hosts about 5 Mbit/s at the server).

The web UI, on a slow line ("Fast 3G": 1.4 Mbit/s, 0.56 s for an answer)
and with a processor four times slower than the measuring machine (#562):

| | Target | Why |
|---|---|---|
| A page usable, first visit | 5 s | the code comes over the line once, then from the cache |
| A page usable, again | 3 s | |
| Answer to a click or key, 1,000 hosts in the table | 200 ms | above that it feels late |
| The page answers nothing for, with 1,000 hosts | 1 s at most | |
| Memory an hour of events adds | 10 MB | a tab stays open for days |

The build of the web UI fails when the first load or a page grows past its
limit in `desktop/frontend/vite/sizeLimits.json`. A page is counted on top of
the first load, so code that moves from there to a page saves nothing for who
opens that page: look at both. What only an action needs (an open terminal, a
question, a large view of a host) is loaded by it, with its texts.

## The measurement

`scripts/task perf -- sqlite 1000` starts the server binary as a user
would, and drives it from another process, `scripts/loadtest`, which no
release builds.

1. **Prepare**, once per size and database, then kept under `build/perf`:
   simulated agents enrol over the real endpoint, then the generator
   writes the data through `internal/storage`. PostgreSQL gets a copy of
   the SQLite data, made as `platypus-server db migrate-to-postgres` does,
   so both hold the same. A run works on a copy, so each starts from the
   same data; the copy is migrated before the clock starts.
2. **Restart**: the server starts, all agents connect. Time until all are
   online and until what the server collects on connect is over, and how
   much of it was stored.
3. **Quiet**, 60 s, once the server asks the agents for next to nothing:
   CPU, memory and traffic with nobody working.
4. **Work**, 90 s: the people of the table open pages, search, ask hosts
   and type in terminals. Then every request 20 times alone, and bulk
   commands on every host while people type in terminals.
5. With `-more`, in place of 3 and 4: a recording of 1 GB and the largest
   exports are read by one and by five people; then every alert rule is on
   and all hosts return with something new. Time and memory of each.
6. **Report**: a table and JSON; `-compare old.json` shows the change.
   CPU and heap profiles are kept beside it, and PostgreSQL's most
   expensive statements.

`scripts/task perf:web` measures the web UI that the server embeds, in
Chromium (`e2e/perf`): the real server with one host over the slow line,
and made-up answers for 1,000 hosts, which come without a line.

**Simulated:** `internal/agent` (enrolment, reconnect with its delays,
`ServeLink`) and `internal/link` as they are, with made-up answers in
place of the plugin runtime: system info, every inventory collector,
process list, commands, terminal. The agent's own numbers come from a run
of their own, `scripts/task perf -- agent`: the real agent, in a container,
with a small server. `-- agent-busy` does the same on a host with 2,000
processes, 50 users, 200,000 files in one home and 4 GB of logs, and
collects every kind alone. It needs root and 6 GB of disk.

**Data:** a host has 120 processes in its snapshot, 1,500 commands in its
history and 10 login events a day; one in 100 is open to the internet and
gets 500 failed logins a day, which two logs record. People add activity, recordings, alerts,
bulk tasks and reports per host and day. The usage of a host (#553) has a row
for each hour of the year and for each minute of the last 7 days, and the
simulated agents send it once a minute as real ones do. 5,000 hosts get the login events
of 73 days, as many rows as 1,000 hosts in a year; the size after a year is
then calculated from the bytes per row, and the report says so.

**Left out:** the browser and the plugins' own cost (#562), a slow network,
the first push of plugins to a new host, file transfers, several server
replicas, and Windows and macOS hosts.

## Measure it yourself

```sh
scripts/task perf -- sqlite 1000     # or postgres 1000, agent, or agent-busy
scripts/task perf -- -compare build/perf/results/<run>/result.json sqlite 1000
scripts/task perf -- -hang 20 sqlite 1000   # 20 of them answer nothing
scripts/task perf -- -sooner 100 sqlite 200 # 100 have a suspicious login at once
scripts/task perf -- -more sqlite 1000      # large exports, every alert rule at once
```

The web UI has a measurement of its own, 15 minutes:

```sh
scripts/task perf:web                # tables, and JSON in build/perf/web
```

The bad moments, one after the other, on a new server and without data made before:

```sh
scripts/task perf -- -storms all -spread 5m -patience 60m -quiet 60m postgres 5000
scripts/task test:many-hosts         # 160 hosts, four minutes, fails above 2 s
```

Linux only; PostgreSQL and the agent need Docker. The first run for a size
makes the data: 2 minutes for 100 hosts, more than an hour for 1,000, which
also takes 13 GB (SQLite) and 16 GB (PostgreSQL), and as much again while
it runs. After
that a run takes 5 to 15 minutes. It prints a table like those below and
keeps it with the JSON, the server's log and the CPU and memory profiles in
`build/perf/results`.

## Results

The numbers show commit `5fab3597` of 2026-12-22, one run each. The size of
the database, search with 1,000 hosts on SQLite and the exports with 100
hosts were measured again with `1c7990ec` of 2026-12-23. The server misses
two targets:

- **The database after a year** is 6 to 47% larger than it should be, on
  both databases, since the server also keeps how busy each host is.
- **Search with 1,000 hosts on SQLite**: the slowest 5 of 100 searches take
  2.0 to 2.5 s or longer in three runs, and should take at most 2 s.

[An agent](#one-agent) on a busy host misses two, CPU and traffic, because of
its many failed logins. [The web UI](#the-web-ui) misses four: the first visit
to a host and to its files, the files again, and a key in the search box.

5,000 hosts are measured [apart](#5000-hosts-and-the-bad-moments), without a year of
data. The numbers of the agent are older (commit
`2022dbb`), and #562 works on them.

### The machine

A virtual machine with 4 cores (Intel Xeon, 2.10 GHz), 16 GB of memory and
a slow disk. Server, database, all simulated agents and the people at work
share it, so:

- The agents took up to 0.4 cores in the restart, and PostgreSQL its share,
  that a server of its own would have for itself.
- The times have no network in them. Add your own.
- PostgreSQL 17 ran with its default settings.

### The server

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
| Search, median / p95 | 0.3 / 1 s, 1 / 2 s | 0.08 / 0.16 s | 0.05 / 0.13 s | 0.04 / 2.0 to 2.5 s, over | 0.06 / 1.1 s |
| Live request to a host, p95 | 50 ms | 5 ms | 10 ms | 25 ms | 28 ms |
| Terminal, one key, p95 | 30 ms | 1 ms | 1 ms | 1 ms | 1 ms |
| The same during bulk commands | 30 ms | 2 ms | 2 ms | 4 ms | 3 ms |
| One command on every host, median | | 0.06 s | 0.16 s | 2.0 s | 1.8 s |
| **Database after a year** | 1 / 10 GB | 1.07 GB, over | 1.47 GB, over | 10.6 GB, over | 14.4 GB, over |

The database sizes are measured after migration 000102 (#560), on the same
test data. Before it: 1.29, 1.63, 12.7 and 16.1 GB. Its indexes are new; grown
ones are about a tenth larger.

Search with 1,000 hosts on SQLite, p95 of three runs: 2.06, 1.99 and 2.48 s.
The run before the migration had 2.38 s. So it lies at the target, not safely
below it, and single runs differ by half a second. The slow ones are searches
in the shell history.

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
the server passes them on piece by piece. The rows are from before the exports of
environment, history and logins learned to do the same (#561).

With 100 hosts on SQLite the server stays below its target of 256 MB in every
one of them: at most 209 MB with the login events and 212 MB with the activity
log. Before that change it reached 277 and 294 MB.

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

### 5,000 hosts and the bad moments

A test with many real hosts hung, though none of the measurements above showed anything:
the simulated hosts did not send what triggers it, and only the restart was measured. So the simulated
hosts now send what a real one does (all inventories, with the contents of watched files, metrics, logs, plugins), take as long for
each answer, and come back with the agent's own delays. `scripts/loadtest -storms` puts 5,000 of them through the
bad moments. During each somebody signs in, opens the host list and a terminal, runs a command and sets a
tag once a second. Whatever takes over 2 s has the state of server and database written down.

PostgreSQL 17 on 4 cores (2.80 GHz) that server, database and load share, December 2026, one run each. "Before" is the server
with only the first repairs, turns for hosts that connect and a line for writers; "-" was not measured.

| | Before | Now: result | Now: worst sign-in / command |
|---|---|---|---|
| An hour at rest | - | server 0.75 cores | 1.1 / 0.5 s |
| Command on 500 hosts | 16.6 s | 3.3 s; 4.7 s during the first inventories | 0.5 / 0.4 s |
| Command on 5,000 hosts, 500 at a time | - | 21 s | 0.6 / 0.5 s |
| Restart, all online | 12.6 s | 14.0 s | 4.5 / 3.1 s |
| Kill, all online | - | 13.9 s | 4.2 / 2.9 s |
| 2,000 hosts drop and return | 39 s | 39 s | 1.0 / 1.0 s, before - / 4.7 s |
| Every inventory due again | 840 a minute | 813 a minute | 0.7 / 0.5 s, before 4.3 / 8.3 s |
| Something new on every host, alerts a minute | - | 539 | 0.8 / 0.9 s, before 3.4 / 5.3 s |
| Upgrade of all agents | 286 a minute | 428 a minute | 2.3 / 1.7 s, before 17.9 / 31.6 s |
| Relays turned on | - | | 4.1 / 4.1 s, before 21 / 25 s |

5,000 new hosts within 5 minutes: all online after 304 s, terminal and files on half of them after 0.8 s and on
the slowest after 3.9 s, all plugins after 324 s, all inventories after 47 and 57 minutes in two runs.

What limits it, each found by what waited:

- **The first inventories**: one transaction writes at a time, and shell history and login events fill it. The
  time goes to their indexes: a plain `INSERT ... SELECT` in the database is no faster. A lock for each host in place
  of one for all made people wait longer, see [replicas](multi-replica.md).
- **The first seconds after a start**: some 1,300 agents are in the handshake at once. Here the load generator pays for its half
  of them on the same cores. A server of its own should do better, but that is a guess.
- **The upgrade**: the load generator takes 2 cores and the server 1.1, so the server can do more than the table says.
- **Memory**: up to 2.3 GB, 0.3 GB over the target.

**Queries after a mass disconnect.** The statistics of PostgreSQL then still say that nearly no link has ended. A query that
joined hosts and links compared each with each, 46 s for one host list. The statistics cannot be right at that moment, so a query
about all hosts must be written so that no plan is bad; `waitingSinceQuery` is the example.

**The web UI with 5,000 hosts**, processor four times slower. The list draws only the rows in view, so it is as fast as with 1,000:
with all 5,000 loaded the last page of 100 came after 1.0 to 1.5 s (1,000 hosts: 1.4 s), and a tick after 0.9 s. The overview's
map took 3.5 to 4.3 s. The topology of 5,000 hosts, three runs each on one machine: 4.1 to 4.6 s with a pause of 2.2 to 2.6 s before, 1.9 to
2.9 s with one of 0.7 to 0.9 s now. A later comparison of the releases, on another machine: a pause of 0.69 to 0.74 s with v2.8.0, 0.24 to 0.28 s with v2.9.0. The hosts were sorted by name with `localeCompare`, which with options makes a new collator for each
comparison: 0.25 s for 5,000 names, 0.01 s with one for all (`byName`). This machine was slower than the one [below](#the-web-ui), so
compare only the numbers of one paragraph.

What the server answers for all hosts at once, sent before and after compression, with nobody connected:

| 5,000 hosts, asked again at most every 3 s while hosts change | Before | Now | Time |
|---|---|---|---|
| Topology | 2.4 MB | 0.33 MB | 0.3 s |
| Topology of the last day | 1.2 MB | 0.29 MB | 0.4 s |
| Agents to upgrade, asked for by the host list and the overview | 1.2 MB | 0.24 MB | 0.2 s |

With all hosts online the topology has 5.1 MB before compression. During the first inventories of all hosts the slowest answer
took 1.5 s, and all others less than 0.9 s.

**SQLite**, one run each, all hosts enrolling within a minute:

| | 200 | 500 | 1,000 |
|---|---|---|---|
| At rest: cores, memory | 0.37, 303 MB | 0.43, 377 MB | 0.59, 557 MB |
| At rest: longest sign-in, host list | 0.33 s, 0.03 s | 0.31 s, 0.06 s | 0.31 s, 0.12 s |
| Command on all, at most 500, longest | 0.25 s | 0.79 s | 0.70 s |
| Enrolment: longest command, host list | 0.8 s, 0.3 s | 2.9 s, 1.8 s | 4.2 s, 3.1 s |
| Enrolment: a new host has terminal and files, longest | 2.0 s | 5.6 s | 10.9 s |
| All first inventories | 93 s | 230 s | 494 s |
| Restart: all online, longest sign-in | 3.2 s, 0.4 s | 3.6 s, 0.7 s | 4.6 s, 1.5 s |
| 40% of the hosts return: all online | 24 s | 24 s | 27 s |
| Every inventory is due: all collected | 237 s | 526 s | 1,010 s |

In the enrolment all connections wait behind the one that writes; SQLite has one writer. The advice of 500 hosts is a judgement: a year of
data was measured with 100 and 1,000 hosts only.

Not measured: 10,000 hosts, a year of data with 5,000, and SQLite above 1,000 hosts.

### Growth of the database

For an average host in a year, with indexes:

| | SQLite | PostgreSQL |
|---|---|---|
| Login events | 5.1 MB | 6.4 MB |
| Usage, a row for each hour | 1.4 MB | 2.4 MB |
| Activity log | 1.2 MB | 1.1 MB |
| Reports, bulk commands, recordings, alerts, transfers | 0.1 MB | 0.1 MB |

At 100 hosts the daily bulk command reaches every host and adds 0.2 MB. What
a host has only once, such as its shell history, adds 1.2 to 1.5 MB and does
not grow with time. Usage by the minute is kept for 7 days and then takes
1.6 MB (SQLite) or 2.8 MB (PostgreSQL).

Login events are kept for ever unless you set a limit, and they are about
half of the database. One takes 0.7 to 0.8 kB. The test data gives a host
10 events a day, about 3 MB a year, and one host in 100 is open to the
internet with 1,000 events a day, about 260 MB a year on SQLite. (Both are calculated
from the size of the table and its rows.) If many of your hosts are open to
the internet, set
`inventory.auth_events_retention_days`: see
[host inventory](../host-inventory.md).

### File integrity

[Watched files](../inventory/changes.md#file-integrity) of 1,000 hosts, 200 each,
scanned every hour for a simulated week without a change and one with 3
changes a day on each host. Measured apart from the results above, without
the network, real agents or the alert rules. 170 of the 200 files are the same on all hosts;
a file has about 2 kB.

| | SQLite | PostgreSQL |
|---|---|---|
| First scan of all hosts | 30 s | 64 s |
| Hourly scan of all hosts, 4 at once | 7 to 8 s | 10 to 15 s |
| One of these scans, median / p99 | 29 / 38 ms | 40 / 59 ms |
| Database after the first scan | 222 MB | 270 MB |
| Growth in a week without a change | none | 0.5 MB |
| Growth in a week with 21,000 changes | 34 MB | 46 MB |
| Written to its log in a week without a change | 3.8 GB | 0.2 GB |

So a host takes about 0.25 MB, and a change of a small file 1.6 to 2.2 kB: 3
changes a day are about 2 MB a host and year.

### Two searches without an index

- **Shell history**: every command of the project is read. PostgreSQL does so with several
  processes. SQLite went from the index to each command in the table; now it reads the table
  from start to end when the project has a third of it or more (#665). The first page of 200,
  median of 7 to 9 searches, all entries in memory unless said otherwise:

  | Records in the database | Word | SQLite before | SQLite now | PostgreSQL |
  | --- | --- | --- | --- | --- |
  | 1 million, one project | in 15% of the commands | 1,474 ms | 438 ms | 247 ms |
  | | in 518 commands | 2,594 ms | 945 ms | 450 ms |
  | | in none | 1,517 ms | 464 ms | 586 ms |
  | the same, nothing in memory | in 15% | 4.5 s | 0.9 s | |
  | | in 518 commands | 6.4 s | 1.4 s | |
  | 1 million, 64% in the project | in 15% | 974 ms | 320 ms | 181 ms |
  | 1 million, 10% in the project | in 15% | 133 ms | 135 ms | 84 ms |
  | 1 million, 1% in the project | in 15% | 8 ms | 10 ms | 8 ms |

  From 10 to 15% on the table is faster to count, but a rare word needs it twice, once to count
  and once for the page. From a third on nothing is slower than before. The part is estimated
  from the rowids, and too low where many entries were deleted: then it stays as it was.
  Since v2.9.0 PostgreSQL has an index of trigrams (migration 000158): see
  [below](#indexes-and-settings-of-postgresql). SQLite has none: 60 MB more for 1 million commands.
  People who may not see passwords in commands still wait 2 s, as the server reads each match to decide.
- **A value in the environment that no host has**: every environment is read,
  0.5 to 0.8 s with 1,000 hosts on SQLite, 1.1 s on PostgreSQL.

### Indexes and settings of PostgreSQL

Measured for v2.9.0 with PostgreSQL 17 on 4 CPUs, with a year of 1,000 hosts; for 5,000
hosts the history (7.5 million commands) and the activity log were multiplied by five.

| | Before | After |
|---|---|---|
| Search in the history through the API, median, 1,000 hosts: a word in no command | 271 ms | 16 ms |
| The same, a word in 15% of the commands | 252 ms | 167 ms |
| Statements of a search for a rare word, page and count, 5,000 hosts | 3.6 s | 3 ms |
| Search for a common word, 5,000 hosts: nearly all is the count | 1.5 s | 0.9 s |
| History until a time, first page | 430 ms | 2.6 ms |
| Activities of one target | 11.4 ms | 1.5 ms |
| Indexes for the target of an activity | 160 MB | 69 MB |
| Reading unused file contents, once an hour, under the write lock | 124–234 ms | 0 |
| Move from SQLite, 1 GB | 68 s | 28 s |

**The indexes of the command history** were 885 MB for 1.5 million commands and are 690 MB, the new one included:

| Index | Size | 100 new commands without it | For |
|---|---|---|---|
| host, file, number, hash (unique) | 456 MB | 0.2 ms less | the upsert, and two servers with one host |
| host, time: number and id left out | 189 → 11 MB | both: 0.3 ms less than before | the page of a host |
| project, time: the same | 136 → 10 MB | | the page of a project, a search until a time |
| trigrams of the text | 108 MB; 373 MB with 5,000 hosts | 1.4 ms less | the search |
| id | 84 MB | 0.2 ms less | the upsert of what is known |
| host, last seen; last seen | 21 MB | nothing | the state of the inventory; the clean-up at night |

Of all 1,000 new hosts the inventories were stored after 389 s before, after 384 s with the short indexes, and after
399 s with the trigrams too (one or two runs). A page sorts the entries of one second itself, 1 to 3 ms, and 5 ms on SQLite for the 25th page. The two short
ones save SQLite 148 MB as well. The unique index is the largest that is left; a smaller one was not tried.

**The 12 indexes of the login events** stay as they are: each serves a query, and what one of
them costs was less than the noise of the measurement (100 inserts take 3.1 to 5.3 ms).

The trigrams are no help for words of two letters. PostgreSQL has to `ANALYZE` the table after the index is made:
until then it takes every word for rare, and the page for a common one took 500 ms, not 2.

Tried and left out:

- **The type `uuid`** for ids of login events: 4.6 GB in place of 6.1, and inserts 10% faster. But every
  comparison with other tables needs a cast then, and SQLite has no such type.
- **BRIN** on the usage by the minute: PostgreSQL did not use it.
- **JIT off**: no difference.
- **SQLite with a larger cache** (16 and 64 MB) or files mapped into memory (1 GB): pages and counts within
  5% of before, the count of a search 10% slower with 64 MB.
- **`PRAGMA optimize`** on SQLite: 83 s for the first time with 1,000 hosts, and no page faster.

Not tried: partitions for login events. Their unique key has no time in it, and a
partitioned table needs it there.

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

[What was done](agent-memory.md) about memory. Numbers before
December 2026 (83 MB) were measured without several collectors.

### The web UI

On a slow line (1.4 Mbit/s, 0.56 s for an answer) and with a processor four
times slower than the machine above, before and after #562. Targets: 5 s for
a first visit, 3 s after that.

| Until usable | First visit | | Again | | Code sent | |
|---|---|---|---|---|---|---|
| | before | now | before | now | before | now |
| Log in | 10.3 s | 3.9 s | 1.4 s | 1.2 s | 1,441 kB | 321 kB |
| Overview | 11.1 s | 4.3 s | 2.1 s | 1.9 s | 1,532 kB | 291 kB |
| Host list | 14.3 s | 4.7 s | 3.2 s | 2.5 s | 1,785 kB | 397 kB |
| One host | 17.5 s | 5.3 s, over | 2.7 s | 2.7 s | 2,501 kB | 515 kB |
| Files of a host | 18.0 s | 6.5 s, over | 3.0 s | 3.5 s, over | 2,501 kB | 515 kB |
| Alerts | 12.1 s | 4.9 s | 2.5 s | 2.3 s | 1,612 kB | 326 kB |

"Now" is the middle one of three runs, which differ by up to 0.6 s.
The fonts are not in it: on a first visit they load after the page, and until
then text is in a system font of the same size.

Opening the first terminal takes 2.4 s there, with v2.9.0 1.8 to 1.9 s, and a text file of 300 kB
4.4 s. The browser does not slow down the terminal's own connection, so what
the line adds to each key is not in these numbers.

With 1,000 hosts and the slow processor, without a line. Three runs, except
the last four rows, which are one:

| | Target | Before | Now |
|---|---|---|---|
| Tick a host, all 1,000 shown | 0.2 s | 1.9 s | 0.09 to 0.17 s |
| A key in the search box, all 1,000 shown | 0.2 s | 2.5 s | 0.17 to 0.26 s, over |
| Longest pause while the search result replaces them | 1 s | 1.4 to 1.9 s | 0.2 s |
| Topology of 1,000 hosts, until it shows | | froze for minutes | 0.7 s |
| Its longest pause | 1 s | | 0.2 s |
| 1,000 hosts back within a minute: work of the host list | | 10 s | 4.8 s |
| The same with all 1,000 shown | | 51 s | 7 s |
| Its longest pause | 1 s | 2.9 s | 0.1 s |
| Memory an hour of events adds | 10 MB | 4.3 MB | 2.3 MB |

The topology draws only the cards that can be read and counts the rest, so 50
hosts take 0.6 s and 5,000 take 1.3 to 1.4 s, with a pause of 0.7 to 0.8 s. It
was measured later than the rest, on another machine: there the version
before, one dot for each host, took 1.2 s for 1,000, a pause of 0.7 s, and
3 s until the dots were arranged.

A table draws only the rows in view, so its length costs little. What is
left of a first visit is the line: the code, and the requests that wait for
one another. A host's files are listed only once the page has its code, as
the browser works out folder, order and search there.

### The largest costs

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
3. **PostgreSQL runs one write transaction at a time.** Writing the reports of different hosts
   side by side was no gain: see [multi-replica](multi-replica.md#the-global-write-lock).
4. **A metric counts all inventory rows once an hour**, on SQLite over some
   seconds. PostgreSQL estimates the large tables.

For the agent (#562): its highest memory was 168 MB, 200 MB on a busy host.
*Fixed*: 91 and 99 MB. Running plugins is the largest cost left: two thirds
of their CPU is a check for the time limit in every turn of every loop.

## Where the plugins' CPU time goes

About two thirds of it is one check. Every plugin call has a time limit, and
for that wazero compiles a look at "was this cancelled?" into **every turn of
every loop**. Without it, the process list took 1.3 s instead of 6.5, and
shell history was 3.3 times as fast, logins 2.7 times.

It stays: machine code that loops cannot be stopped from outside, so without
the check a plugin that hangs would keep a core busy until the agent
restarts. wazero has no setting to check only every so many turns; that needs
a change there, and a fork is not worth keeping. Measured with wazero 1.12.0.

## The host inventory (#480)

Measured with `scripts/task bench:inventory` on a 4-core VM (SQLite on a
file / PostgreSQL 17 in Docker), per call unless it says otherwise:

| Operation | Data | SQLite | PostgreSQL |
|---|---|---|---|
| Store a history page (500 entries) | host with 50 000 | 16 ms | 20 ms |
| One host's history, first / last page of 200 | 50 000 entries | 3.6 / 7.8 ms | 9 / 17 ms |
| Page one host's history to the end over MCP (250 pages) | 50 000 entries | 1.7 s | 3.9 s |
| Fleet history search, first / last page of 200 | 1000 hosts, 100 000 entries | 8 / 15 ms | 15 / 30 ms |
| Fleet history search with a query (`needle`) | same | 42 ms | 106 ms |
| Fleet history export (10 000 rows) | same | 29 ms | 37 ms |
| Store / read a snapshot | 15 MiB | 43 / 16 ms | 37 / 25 ms |
| Store an unchanged snapshot (timestamps only) | 15 MiB | 0.04 ms | 0.3 ms |
| Environment summary, or one page of variables (MCP) | 15 MiB snapshot | 128 / 100 ms | 144 / 110 ms |
| Environment search with no match | 1000 hosts, 30 KB snapshots | 0.36 s | 1.1 s |
| Compare 10 hosts: a page of environment / of processes | 15 MiB snapshot each (131 000 variables) | 2.5 / 1.1 s | 2.1 / 0.9 s |
| Collect a 16 MiB snapshot / 50 000 history entries | fake agent, SQLite | 0.6 s / 1.1 s | — |
| Open an empty database (every migration) | — | 66 ms | 116 ms |
| Inventory migrations over existing data (000053 on) / 000065 alone | 1000 hosts, 200 000 entries | 0.65 / 0.34 s | 0.52 / 0.29 s |

Measured on a 4-core VM with 110 000 login events of one host, 100 000
of them failed logins of a brute-force attack (SQLite in memory /
PostgreSQL 17 in Docker, after autovacuum's `ANALYZE`):

| Operation | SQLite | PostgreSQL |
|---|---|---|
| Store 110 000 events, 1000 a batch | 6.4 s | 6.5 s |
| Host timeline: a page / 100 pages | 0.3 / 48 ms | 1.2 / 117 ms |
| Host timeline by a user nobody tried, or successes only | 62 / 55 ms | 15 / 15 ms |
| Project search: a page, one user, one address, a hidden name | 0.2 to 0.7 ms | 1.2 to 2.2 ms |
| Export of 10 000 events | 58 ms | 91 ms |
| Summary: counts per day + top addresses + top names + last logins | 92 + 92 + 88 + 9 ms | 49 + 36 + 41 + 6 ms |

Within one host the `user`, `remote`, `result` and `source` filters read
the host's events until a page is full, so a value that is rare costs the
whole host. The project search has indexes for user, address and key.
The summary reads every event of the days it covers. Until PostgreSQL has
analysed a table that was just filled, a page of the search takes about 150 ms.

What grows with the data:

- A page of a comparison grows the server's memory by up to 290 MiB for
  the environment of 10 hosts at the snapshot limit, and by 85 MiB for
  their processes, while it is computed. Usual snapshots are far smaller.
  At most 2 are computed at a time per server, so under 600 MiB.
- Every environment view decodes the host's whole snapshot, about five
  times its size in memory (a 15 MiB snapshot: 73 to 86 MB per call),
  and every page of `list_host_env_variables` decodes it again. Paging
  a 4 MiB snapshot to the end at 500 variables a page (64 pages) takes
  about 2 s.
- `search_environment` and `env/search` read each host's snapshot in
  turn, and each page starts again from the first host: paging 1000 hosts to the end
  (50 pages) takes 9 s on SQLite and 31 s on PostgreSQL. Narrow it with
  `host_ids`, `name` or `source`.
- History pages count every matching row for `total`, and a page at
  offset N reads the N rows before it, so paging to the end grows with
  the square of the history's length; a query (`q`) reads every row of
  the host or project.
- On PostgreSQL, a table loaded in bulk is planned badly until
  autovacuum has analysed it: right after a host's first 50 000-entry
  collection a history page can take about 80 ms instead of 9.


How it is stored: one environment snapshot per host, gzipped from 512 bytes on
(`payload_encoding`, with the size before in `raw_bytes`), with a hash that
leaves out the time of the collection. When a host reports the same again,
only the time is written. Commands, logins and changes have a row each. A login that two
logs have is two rows, the later one marked as a duplicate of the first when it
is stored, so paging repeats and skips nothing while others are added.
