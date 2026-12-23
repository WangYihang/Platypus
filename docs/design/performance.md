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
