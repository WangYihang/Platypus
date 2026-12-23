# Host metrics (#553)

**Status: built.** CPU, memory, swap, load, disk
and network of each host over time. Sizes were measured with 432,000 rows (300 hosts, one day, written
minute by minute).

## Collection

- **The agent pushes**, on one long-lived stream per link
  (`STREAM_TYPE_HOST_METRICS`), built like log forwarding. Asking would cost
  the server a stream per host and minute, and could not see peaks.
- The server sends `{interval, off}` first and again on a change; each replica
  rereads the settings and policies once a minute. The agent reads counters
  every 10 s and file systems once per interval, and sends one sample with
  average and maximum.
- **Offline:** the agent holds finished samples for up to 10 minutes, so a
  server restart leaves no hole. Anything longer, or an agent that did not run,
  is a gap. Nothing is interpolated.
- **Older agent:** opens no stream; the page says to upgrade it (feature flag
  `host_metrics`). **Older server:** rejects the stream, and the agent stops
  until the next link.
- **Cost per agent** (measured): about 1 ms of CPU a minute, and a sample of
  about 110 bytes with three file systems, before framing and TLS.
- **Switches:** `metrics.interval_minutes` (1; 0 = off), and a `metrics` switch
  in the inventory policy, per project and host.

## Values

| Value | Unit | Notes |
|---|---|---|
| CPU | % of all cores | iowait counts as idle. In a VM, time stolen by the hypervisor is not visible as such |
| Memory, swap | % used | total minus available. ZFS cache counts as used. No swap: missing |
| Load, 1 min | number | missing on Windows |
| Network in, out | bytes/s | sum of the interfaces, without loopback, bridges and virtual ones, which would count twice |
| Disk | % used per file system | at most 16, the largest. No network file systems: a dead NFS server blocks the call |

- **In a container** CPU, memory, load and network are those the kernel shows:
  usually the machine's CPU and memory, the container's network. The page says
  so. cgroup limits are not read.
- **Unknown is missing, never 0**, in the protocol, table, API and chart.
- **Untrusted:** the server drops values that are not finite or out of range,
  cleans and cuts mount names (128 characters), and takes at most one row per
  host and minute. **It does not use the host's clock:** the agent sends a
  sample's *age*, and the server derives the minute.

## Storage (migration 000083)

`host_metrics_minutes` and `host_metrics_hours` have the same columns: primary
key `(host_id, at)`, average and maximum as small integers (tenths of a
percent), and `disks` as `{"/": 412, "/data": 871}`. There is no other index.
They **replace `machine_stats`**: its key starts with the time, it has two more
indexes, and it has no maximum. Its code goes now; the empty table is dropped a
release later, as an older replica may still read it.

| Hosts | Rows/s | Minutes, 7 days: SQLite / PostgreSQL | Hours, per year |
|---|---|---|---|
| 100 | 1.7 | 0.12 / 0.30 GB | 0.10 / 0.26 GB |
| 1,000 | 17 | 1.2 / 3.0 GB | 1.0 / 2.6 GB |
| 5,000 | 83 | 5.8 / 15 GB | 5.1 / 13 GB |

- 116 bytes a row on SQLite (`WITHOUT ROWID`), 295 on PostgreSQL. An integer
  key instead of the host id saves about a third, for one more table and a join.
- **Writes:** each replica collects samples and writes them every 10 s, 100
  rows a statement: about 830 rows at 5,000 hosts. It takes no global write lock on
  PostgreSQL. A crash loses at most 10 s of samples.
- **Hourly step**, on the leader: 15 minutes after an hour ends, it writes the
  hour's row (mean of averages, highest maximum; for disks the maximum). It
  goes on from each host's last hour, so it can stop and repeat. Only then are
  old minutes deleted.
- **Measured** (`internal/hostmetrics/scale_test.go`, 5,000 hosts, 4 cores):
  a batch takes 19 ms on SQLite and 27 ms on PostgreSQL. Other writes meanwhile
  take 0.5 and 1.2 ms at the 99th percentile, against 0.2 and 1.7 ms when idle. The hourly step takes
  1.8 and 4.0 s, and 50 and 130 ms when no hour ended.
- **Retention:** `metrics.minutes_retention_days` (7) and
  `metrics.hours_retention_days` (0). 0 keeps for ever.

## Reading

- `GET /projects/:pid/hosts/:hid/metrics?since&until&max` and the MCP tool
  `host_metrics`, one operation, `hosts:read`. It replaces the topology route
  for machine history, which was always empty.
- Up to 48 hours read minutes, longer ranges hours: 90 days are 2,160 rows.
  They are merged into at most `max` points (500, up to 2,000) that keep average
  and maximum, so a peak is never lost.
- The answer has `step_seconds`. A stretch without points is a gap.

## Charts and alerts

- **Host page:** a **Usage** view with recharts, which the UI already has:
  CPU, memory and swap, load, disks, network, for 1 h, 24 h, 7 d and 30 d.
  The host list gets optional CPU, memory and disk columns.
- **Alerts:** rule kind `usage_high` with value, limit and
  minutes. The leader checks once a minute. It opens when every recorded minute
  is at the limit or above and at most one in five is missing. It resolves
  more than 2 points below it, so that usage around the limit is one alert; the
  message about that waits 10 minutes like that of any alert (#467). A gap
  changes nothing. Only a host whose newest record is at the limit has its
  history read; with all 5,000 at it a round takes 0.4 s on SQLite and 1.2 s
  on PostgreSQL.

## Decisions

A PostgreSQL row takes about 300 bytes, of which the disks are 37: most is the
row's header and the host id, once in the row and once in the key.

1. Hold 10 minutes in the agent, or always leave a gap? **Hold.**
2. Host id as text or integer key? **Text**: simpler, and the size is bounded.
3. In containers, show the machine's values with a note, or read cgroups?
   **Note.** cgroups can follow.

# Pressure (#450)

**Status: built.** Which hosts are short of CPU, memory or disk, and which
service causes it. Linux only. It is Go code of the agent, on the stream, tables and page
above: no plugin, no new permission, no new collection.

| Issue #450 asks for | |
|---|---|
| CPU, memory, swap, load over time | done in #553 |
| Processes now, by CPU and memory, by hand | done: the *Processes* view |
| Pressure (PSI) | **add**, recorded |
| Processes killed for lack of memory | **add**, as events and alerts |
| Who used the CPU and memory then | **add**, per service, only for busy minutes |
| Limits and usage of each cgroup, live sampling, paging, disk use per process | **leave out**: a limit matters when it is hit, and that shows as pressure or a kill |

## What the agent reads

- **Pressure:** the `total` counters of `/proc/pressure/{cpu,memory,io}`,
  every 10 s, as % of the time in which something had to wait: average and
  maximum, like the other values. Only the line `some`: when one service is held
  up, `full` was the same for memory and disk (measured), and for CPU it means
  nothing on a whole host.
- **Kills:** every 10 s the counter `oom_kill` in `/proc/vmstat`. When it rose, and at each new
  stream, the agent reads the kernel log (`/dev/kmsg`): age, process, PID, memory, service,
  and whether a container's limit or the whole host ran out. The id is
  boot id and log number, so what is read twice is stored once, and a kill
  that took the agent with it is reported when it runs again. Without root or in a container the log is
  closed: then only the number of kills is known.
- **Top services:** only for a minute with CPU or memory at 90 % or more, or
  pressure of either at 20 % or more. The five that use most CPU and the five with
  most memory. A service is the systemd unit or container of a
  process (`/proc/<pid>/cgroup`, v1 and v2), else the name of the program.
  Never a command line. A pass over 87 processes took 3 ms, and there are two in such a minute.
- **Missing, not 0:** kernels before 4.20, and those with pressure switched off
  (RHEL needs the boot option `psi=1`). The page says so.

## Storage (a migration)

| | SQLite / PostgreSQL |
|---|---|
| Three values, six columns in both tables | +11 to 20 / +10 bytes a row: 15 to 29 / 15 KB per host and day |
| `services` in the minutes, empty unless busy | about 220 bytes a busy minute; 0.3 MB a day for a host that is always busy |
| `host_oom_kills` | about 250 bytes each; the newest 500 of a host are kept, at most 20 are taken a minute |

For 1,000 hosts that is 0.1 to 0.2 GB more for 7 days, before busy minutes. Hours keep the pressure,
not `services`. The switches and retention are those of the metrics.

## Alerts and page

- `usage_high` gets the metric **memory pressure**, suggested at 10 % for 5
  minutes. A database with room for its data stayed at 0 %. With too little it was at 23, 20,
  12 and 11 % the less it had, and at 5 % with a quarter of what it needed, when it waited for
  the disk (55 %) instead: 20 % would miss most of that. **None for CPU and disk pressure:** one container held to 0.2 CPUs put an idle host at 80 % CPU
  pressure, and a single program writing put it at 27 % disk pressure.
- New kind **`oom_kill`**, "Out of memory": one alert per host and service, with
  a count. In containers it is one per program, since Kubernetes makes a new container at each restart. It resolves after 24 hours
  without another. With no log it is one per host.
- A kill the server hears of after more than 24 hours, or from before the host was added, opens no alert.
- **Usage view:** a chart *Waiting for* with three lines; kills as marks on the
  memory chart and as a list below it; the top services in the tooltip of a busy
  minute (up to 48 hours). `host_metrics` returns all of it, in REST and MCP.

## Decisions

1. Is the built-in rule `oom_kill` on? Proposed: **on**, medium. It is rare,
   and something was always lost. The other rule of this page stays off.
2. Top services only in busy minutes, or always? **Busy**: always would add about 0.3 MB per host
   and day, to 0.2 MB on SQLite and 0.4 MB on PostgreSQL for all other values.
3. Leave out cgroup limits and disk use per process? **Yes.** The limits belong to
   the containers inventory, if anywhere.
4. Plugin `sys-pressure`, as the issue says, or the agent? **Agent**: a plugin
   runs when it is asked and cannot see what happened in between.

# Size of the database (#560)

A year of 1,000 hosts is 12.75 GB on SQLite; the target is 10 GB. PostgreSQL
was measured with 100 hosts: 1.64 GB for a target of 1 GB, so about 16 GB for 1,000.

## What it is made of

| | SQLite, 1,000 hosts | PostgreSQL, 100 hosts |
|---|---|---|
| Login events: rows / indexes | 2.07 / 4.98 GB | 0.26 / 0.55 GB |
| Usage by the minute, 7 days | 1.62 GB, 161 bytes a row | 0.28 GB, 282 |
| Usage by the hour, a year | 1.35 GB, 154 bytes a row | 0.24 GB, 273 |
| Activity log | 1.3 GB | 0.12 GB |
| Shell history, does not grow | 1.1 GB | 0.14 GB |

Of a PostgreSQL usage row, a quarter is the primary key's index. Rows that
arrive one by one take 320 bytes; the test data is copied in at once.
Usage has no index to drop, its numbers are integers and SQLite has no row id.

## What we do

A and B are migration 000102. C is deferred.

Sizes are for the year above. "Built": the indexes are new; grown ones are a
tenth larger.

| Step | SQLite | PostgreSQL, 100 hosts | Code |
|---|---|---|---|
| Now | 12.75 GB | 1.64 GB | |
| A. Drop three indexes | 12.2 GB | 1.64 GB | a migration |
| B. Five login indexes without the event's id | 10.6 GB, built | 1.48 GB, built | a migration |
| C. Usage in packed blocks | 8.5 GB | 1.05 GB | about 300 lines |

**A.** `idx_host_command_history_host_time` and `_project_time` are the
beginning of the `_order` indexes. `idx_host_auth_events_collected` (0.41 GB)
serves one query, of the login alerts. Without it that takes about 50 ms instead of 20 to 30 on SQLite
for a host with 370,000 events, and 0.2 ms as before for a quiet one.

**B.** The indexes by host, kind, project, user and address end with the
36 characters of the event's id, only to order events of the same
time (the test data has at most two; a log with whole seconds has more).
The database can sort those few itself: pages of 100 take 2 to 4 ms, as
before. Only `inventory.auth_events_max_per_host`, which is off, gets slower:
0.5 s instead of 0.05 (SQLite) or 1.0 instead of 0.07 (PostgreSQL) an hour for each host over it.

**The upgrade**, with 7.3 million login events: the server is ready after 186 s
on SQLite and 47 to 50 s on PostgreSQL. Of the 186 s about 120 are the indexes and 47 the
check of all foreign keys that follows every migration on SQLite. On
PostgreSQL a second, older server went on: reads took at most 0.03 s, and
write transactions waited up to 49 s, without an error.

**C, deferred.** It saves 2 GB with 1,000 hosts, but needs a second storage
format, a packer in the background and a format gate; A and B need no code. We
take it up when usage is the largest part of real databases, when PostgreSQL
must fit in 10 GB for 1,000 hosts without a limit on login events, or when
a usage chart of a year is too slow. The design:

A table `host_usage_blocks (host_id, step, from_unix, data)`: a day of
hours or 6 hours of minutes in one value, column by column, each number as the
difference to the one before, as a varint.

- **Size:** 0.88 GB instead of 2.97 on SQLite, 0.10 instead of 0.52 on
  PostgreSQL. This is with random numbers, the worst case; smooth ones take
  0.7 GB. Deflate saves a tenth to a third more and reads 3 to 6 times slower:
  no. SQLite needs a table **with** row id here: without, 1.37 GB.
- **Chart:** a year of hours takes 3 ms instead of 33 on SQLite, 5 instead of
  90 on PostgreSQL; a day of minutes 0.4 instead of 5 to 10.
- **Write:** samples are written as now. The leader's step every 15 minutes
  packs what is over and deletes its rows, about 25 s of work a day for 1,000
  hosts on SQLite. The block with a host's newest row stays rows, so "now" and the alerts
  need no change. `List` reads both. A late sample stays a row until the next step.
- **Upgrade:** the migration makes an empty table. The same step then packs
  the old rows, host by host, while the server works: 5 minutes for the year
  on SQLite, no transaction longer than 0.12 s. It needs no second copy: the
  file did not grow. It does not shrink either; new data fills the free space.
  Only `VACUUM` makes it smaller, and that needs room for a copy.
- **Two versions at once:** writing waits for `FormatReady`, as snapshots do.
  After going back a version, packed usage is missing in the charts.

## Not worth it

- **An integer instead of the host id:** 2.2 GB instead of 3.0 on SQLite, 3.8 instead of 6.1
  on PostgreSQL. Less than half the gain of C, and a rebuild of both tables.
- **Leave it and change the target:** SQLite after A and B is 10.6 GB, about 11
  with grown indexes, so 12 GB would do. PostgreSQL would need 15 GB.

After all three PostgreSQL has about 10.5 GB for 1,000 hosts, still a little
over: its target should be 12 GB, or one of the following is needed.

## For the owner: keep less

| Setting | Today | Effect with 1,000 hosts on SQLite, today's / packed format |
|---|---|---|
| `metrics.hours_retention_days` | for ever | each further year adds 1.35 / 0.42 GB |
| `metrics.minutes_retention_days` | 7 | 2 days save 1.2 / 0.3 GB; charts up to 48 hours read minutes, so not less |
| `inventory.auth_events_retention_days` | for ever | 180 days save 3.5 GB, or 2.5 GB after A and B |

Failed logins are 60 % of the login events. Keeping them for a shorter time
than the others would need a new setting; about 2 GB with 180 days, before A and B.
