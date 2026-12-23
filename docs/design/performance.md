# Performance: targets and how they are measured (#560)

**Status: built.** The numbers are in [performance](../performance.md).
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
limit in `desktop/frontend/vite/sizeLimits.json`.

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
replicas, Windows and macOS hosts, and mesh links between agents.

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
