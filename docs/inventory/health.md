# Problems, hardware, services and backups

## Problems

*Inventory → Problems* lists what is broken on the hosts of the project, the
most serious first: from [hardware](#hardware), [services](#services) and
[backups](#backups). Each row says what it means, what to do and since when.
Security findings are in *Security*.

**Not known is not fine.** The page says how many hosts were never checked, and
on how many the last check failed.

**Expected problems.** With `inventory:accept` you can mark a problem as
expected, with a note, on one host or on all that have it. Its alert closes and
no new one opens. The mark ends when the problem gets more serious than it was.
It stays when the problem goes and comes back.

## Hardware

*Hardware* shows the machine, processor, memory, disks, arrays, PCI and USB
devices, kernel modules, and how the system started.

| Check (`hardware.…`) | Severity |
|---|---|
| `disk_failing` (the disk says that it fails, an NVMe disk warns, or its spare blocks are below their limit) | critical |
| `disk_unreadable_sectors` (sectors that cannot be read, or wait to be read again; attributes 197 and 198) | high |
| `disk_media_errors` (errors of an NVMe disk that it could not correct, when they grew) | high |
| `memory_uncorrected` (memory errors that ECC could not correct) | high |
| `raid_degraded` (a software RAID misses a disk or is broken) | high |
| `pool_degraded` (a Btrfs file system misses a device, or a ZFS pool is not `ONLINE`) | high |
| `disk_offline` (the kernel took a disk offline) | high |
| `machine_check`, `kernel_oops` (an error of the processor or of the kernel since the start) | high |
| `memory_corrected` | medium |
| `crash_dump` (in `/sys/fs/pstore` or `/var/crash`) | medium |
| `cpu_vulnerable` | medium |
| `disk_reallocated_sectors` (sectors replaced, attribute 5, when they grew) | medium |
| `disk_worn` (more than 100 % of the writes it is made for) | medium |
| `oom_kills` | low |
| `raid_rebuilding` (with progress; a check that runs is none) | low |
| `disk_cable_errors` (attribute 199, when they grew) | low |
| `disk_hot` (hotter than the limit the disk names) | low |
| `reboot_pending` | low |
| `module_unsigned` | low |

**These checks are about health, not security.** They are in
[problems](#problems), and the rule [host health](../alerts.md#rules) opens an
alert for each part.

- Serial numbers, UUIDs, values of module parameters and the kernel command
  line need `inventory:secrets`, and cannot be searched. A parameter whose name
  looks like a password never leaves the host.
- The tab *Kernel* also has earlier boots (`inventory:history`) and the
  kernel's messages (`rpc:invoke`). A boot without a shutdown before it is
  marked: it may have been a crash, a power failure or a forced restart.
- Serial numbers, memory modules, crash dumps and disk health need an agent
  that runs as root.
- A virtual machine sees what its host gives it. A container sees the hardware
  of the machine it runs on.

**Not covered**: fans; RAID controllers with their own tools; the firmware of
devices; of GPUs there is only the PCI information.

### Disk health

Install **smartmontools 7.0 or newer** on the host and run the agent as root;
the group `disk` is not enough. Without it the rest is still collected.

A disk whose health is not known is never shown as healthy:

| Reason | What to do |
|---|---|
| `not_installed`, `too_old` | install smartmontools, such as `apt install smartmontools`; the view has the command for the host's distribution |
| `needs_root` | run the agent as root |
| `old_plugin` | update the plugin to 1.1.0, on the page *Plugins* of the host |
| `virtual` | ask the machine that the virtual disk is on; such a disk may answer that it is fine whatever is below |
| `raid_controller` | the disks behind a RAID controller are not visible; use the tool of its maker |
| `standby` | nothing: a sleeping disk is not woken |
| `disabled`, `unsupported`, `offline`, `no_answer` | SMART is off in the disk; the disk or its adapter has none; the kernel gave up on it; it did not answer within 8 seconds or said something unexpected |

- A disk without new data keeps its last data, with its age. A failing disk
  does not get healthy because it sleeps.
- A counter is compared with the collection before. One that grew is a problem
  for 7 days after it last grew. There is no history of the values.

**Not tried on physical disks.** Arrays and disk health were tested with
emulated disks and written examples. Please tell us when something is wrong on
a real one.

## Services

At the top, *Services* has the services that failed or keep restarting: since
when, how they ended, and what to do. Below it all services, read from the
host; you can start, stop and restart them there.

| Check (`services.…`) | Severity | When |
|---|---|---|
| `service_failed` | high | systemd says `failed`: by exit code, signal, timeout, lack of memory, or because it was started too often. With OpenRC: `crashed`. A stopped service is no problem |
| `service_looping` | medium | it was restarted automatically 3 or more times within 15 minutes, and until 15 minutes pass without a restart or somebody stops it |

A scheduled job that failed is fine again after its next good run. These are
[problems](#problems) and open the [alert](../alerts.md) *Failed service*.

- The last 10 lines of the log are read from the host when you open a service,
  and passwords in them are masked. The agent must run as root or be in the
  group `systemd-journal`. The commands and variables of services are not read.
- **What can be missed**: a service that failed and runs again before the next
  collection; the result of a job that no timer or target refers to, because
  systemd forgets it when it ends.
- **Not known is not fine.** On a host without systemd and OpenRC, such as most
  containers, the collection fails and says why. In *Problems* the host counts
  as not checked.

## Backups

Platypus makes no backups. It checks that yours are there: whether there is a
new file, whether it is empty, and whether it is much smaller than before.
**This says that a file exists, not that it can be restored.** No file is
opened and no backup program is run.

Add checks in *Inventory → Backups* (`inventory:policy`, at most 50 in a
project). A check has:

- a name;
- a path, such as `/backup/db/*.sql.gz`, or a systemd service or timer. `*` and
  `?` stand for characters within one name; `~` and `**` are not supported;
- the hosts: all, or those with a tag;
- the longest time between two backups, at least an hour;
- a smallest size, or only the time.

| What makes the backup | What to check |
|---|---|
| Dumps and archives | the files, such as `/backup/db/*.sql.gz` |
| rsync to a directory | the directory, or a file that the job writes last. Of a directory only the age is judged, and that changes only when something directly in it does |
| restic | `…/snapshots/*` on the host with the repository, only the age: each backup adds a small file there |
| Borg | `/root/.cache/borg/*/files` on the host that is backed up, only the age: the last run of `borg create` as that user, also one that ended with warnings, such as for a directory that is gone. It says nothing about the repository |
| A service or timer | its unit: the last run that ended with exit code 0, as [services](#services) knows it |

| Problem (`backups.…`) | Severity | When |
|---|---|---|
| `backup_missing` | high | the directory is missing, no file matches, or systemd does not know the unit |
| `backup_old` | high | the newest file, or the last good run, is older than the maximum age |
| `backup_empty` | high | the newest file is empty or below the minimum size |
| `backup_small` | medium | it has less than half of the median size of up to 5 files before it; from the 4th file on |

Checks run every hour, and within a minute after you change one. A check has one
problem at a time on a host, the first that fits. The size
counts once the file has not changed for 15 minutes. Backup problems open an
[alert](../alerts.md), also the first time a new check runs.

**All hosts or a tag.** With a check for all hosts, a host that never had the
directory or unit shows *Not here*, which is no problem. With a tag it
is one; so is a directory that was there and went.

**Not known is not fine.** *Not checked* says why: more than 100
directories, or 100,000 files in one; the agent may not read a directory; a
time in the future; an old plugin; services are not collected. A problem stays
until a good backup was seen. A good result older than a day shows as
*Out of date*.
