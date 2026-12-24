# Changes, watched files and comparison

## Changes

The source *Changes* of the [timeline](../host-timeline.md) lists what
appeared, went or changed on a host between two collections:

| From | Recorded when |
|---|---|
| [Autostart](software.md#autostart) | an entry comes or goes; its command, schedule, permissions or owner changes; it is switched on or off |
| [Containers](software.md#containers) | image, command, user, ports, mounts of host paths, privileges |
| [Environment](environment.md#environment) | a program, a file or a variable comes or goes; **that** a value changed, not the value; the working directory |
| [SSH](access.md#ssh-audit) | a key that can log in, its comment and options; a setting of sshd |
| [Credential files](access.md#credential-files) | permissions, owner |
| [Network security](network.md#network-security) | a port, its program and who can reach it; the firewall; DNS servers, files and settings; certificates |
| [Hardware](health.md#hardware) | processor, memory, devices, disks, modules; the kernel, its command line and the installed ones; that the host runs on [another machine](../agent-link.md#how-a-machine-is-recognised) |
| [Developer tools](software.md#developer-tools) | version, default |
| [Repositories](software.md#git-repositories) | remotes, branch, commit, hooks and the like, permissions, owner |
| [Updates & trust](software.md#updates-and-package-trust) | package repositories and trusted keys, not the updates |

- **When** it happened is known only as between two collections. **Who** did it
  is not known; the *owner* is whose thing it is.
- The first collection of a kind gives no changes. Neither does the first one
  after a new version of the collector, some upgrades of the server, or a new
  [KEK](../configuration.md).
- What could not be read is not taken as gone. The exception is a startup file
  that the agent may no longer read: it looks deleted.
- A program, port or kernel module counts as *removed* after two collections
  without it. When it comes back within 30 days, that is not recorded as added.
- What came and went between two collections is not seen.
- Not compared: process ids; variables that differ with each login or start,
  such as `PWD`, `TERM` and `SSH_CONNECTION`; what differs between the
  processes of one program; the state of containers, times and sizes. Ports
  from 32768 on are compared by program, not by number.
- Commands stay as they were, also when they are gone from the host. They are
  masked as in the views.
- A collection brings at most 200 changes of a type, the most serious first, and
  one row with the number of the rest.
- Changes are kept for 180 days, and 20,000 for a host
  ([settings](../host-inventory.md#storage-lifecycle)). At most 50,000 items of the environment are
  compared.

## File integrity

*File integrity* says which important files changed since somebody last
accepted them, what is different, and whether a package update did it.
*Inventory → File changes* has the open ones of all hosts; the same change on
many hosts is one row and can be accepted at once.

**It finds changes, not intruders.** Root on the host can stop the agent or
give it wrong results. What was changed and changed back between two scans is
not seen, and nor is who did it.

**What is watched**: accounts, `sudo`, SSH, PAM, the dynamic linker, scheduled
jobs, systemd units, shell startup files, kernel settings and package
repositories. A change of `/etc/ld.so.preload` is critical; accounts, `sudo`,
PAM and SSH are high; the rest, and `/etc/shadow`, is medium. A file that
everyone can write after the change is at least high. On Windows hosts no files are watched.

In *Settings → Data collection → Watched files* an admin can drop these paths
and add up to 50 for the project. A directory includes everything below it; `*`
and `?` stand for characters within one name. `/`, `/proc`, `/sys`, `/dev` and
`/run` cannot be watched.

**A change stays open until it is dealt with.** The first scan is what later
ones are compared with. A new, deleted or different file is then *To review*,
until:

- somebody accepts it. This is refused when the file changed again meanwhile;
- the file is again as it was accepted;
- the file is the same as in its package, with owner and permissions (*from a
  package*).

A new time alone is no change. After package updates, files that the scripts of
packages write or delete still have to be reviewed, such as `common-session` of
PAM or `/etc/group`. From severity high on, the rule *Watched file changed* opens
an [alert](../alerts.md#rules).

**What is stored.** Of files up to 256 KB the server keeps every version and
shows which lines changed. Of larger ones it keeps hash, time, owner and
permissions.

- **The content of password files and private keys never leaves the host**, and
  their hash is not shown.
- **Choose *Only owner and mode* for files with secrets**, such as a password in
  a configuration. Otherwise their content is in the database and its backups.
- Content and hashes need `files:read`. Alerts, exports, the activity log and
  MCP tools never have the content. Each look at the changed lines is logged.
- Versions are kept for good, or as long as you
  [set](../host-inventory.md#storage-lifecycle). Of a file with more than 20 versions in 7 days,
  only the first of each day keeps its content, and the accepted and current
  one.

## Comparing hosts

*Inventory → Compare* shows 2 to 10 hosts side by side, differences first. Tick
them in the host list and press **Compare**, or choose them on the page. The
address of the page can be shared. It uses what is stored, so hosts may be
offline.

| Section | What is compared | Also needs |
|---|---|---|
| `facts` | what the host page says, without name, addresses and boot time | `hosts:read` |
| `tags` | tags | `hosts:read` |
| `environment` | variables, by the name of the process or the path of the file | |
| `processes` | names of processes, with users and command lines | |
| `ssh` | settings and version of sshd | |
| `packages`, `services`, `listeners` | packages and versions, services and states, listening ports | `rpc:invoke` |

Packages, services and ports are not collected by themselves. **Read now** reads
them from the hosts, unless the [policy](../host-inventory.md#policy) is `disabled`. A host that
cannot be read keeps its last list. A list stops at 5,000 packages, or 20,000
services or ports, and then says so.

| Status | Means |
|---|---|
| `different` | the values that could be compared differ |
| `missing` | at least one host is known not to have it |
| `hidden` (*Not compared*) | a value is masked for the caller on at least one host. Nothing more is said about the row, also when other hosts differ or do not have it: that would let a caller test guesses |
| `unknown` | fewer than two hosts have data on it, or the data may not be complete |
| `same` | the same on every host with data |

The page says how old the data of each host is, and warns when the times are
more than a day apart. The search looks at names, never at values. Long values
are cut; **Show whole values** has them. An export has at most 10,000 rows or
about 32 MiB.
