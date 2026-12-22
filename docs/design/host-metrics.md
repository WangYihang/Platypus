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
