# File integrity (#466)

**Status: built.** How to use it is in the
[host inventory](../inventory/changes.md#file-integrity). What the owner chose is
under [decisions](#decisions).

It answers: which critical configuration files of a host changed since
somebody last said they were fine, what changed about them, and was it a
package update? Linux first. It is one more inventory kind,
`file_integrity`, with its policy switch, status and *Collect now*.

It finds changes, not intruders. Root on the host can stop the agent or lie to
it, and what is changed and put back between two scans is not seen.

## Facts that shape the design

| Fact | Consequence |
|---|---|
| The files below are 23 (Alpine) to 81 (openSUSE) in containers, 145 kB at most. A server has more | Reading them every hour costs next to nothing. No clever scanning |
| `sys-files-read` is on every host and may read `/` | It can hash any path a project adds. A new plugin would not lower what the agent may read |
| `sys-pkg-linux` may run the package managers, which know the checksums of their configuration files | A package update can be told from a change by hand |
| A finding is one per host and check, so a second changed file would open no second alert | Changes are not findings; they get an alert kind of their own |
| The agent reports mtime, not ctime | mtime can be forged, so it is shown and never proves anything |

## Which files

**By default**, with the severity of a change:

| Severity | Files |
|---|---|
| critical | `/etc/ld.so.preload` |
| high | `/etc/{passwd,group,gshadow}`, `/etc/sudoers{,.d}`, `/etc/pam.conf`, `/etc/pam.d`, `/etc/security`, `/etc/nsswitch.conf`, `/etc/ssh/sshd_config{,.d}`, `/etc/ssh/ssh_config{,.d}`, `/etc/polkit-1` |
| medium | `/etc/shadow` (every new password changes it), `/etc/login.defs`, `/etc/{crontab,cron.*}`, `/etc/systemd/system`, `/etc/{profile,profile.d,bash.bashrc,bashrc,environment}`, the shell startup files of root, `/etc/ld.so.conf{,.d}`, `/etc/hosts`, `/etc/{sysctl,modprobe,modules-load}.d`, `/etc/sysctl.conf`, `/etc/udev/rules.d`, the repositories and keys of the package manager, `/etc/{selinux,apparmor.d,audit}`, `/etc/rsyslog.{conf,d}` |

- A change that lets other users write to the file is always high or more.
- Left out: `*.dpkg-*`, `*.rpmnew`, `*.rpmsave`, `*.pacnew`, `*.apk-new`,
  `*~`, `*.swp`, `/etc/passwd-` and the like, `/etc/cron.*/.placeholder`.
- **Projects add paths** under *Settings → Data collection*: a file or a directory with what is below, patterns to leave out, a
  severity, and *content* or *owner and mode only*. A list per host was left out:
  a path that does not exist on a host costs nothing. The defaults can be turned
  off one by one. This needs `inventory:policy` and is audited. At most 50
  entries; not `/`, `/proc`, `/sys`, `/dev` or `/run`.
- A path that is not there is remembered as missing, so that
  `/etc/ld.so.preload` is reported when it appears.

## What is stored

Per version: path, type, size, owner and group (ids), mode, mtime, where a link
leads, and what is known of the content.

**The content**, up to 256 KB a file, complete, so that any two versions can be
compared. The server computes the lines that differ when somebody asks; no
diff is stored anywhere, and none is made on the host.

**Never of password files and private keys.** The plugin decides this before
anything leaves the host: by name (`shadow`, `gshadow`, `master.passwd` and
their backups, whatever follows the name), and by content (a private key in
PEM, OpenSSH, PuTTY or age form, a line in the form of `/etc/shadow`, a password
hash). A link is judged by both its names. Of these only *that* they changed
is known.

**A hash can give a secret away**: who knows a file but for one short password
can try passwords until the hash fits. So the state of a file is compared by a
keyed hash (HMAC, key from the server's secret), and the plain SHA-256 is
returned only to who may read files, never of a private file.

The server asks a host only for contents that it does not have. So a host that
lies can claim the hash of a guess, and see from not being asked that the
content is known. A content therefore belongs to a project: hosts of other
projects learn nothing. Within one project this remains, for somebody with root
on one of its hosts.

**Who sees it.** Content and SHA-256 need `files:read`. Everybody else with
`inventory:read` sees that a file changed, and its owner, mode and size. No
alert, export, activity entry or MCP tool carries content.

**Storage.**

- One row per *change*, not per scan. A scan without a change writes the status.
- A content is one row, by hash, compressed, for all hosts of the project. 1 000
  hosts with the same 200 files have 200 contents. It is saved together with
  the version that has it, so the sweep cannot delete it in between.
- A file that changes every hour would add a version an hour, 8 760 a year. So
  of a file with more than 20 versions in 7 days only the first content of each
  UTC day is kept, with the accepted and the current one. The row of each change
  stays: what changed, not which lines. At 256 KB that is at most 90 MB a year
  for one file before compression.
- Versions are kept for ever. `inventory.file_versions_retention_days` ends
  that, for all but the accepted and the current one. Contents that no version
  has are deleted by the hourly sweep.

A changed hash, size, type, owner, mode or link target is a change. A new mtime
alone is none.

## How a change is found

Two new methods of **`sys-files-read`** 1.1.0. `hash_files`: a list of paths and
patterns in, the fields above out, paged. `file_contents`: the content of the
files that changed, which the server asks for next. The server sends the list,
so a new default needs no new plugin. No capability is added, and only regular
files are opened. It belongs to the kinds
collected at `inventory.access_interval_hours`.

**Delay:** up to an hour, plus 10 s for the alert; at once on connect and with
*Collect now*. The view and the rule say so.

**inotify: not now.** It would find a change in seconds, and one that is put
back. But it takes a part of the agent that runs all the time, misses what
happens while the agent is down, and root can stop it, so the scan stays
necessary anyway. Cheaper and first: ctime in the agent's `stat`, which shows
that a file was touched although everything else is as before.

## The baseline

- **Start:** the first complete scan. It opens no alert, and the view says
  *Baseline of 22 Dec, not reviewed*. Files that differ from their package's
  version are marked, as this is where a review starts.
- **Later:** a path that is added to the list joins silently, on each host at
  its next scan.
- **A change stays open** until it is accepted or undone. A file that is as
  before closes it as *undone*. A further change updates it and alerts again.
- **Accepting** makes the new state the baseline: one, several or all, with an
  optional note. The request names the state it accepts, so a file that has
  changed again since is refused. It is audited with user and paths. It takes
  a new permission `inventory:accept` (operators and admins). There is no MCP
  tool for it.
- **What was not read is not "removed".** No permission, a limit or a broken
  scan keeps the baseline and is reported as *not checked*.

**Package updates.** Only if something changed, the server asks
`sys-pkg-linux` (new method `config_checksums`, constant arguments) what the
package manager has for these files:

| | Command | Gives |
|---|---|---|
| dnf, zypper | `rpm -qa --configfiles --dump` (0.1 to 0.8 s) | SHA-256, mode, owner |
| apt | `dpkg-query -W -f '${Conffiles}'` | MD5, not mode or owner |
| pacman | `pacman -Qii` | modified or not |
| apk | `apk audit /etc` | what is modified |

If the file is what the package delivers, the change closes by itself as
*package update*, with the package's name, stays in the history and opens no
alert. On apt this holds only if owner and mode did not change. Files that
packages generate (`/etc/passwd`, unit links, much of `/etc/pam.d` on Debian)
have no checksum and stay open. Root can forge the package database: this
sorts out noise, it is no proof.

Programs and libraries, thousands of files, are not watched: the package
managers check those themselves (`rpm -V`, `dpkg --verify`). Running that on
demand would be a feature of its own.

## Alerts

One more rule kind in the [existing engine](alerts.md), `file_changed`: *A
watched file changed*, with a least severity (default high), on by default,
permission `inventory:read`. It is a **condition**: it ends when the change is
accepted or undone. The subject is host and path; more than 10 in one scan of a
host are one alert, "37 files changed". Changes are not findings, so
they are not in Security a second time.

Title and message name the path, the kind of change and the host, never a hash
or content. The message groups equal changes: "`/etc/sudoers` changed on 40
hosts".

## Several hosts

*Inventory → File changes* lists the open changes of the project. Changes with
the same path, the same kind and the same new state are **one row** with the
number of hosts, which opens to the hosts, and can be accepted for all of them.
A row on one host only stands out: 39 of 40 hosts changed alike, one did not.
Alerts stay one per host, as they begin and end per host.

## Next to the other audits

| Audit | It asks | So here |
|---|---|---|
| SSH audit | Is the configuration safe? Which keys are new? | `authorized_keys` is not watched: *New SSH key* reports it. `sshd_config` is, as nothing reports that it changed. Changed options of a known key are seen by neither |
| Autostart | Does a job or unit look dangerous? | The same files, another question. Jobs, units and startup files are medium here, under the rule's default, so only a dangerous one alerts, and once |
| Credential files (#478) | Who can read them? | Not watched, and #478 opens none of them. A project can add one |
| Network security (#477) | Who answers DNS? | `/etc/resolv.conf` is not watched: DHCP changes it all the time |
| Package audit (#451) | Which repositories are trusted? | A changed repository file is medium here |
| `sys-config-audit` | Are secrets in the text? | On demand; no overlap |

**One overlap is left:** a dangerous edit of `sudoers` or `sshd_config` can open
two alerts, "file changed" at once and the audit's finding, which says why it
is dangerous. Leaving the first out would hide edits that no rule knows, so
both stay, and the change shows the finding next to it.

The views link to each other, and a change links to *Files*, where reading the
content needs `files:read`.

## Limits, per host

2 000 files, 8 levels deep, 16 MiB a file (larger: owner, mode, size and mtime
only, and said), 64 MiB read, no new page after 75 s. The files are taken in
the order of the list, defaults first; what is left out makes the scan
incomplete and is named. 1 000 open changes are listed, the rest counted.

An unchanged scan writes only the status. 5 000 hosts with 200 files are a
million small rows. The load has to be measured on both databases before the
hourly default stays.

## Tables, API, view

Migration 000105: `host_files` (the accepted and the current version of each
file), `host_file_versions` (states and what became of each change),
`file_contents`, `file_watch`, the policy switch and the alert kind. Routes,
permissions and limits are in the
[host inventory](../inventory/changes.md#file-integrity).

## Decisions

By the owner, 2026-12-23:

1. **Content: kept**, up to 256 KB a version, except password files and private
   keys. The proposal was to store none.
2. **`sys-files-read` scans**, not a new plugin.
3. **Admins add any path**, at most 50 a project.
4. **What a package delivers is accepted by itself** and stays in the history.
5. **The alert is on by default**, for severity high and worse.
6. **Operators and admins accept.**

The crate `md-5` was allowed for the comparison with dpkg and turned out not to
be needed: the server compares.
