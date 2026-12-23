# Disk space, services, disk health and backups (#582 to #585)

**Status: proposed.** Nothing is built. The [decisions](#decisions-for-the-owner)
come first. Written against `main` at 8d6b1f31, which has #466.

Measured in a container (4 cores, ext4) and in an emulated virtual machine
(systemd 255, smartctl 7.4, md, Btrfs, ZFS 2.2), which is several times slower
than a real one. What was not measured is [listed](#not-measured).

| | What is new | Where the code goes | Alert |
|---|---|---|---|
| #582 Disk space | a walk on request | agent, server, *Disks* | none new; `usage_high` leads to it |
| #583 Services | inventory kind `services` | `sys-systemd-linux`, server, *Services* | `service_failed`, new |
| #584 Disk health | SMART and more array states | `sys-hardware-linux`, server, *Hardware* | `host_health`, exists |
| #585 Backups | checks per project, kind `backups` | `sys-files-read`, server, *Backups* | `backup_problem`, new |

No new plugin. All of it reads; nothing changes a host.

## One mechanism for all: a problem is a flagged item

The inventory already has nearly everything: a kind has items with flags, a
schedule, a status, *Collect now*, changes, and the timeline shows changes and
alerts. #583 to #585 are such kinds. Four things are missing, and are built once:

1. **An alert per item.** Today a finding is one per host and check, so a second
   degraded array or failed service opens no second alert. The code #466 has for
   files (`internal/alerts/files.go`: one alert each, more than 10 at once are
   one, ends by itself) is made general, and used by the three rules. The subject
   is host, kind, item and problem; a disk is known by the digest of its serial.
2. **"Expected" marks.** A table `expected_problems`: project, host (empty = all),
   kind, item, problem, note, who, when. A marked problem opens no alert, ends an open one, and is
   hidden in the list until *Show expected* is on. A mark on a disk
   ends when the problem becomes more severe. `network_machines` and accepted
   files keep their own marks: they mean something else.
3. **A project page *Problems*** under *Inventory*: flagged items of all hosts,
   filter by kind, severity, tag. Each row opens the place on the host. With 1.2
   million items of 5,000 hosts on SQLite, the query took 136 ms, and 0.2 ms with a
   partial index on flagged rows.
4. **Two rule kinds**, `service_failed` and `backup_problem`.

**Unknown is not good.** Every kind says per host: checked and when, not checked
and why, or not available and why. A host that was not read keeps its alerts open.

- **API:** the usual get, list and refresh per kind; `GET …/problems`;
  `PUT` and `DELETE …/problems/expected`.
- **MCP, read only:** `list_problems`, `get_host_services`,
  `list_host_services`, `get_host_backups`, `list_host_backups`,
  `get_host_disk_space`; hardware has its tools. Refreshes need
  `--mcp-allow-actions`, as today. Marking is for people.
- **Migration:** one for the shared part (marks, index, switches per kind,
  triggers and rules of both kinds), one for #585. Numbers are asked for when it
  is time.
- **Retention:** the last collection replaces the one before. Alerts and marks
  stay for ever. Changes keep their present setting (180 days).
- **After the upgrade** problems that are already there join the baseline, as with
  every new check: they are in *Problems*, but open no alert. Open `host_health`
  alerts end with the reason "now reported per part".

## Disk space (#582)

**Example.** *web-1: / is 96% full* → **What uses the space** → after 11 s:

> `/var/log/app` 41.2 GB, one file `debug.log` 40.9 GB.
> Deleted, but still open: 12.0 GB by `java` (pid 812, `tomcat.service`). The space is free
> when the program is restarted.
> Not explained: 0.4 GB.

A click opens the folder in *Files* or a terminal there.

**Reuse:** *Disks*, *Files*, `usage_high`. **New:** the walk, as Go code in the
**agent**. A plugin would be the usual place, but does it badly:

| 1,000,000 files, 91,000 directories | Cold | Warm | |
|---|---|---|---|
| Walk in the agent (prototype, one thread) | **11.0 s**, 7.3 s CPU | 2.2 s | 16 MB of memory |
| `du -x` | 10.0 s | 2.1 s | 5.8 MB of output, 76 MB with files; plugins get at most 64 MB. No low priority without allowing any command |
| Walk of `sys-files-read` | – | 36 s, 53 s CPU | gets no disk blocks, device or link count from the host functions |

**Effect on others:** random reads on the same disk fell from 26,700 to 22,200 a
second during the walk at idle priority; the slowest 1% took 0.11 instead of
0.10 ms.

**How it is read**

- `lstat` of everything below one mount point; no file is opened. One thread, nice 19, idle I/O class,
  one walk per host at a time. Closing the page or *Cancel* ends the stream and the walk.
- It stops at mount points (`/proc/self/mountinfo`), not where the device number
  changes: on Btrfs each subvolume has its own, and `du -x` found 1 of 25 MB.
  Btrfs snapshots share blocks, so sums can exceed what is used: the page says so.
- Blocks on disk count, not file lengths. A hard link counts once.
- Deleted files: links in `/proc/*/fd` ending in ` (deleted)`, size by `stat`.
  86 processes with 15,361 open files took 42 ms.
- Known fillers are named by path: journal, `/var/log`, package caches, container images
  and volumes, core dumps, `/boot` and `/lib/modules`.
- Inodes: used and total, and the directories with the most entries.
- Network file systems are not offered: a dead server blocks the call.

**Limits, all said in the result:** 10 minutes or 5 million directories, then
"stopped after …, sizes are at least …". Per directory the 20 largest are sent, and the rest
as one line "312 others, 1.1 GB"; and the 100 largest files. Directories that could not be read are
counted. *Not explained* is used space minus what was found: files below a mount, snapshots,
the file system's own data. An agent that does not run as root says that it sees
less.

**Data:** the last result per host and file system, compressed in `host_audits`,
replaced by the next. A pruned tree is some 10 to 100 KB. **Collected:** only on
request, never by schedule. **Who:** starting and seeing need `files:read`, as it
shows paths; starting is in the activity log. Names and sizes leave the host, no content.

## Failed and looping services (#583)

**Example.** Alert *db-1: backup-db.service failed* → *Services*:

> **Failed** since 03:00, 3 h ago. Exit code 1. Last lines: `pg_dump: error:
> connection … password=•••••`

Buttons: open logs, *Mark as expected*.

**Reuse:** `sys-systemd-linux` gets one method, `collect_services`. `systemctl`
is allowed already; only OpenRC adds a program, `rc-status`. Log lines come from `sys-journald-linux`.

**How it is read:** one call with a fixed list of properties, for all loaded
services and timers:

```
systemctl show --property=Id,LoadState,ActiveState,SubState,Result,NRestarts,
  ExecMainCode,ExecMainStatus,ExecMainExitTimestamp,StateChangeTimestamp '*.service'
```

0.8 s in the emulated machine, 10 KB for 30 services. It works without root. `ExecStart` and `Environment`
are not asked for: they contain passwords.

| Problem | Seen as | Tested |
|---|---|---|
| Failed: exit code, signal, timeout | `ActiveState=failed`, `Result`, `ExecMainStatus` | yes |
| Out of memory | `Result=oom-kill` | yes |
| Fast loop | fails after 5 restarts, `NRestarts=5` | yes |
| Slow loop | **never "failed"**; `NRestarts` grows | yes |

- **Looping** is 3 or more automatic restarts in 15 minutes, by comparing
  `NRestarts` of the collections; it ends after 15 minutes without one. So a loop is one
  alert, not one per restart. A manual restart sets the counter to 0, which is no
  problem. A loop with more than 5 minutes between restarts is not found.
- **What is missed:** a service that failed and ran again between two
  collections. `NRestarts` shows that it was restarted, not why. The page says so.
- A failed timer job stays failed until its next good run; so does its alert.
- Log lines are the last 10, **read when the page is opened, not stored**, and masked by the
  redaction policy. Seeing them needs what *Logs* needs. Alerts contain name, state and
  code only. Without root, the journal is empty: "needs root", not "no lines".

**OpenRC** (0.62, tested on Alpine): `rc-status -f ini` as any user gives `crashed`,
and for supervised services the number of restarts. There is no exit code, no
reason and no log; a service that did not start is only `stopped`, which is shown but is no
problem. With neither: "not
available: neither systemd nor OpenRC".

**Collected:** every 5 minutes, setting `inventory.services_interval_minutes` (0 =
off). For 5,000 hosts that is 17 collections a second; the server did 140 to 216 with
instant agents. **Alert:** on ([decisions 1 and 2](#decisions-for-the-owner)).
**Who:** `inventory:read`.

## Disk health and arrays (#584)

**Example.** Alert *nas-1: disk sdb is failing* → *Hardware*:

> **Samsung 870, serial …4F2: 24 sectors cannot be read** (0 last week). Data in
> them may be lost. Copy what matters, then replace the disk.

**Already there:** degraded md arrays and offline disks are findings, and `host_health`
alerts on them. But the rule is off by default, and hardware is collected
once a day.

| Step | Source, all in the plugin `sys-hardware-linux` | Needs | Tested |
|---|---|---|---|
| A: arrays | md: `degraded`, `sync_action`, `sync_completed`, `dev-*/state`, `mismatch_cnt` in `/sys/block/*/md` | files anyone can read | healthy, failed, rebuilding |
| | Btrfs: `missing`, `error_stats` in `/sys/fs/btrfs/*/devinfo/*` | same | healthy, missing |
| | ZFS: `/proc/spl/kstat/zfs/*/state` | same | `ONLINE`, `DEGRADED` |
| A: temperature | `/sys/class/nvme/*/hwmon*` | same | yes |
| B: SMART | `smartctl --json=c -H -A -i -n standby DEVICE` | `exec` for `smartctl`, root | good and failing NVMe, good SATA; emulated |

- **Without `smartctl` or root** the kernel offers a temperature for NVMe and error
  counters for SATA. The counter was 6 on a healthy disk, so it is shown but not judged. No
  wear, no overall result. The page says "SMART: not available, `smartctl` is not
  installed" or "needs root", with the command to install it. The group `disk` is not enough.
- **Virtual disks:** "not available: virtual disk", never "healthy".
- `-n standby` does not wake a sleeping disk; its last values stay, with their age. 0.2 s a
  disk, emulated. JSON needs smartctl 7.0 or later (2018); older: "too old".
- **The permission covers the program, not its arguments.** `smartctl -s off`
  really switched SMART off in the test. The plugin only has the fixed line
  above, but the [threat model](threat-model.md) has to name it ([decision 3](#decisions-for-the-owner)).

| Finding | Severity |
|---|---|
| Disk says it fails; NVMe critical warning; spare below its limit | critical |
| Unreadable or pending sectors (197, 198), NVMe media errors that grew | high |
| Array degraded, pool degraded, device missing | high, exists for md |
| Reallocated sectors (5) that grew; more than 100% of the rated wear | medium |
| Array rebuilding (with progress); cable errors (199) that grew; hotter than the disk's own limit | low |

Only counters that have a known meaning on nearly all disks are judged, the others
are shown. Growth is against the values of the last collection, which are kept.

**Hardware RAID controllers:** not in the first version. Their disks are "not available: behind a
RAID controller". Each vendor has its own closed tool, and none could be tested.

**Collected:** hourly instead of daily. **Data:** more fields in the hardware kind; no
history of values. **Who:** `inventory:read`; serials stay masked as today.

## Backups (#585)

**Example.** An admin adds a check: *Database dump, `/backup/db/*.sql.gz`, at most 26 hours
old, at least 1 MB, on hosts with the tag `role=db`*. Two weeks later:

> **db-2: Database dump is much smaller than before.** `db-0610.sql.gz` has 1.1
> MB, the five before it about 840 MB. It is 4 hours old.

Under it, always: *This says that a file is there, not that it can be restored.*

**Reuse:** checks are a list per project, like the watched files of #466 (at most
50, `inventory:policy`, audited), plus tags: where a host has the tag,
a missing directory is a problem. **New:** a method `newest_files` in `sys-files-read`, **no
new permission** (it may read `/`). `hash_files` does not fit: it reads contents.

**How it is read:** list the directories of the pattern, `stat` the matches; name, size and
time only. **Limits:** 100 directories, 100,000 entries each, then "too many files, not checked",
which is not "good". Needs the [listing error](#found-on-the-way) fixed.

| Problem | When |
|---|---|
| Missing directory, or no file | at once |
| Too old | the newest file, or the last good run of a unit, is older than the maximum |
| Empty or below the minimum size | not changed for 15 minutes, so that a running backup is no problem |
| Much smaller | under half of the median of up to 5 files before it, from the 4th file on |

Good or bad, the first result of a check counts: somebody just asked for it, so there is no
baseline. A directory as a backup (`rsync`) is judged by age only.

**Tools, without a password** (restic 0.16, Borg 1.2):

| Source | Found | Use |
|---|---|---|
| restic repository on the host | each good backup adds a file in `snapshots/`; failed ones and `prune` add none | **yes**: a preset for the path |
| restic cache of the client | listing snapshots from another machine creates the same files; no cache without `HOME`; no log | no |
| Borg cache `~/.cache/borg/*/files` | changes with `create`, also one with warnings; not with a failed one, `prune`, `delete`, `compact` | **yes**: a preset, "last run of borg create" |
| Borg `manifest-timestamp` | also changes with `delete` and `prune` | no |
| systemd service or timer | result and time of the last run | **yes**: a check can name a unit instead of a path |
| cron | log has the start, no result | no; the page says to check the file |

So restic and Borg need no code of their own, only presets. A repository elsewhere (S3, another
server) is seen through its systemd unit. Passwords of repositories are never asked for.
systemd forgets results at a restart, so the server keeps the last good run.

**Data:** a table for the checks, and one with a row for each new newest file (host, check, path,
size, time), for ever by default; `inventory.backup_history_retention_days` limits it. 5,000
daily backups are 1.8 million rows a year. **Collected:** hourly, only where a check applies.
**Alert:** on; without checks it never fires. **Who:** `inventory:read`. Paths and
sizes leave the host, no content.

## Steps

| | Step | After | Signature |
|---|---|---|---|
| 1 | Shared part: alert per item, marks, *Problems*, `host_health` on it | – | – |
| 2 | #582 agent walk, API, MCP | – | – |
| 3 | #582 page | 2 | – |
| 4 | `sys-hardware-linux` A: arrays, temperature; hourly | – | **yes** |
| 5 | `sys-hardware-linux` B: SMART | 4, decision 3 | **yes** |
| 6 | `sys-systemd-linux`: `collect_services`, OpenRC | – | **yes** |
| 7 | #583 server and page | 1, 6 | – |
| 8 | `sys-files-read`: `newest_files`, listing error | – | **yes** |
| 9 | #585 server and page | 1, 7, 8 | – |

- **At the same time:** 1, 2, 4, 6 and 8 touch different files. After 1: 7 and
  5. 7 and 9 both add an inventory kind (registry, policy, navigation), so they go one after the
  other.
- **One signing round** for 4, 5, 6 and 8 together: the owner signs three plugins once. Until
  then a host shows "needs a newer plugin".
- 2 needs a new agent. Older ones: "upgrade the agent".
- Each step brings its tests: the recorded outputs above become fixtures.

## Found on the way

- **Folder downloads lose files without an error.** `sys-files-read` stops a listing when the cursor does not
  change, and in file system order it never does: only the first 20,000 entries of
  a directory are read. A folder with 100,000 files was downloaded with 20,000.
  Still so on `main` (`walk_dir_pages_from`). Worth fixing before the rest; needs a signature.
- #584 says that a degraded array raises no alert. It does, if `host_health` is on.

## Not measured

A physical machine, and so real failing disks (#584 asks for one); SATA disks that
fail; file systems on hard disks, where a walk takes minutes rather than
seconds; more than a million files; PostgreSQL for *Problems*; the cost of an hourly hardware
collection; Borg 2, and other versions of restic; systemd before 255.

## Decisions for the owner

1. **How soon is a failed service noticed?**
   A: within 5 minutes, by asking each host. B: within an hour, less load. C: at once, by a new
   connection in the agent, more code. **Recommended: A**; a longer interval can be set.
   > **服务挂了，多久要知道？** A：5 分钟内（服务器定时去问）。B：1 小时内，更省资源。C：马上知道，但要在
   > agent 里多写不少代码。**建议 A**，以后可以自己改间隔。
2. **Which alerts are on from the start?**
   A: failed services, disk health and backups. B: only disk health and backups; services are in
   the list, no message. C: none. With A, hosts with services that often fail send messages until
   those are marked as expected. Problems that exist at the upgrade send none. A project that
   set the rule itself keeps its choice. **Recommended: A.**
   > **哪些告警默认打开？** A：服务失败、硬盘健康、备份，全开。B：只开硬盘和备份，服务问题只在列表里看。
   > C：全关。选 A，刚开始可能消息多一点，把"本来就会失败"的标记一下就安静了。升级前就有的问题不会发消息，
   > 只在列表里。**建议 A。**
3. **May the built-in hardware plugin run `smartctl` as root?**
   A: yes, with one fixed command. It is the only way to see that most disks are about to fail;
   but a permission is for the whole program, which could also change disk settings if the plugin were
   ever replaced by a bad one signed with your key. B: the agent reads the disks itself: no such
   permission, but much more code of our own for each type of disk. C: no; only arrays and
   temperature. **Recommended: A.**
   > **内置硬件插件可以用 root 运行 `smartctl`（读硬盘健康的工具）吗？** A：可以，命令是写死的，只读。
   > 风险：权限是给整个程序的，这个程序也能改硬盘设置；除非有人拿到你的签名密钥做了坏插件，否则不会发生。
   > B：agent 自己去读，不用这个权限，但代码多很多。C：不要，那就只能看到阵列和温度，看不出硬盘快坏了。
   > **建议 A。**
4. **Is the result of a disk space search kept?**
   A: the last one for each disk; you see it again without a new search, and AI tools can read it.
   B: not at all; it is gone when the page is closed. It has folder and file names, so
   either way only people who may read files see it. **Recommended: A.**
   > **"谁占了磁盘"的结果要保存吗？** A：每个磁盘只留最近一次，下次打开还能看，AI 工具也能读。
   > B：不保存，关掉页面就没了。结果里有文件夹和文件名，所以两种都只给有"读文件"权限的人看。**建议 A。**
5. **Who may mark a problem as "expected"?**
   A: operators and admins, as for changed files. B: admins only. C: also a role that may only
   write notes. A mark silences an alert for everybody; who did it and when is
   shown. **Recommended: A.**
   > **谁可以把问题标记为"预期的"（以后不再提醒）？** A：运维和管理员，和文件变更一样。B：只有管理员。
   > C：能写备注的人也可以。标记后所有人都收不到这个提醒，但会显示是谁、什么时候标的。**建议 A。**
6. **When is a backup "much smaller than before"?**
   A: under half of the usual size. B: under 80%: finds more, but also normal
   changes. C: each check sets its own. **Recommended: A**, one rule for all; the minimum size is
   set per check anyway.
   > **备份小到什么程度算"突然变小"？** A：不到平时的一半。B：不到平时的 80%，发现得多，误报也多。
   > C：每个检查自己设。**建议 A**，简单；另外每个检查本来就能设最小大小。
7. **May Platypus ever know the password of a backup repository?**
   A: no; it looks at files and at the result of the systemd job. It cannot say whether a backup can be
   restored, and says so. B: yes, later; then it could test the contents, but whoever breaks into the
   server could read all backups. **Recommended: A.**
   > **要不要让 Platypus 知道备份仓库的密码？** A：不要，只看文件和定时任务的结果。它不能保证备份能恢复，
   > 页面会写明。B：以后可以，这样能检查内容，但服务器一旦被攻破，所有备份也会泄露。**建议 A。**
8. **Can you give us a physical machine for a test, and do you use a hardware RAID
   card?**
   A: you run one read-only command on a real machine and send the output without the serial number; RAID cards come later, if you
   have one. B: we build from emulated disks only; #584 then stays open, as it asks for a real machine.
   **Recommended: A.**
   > **能不能找一台真实的机器（不是虚拟机）测一下？你有没有用硬件 RAID 卡？** A：你在真机上跑一条只读命令，
   > 把输出（去掉序列号）发给我们；RAID 卡先不做，你有的话以后再加。B：只用模拟的硬盘来做，但 #584 要求真机验证，
   > 所以不能关闭。**建议 A。**
