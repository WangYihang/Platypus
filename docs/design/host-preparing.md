# A new host while its plugins are installed (#677)

**Status: proposed**, nothing is built. The owner agreed to the bar, to the
add-host dialog that stays open, and to upgrades only on the page of the host
and in the timeline, and asked for milestones, the current step and a log.

## Today

After an agent connects, the server installs the system plugins, one after
another: 31 for Linux (9.8 MB), 17 for Windows (3.9 MB), 16 for macOS (4.5 MB).
At most 8 hosts have their turn at once; a host that takes over 5 s gives its
place up and goes on. The agent checks hash and signature, writes the files and
loads the plugin; it compiles it at the first use. After an upgrade of the
server, every plugin with a new version goes the same way at the next connect.

- The plugin for commands and the terminal is the 18th, that for files the 16th.
- A failed installation is only a line in the server's log. It is tried again
  at the next connect, and nobody is told.
- No event and no timeline entry speaks of plugins. The page of the host is
  read again every 15 s, and says "install the plugin" in the meantime.

Measured with a real server and agent on one shared, busy machine (4 cores,
development build), in seconds from the connection. "First" is with the three
plugins for commands and files moved to the front. Terminal, commands and files
were tried every 60 ms, which itself costs time; one to three runs each.

| Host | Order | Terminal | Commands | Files | All 31 |
|---|---|---|---|---|---|
| as is | today | 1.2-2.1 | 1.2-2.1 | 1.4-2.2 | 1.6-2.5 |
| as is | first | 0.7-1.0 | 0.7-0.9 | 1.0-1.5 | 1.8-2.8 |
| a tenth of a CPU | today | 13.9-14.7 | 14.1-14.3 | 16.1-17.2 | 19.0-19.7 |
| a tenth of a CPU | first | 5.4-6.0 | 5.6-6.1 | 8.7-9.9 | 18.3-19.1 |
| 5 Mbit/s, 100 ms | today | 13.1-16.7 | 13.1-16.7 | 12.2-15.4 | 21.3-27.5 |
| 5 Mbit/s, 100 ms | first | 1.1-2.0 | 1.6-2.0 | 2.5-2.8 | 20.9-22.5 |

## 1. The order, and the milestones

Terminal, commands and files first comes with v2.2.0. The rest is sorted so that
the milestones come one after another. Each is a group of plugins, named like
the parts of the host's sidebar, and lights up when all of its plugins are in:

| Milestone | Plugins | Linux | Windows | macOS |
|---|---|---|---|---|
| 已连接 connected | none | 0 % | 0 % | 0 % |
| 终端和命令 terminal and commands | process | 2 % | 5 % | 5 % |
| 文件 files | files-read, files-write | 9 % | 22 % | 19 % |
| 系统和日志 system and logs | info, procs, disk, mounts, users, hardware, home-proof, logs, command history | 30 % | 59 % | 51 % |
| 服务和软件 services and software | services, cron, containers, packages, devtools, git, env, those chosen for the host | 58 % | 81 % | 59 % |
| 安全和网络 security and network | security, config-audit, ssh, logins, autostart, credentials, net, firewall, file-caps | 100 % | 100 % | 100 % |

The numbers are the share of bytes when it is reached. Bytes are a fair clock:
"system and logs" (30 %) came after 33-36 % of the time on a slow line, and after
33 % on a slow CPU. The server owns the groups, next to the list of plugins, so that
order and milestones cannot differ. "Usage" is no milestone: it needs no plugin.
"Ready" is none either: it is the same moment as the last one, and the title
says it.

A lit milestone means "installed". The first use still compiles the plugin: on a
tenth of a CPU the terminal mark lit after 1 s, a terminal opened after 5-6 s.

On the bar, marks are at least 15 % apart; between two marks it fills by bytes.
A mark is a ring, then a filled dot; a group with a failure gets a warning sign
and "1 not installed". A phone shows the marks on the line and the names in a
list below. An upgrade round has a plain bar: its pages work all the time.

## 2. What the agent reports

Enough already, without a change of the protocol. It sends a frame at each step
of an installation: `RECEIVE` when it is ready to receive, `VERIFY_SHA` when it
has every byte, then signature, writing and loading, and `INSTALLED` or
`FAILED` with a code and a text. Today the server reads them only at the end;
it has to look at each as it comes, and take the time by its own clock.

- **Downloading** is `RECEIVE` to `VERIFY_SHA`, **installing** from there to the
  end. The three steps inside stay out of the UI: checking and writing took
  under 0.1 s together, except on the slow CPU (0.1 s each at most).
- Measured for 31 plugins: as is, 0.2 s downloading and 1.6 s installing; a
  tenth of a CPU, 1.2 s and 14.2 s; slow line, 16.1 s and 1.7 s. The rest, up to
  7 s on the slow line, is waiting between plugins.

## 3. The state on the server

A table of rounds, `host_preparations`, in the shared database: any replica can
answer, and it survives a restart. A row has host, kind (`first`, `upgrade`),
start, end, totals, and one record per plugin: ID, version, bytes, group, start,
received, ended, attempt, error code and text (at most 500 characters). The
lines of the log are made from these records.

- The replica that holds the agent writes at the start, then at most once a
  second, and at the end. A reconnect with nothing to install writes nothing.
- If the link or the replica is lost, the next connect goes on with what is
  missing, in the same row. A row is shown as running only while the host is
  online and the row younger than 30 s; the writer renews it every 10 s.
- **Kept**: the last 5 rounds of a host. A round of 31 is 4 KB, so at most 20 KB
  a host and 6 MB for 272. An older timeline entry says its log is gone.

`GET .../hosts` and `.../hosts/{id}` get a short `preparing` (`kind`, `state`,
`total`, `done`, `failed`), absent when nothing runs or failed. The rest is
`GET .../hosts/{id}/preparation?after=N`: milestones with place, done, total and
failed; the current step; `seconds_left`, absent until it is honest; and only
the records that changed after N. That is under 1 KB a second.

## 4. Live in the UI

No new event. `hosts.changed` and `host.online` tell that a host arrived. An
open host page and the add-host dialog read the preparation once a second, only
while it runs. So the line of the current step changes once a second at most,
and the bar glides in between.

- **Estimate**: bytes left by the bytes per second so far, after 3 plugins, 1 MB
  and 1 s; before that only "2 / 31". Over 10 s in steps of 5.
- **No flicker**: nothing in the first second. What was shown stays for a
  second, then "ready" for 5 s, or as long as the log is open.
- **Current step**: downloading, installing or installed, the name the UI has
  for the plugin, its version, and the size from 500 KB.
- **Log**: folded. Monospace lines like the log of a container: time to a tenth
  of a second, step, plugin, version, size, duration; at a failure the reason
  and the technical text. It follows the end unless one scrolls up, and is
  copied as text, with the IDs. The timeline's entry opens the same log.
- **Terminal, files, commands** build on the repair in v2.2.0: they wait for
  their own milestone, say so and go on by themselves. The terminal keeps what
  is typed. Pages of plugins not there yet say so, not "install the plugin".

## 5. Failure

The others go on. A failed plugin is tried once more at the end of the round.
If it fails again, the page names it with the reason in plain words and "Retry",
which installs only what is missing.

## 6. Timeline, rights, cost

- **Entries**: one per preparation ("31 plugins in 9.2 s", or "30 of 31"), one
  per plugin that finally failed, one per upgrade round; a retry is an entry of
  the person. Each round's entry has its log.
- **Rights**: `hosts:read` shows bar, milestones and numbers; `plugins:read` the
  current step, the log and what failed; `plugins:manage` "Retry".
- **272 hosts at once**: 8 at a time, the last done after some 50 s (calculated).
  At most some 20 small writes a second, one list query per browser every 3 s.

**Left out**: several plugins at once, compressed plugins (gzip would send 37 % of the bytes
on Linux), a new event type, one timeline entry per plugin.

## Question for the owner

Keep the logs of the last 5 rounds of a host? **Recommended: yes**; fewer saves
little, more helps only with hosts that fail for weeks.
