# File integrity (#466)

**Status: proposed.** Nothing is built. The owner's choices are under
[decisions](#decisions-for-the-owner).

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
- **Projects add paths** under *Settings → Data collection*, a host may add
  more: a file or a directory with what is below, patterns to leave out, a
  severity, and *content* or *owner and mode only*. The defaults can be turned
  off one by one. This needs `inventory:policy` and is audited. At most 50
  entries; not `/`, `/proc`, `/sys`, `/dev` or `/run`.
- A path that is not there is remembered as missing, so that
  `/etc/ld.so.preload` is reported when it appears.

## What is stored

Per file: path, type, SHA-256, size, owner and group (ids), mode, mtime and,
for a link, where it leads. **Never the content.** A link is not followed into
the list; the file behind a watched link is hashed too, so that a change
behind it counts.

**A hash can give a secret away**: who knows a configuration but for one short
password can try passwords until the hash fits. So of a file that not
everybody on the host can read, the server stores an HMAC of the hash with a
key per project that is sealed with the KEK, and neither the API nor the UI
shows it. Equal files on two hosts of a project still look equal, and a copy of
the database alone is no help. Of files that everyone can read, the plain
SHA-256 is stored and shown.

A changed hash, size, type, owner, mode or link target is a change. A new mtime
alone is none, except with *owner and mode only*, where it is a hint.

## How a change is found

A new method `hash_files` of **`sys-files-read`**: a list of paths and
patterns in, the fields above out, paged. The server sends the list, so a
new default needs no new plugin. No capability is added, content does not
leave the host, and only regular files are opened. It belongs to the kinds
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

One migration (number to be asked for): `host_files` (the accepted state),
`host_file_changes` (before, after, first and last seen, state `open`,
`accepted`, `undone` or `package`, by whom), `file_watch_paths`, the project's
key, the policy switch and the alert trigger. History is kept forever unless a
retention setting says otherwise.

Routes `.../hosts/{hid}/file-integrity`, `/files`, `/changes`, `/refresh` and
`/accept`; `.../inventory/file-changes` with `/accept`, and
`.../inventory/file-watch`. MCP: `get_host_file_integrity`,
`list_file_changes`, `refresh_host_file_integrity`.

View **File integrity** under *Security & network*: open changes with before
and after, history, watched files. Also a section of the host report.

## Steps

1. `hash_files`, storage, baseline, changes, the view of a host.
2. Package checksums: without them every update is noise.
3. Alert kind and the list of the project.
4. Own paths.

Tests: missing files, no permission, links (also in a circle and out of the
list), FIFOs, large files, a file that changes while it is read, accepting an
old state; built plugins on seven distributions with a real package update.

## Decisions for the owner

1. **Content?** **A (recommended): never stored**; the view shows that a file
   changed and links to *Files*. B: a diff for files that everyone can read, up
   to 64 KiB. More useful, but such files hold passwords by mistake too, and
   then the database has them. B can be added later.
2. **Who scans?** **A (recommended): `sys-files-read`**, which may read
   everything already. B: a new plugin with only the default paths as its scope.
   Cleaner to review, but projects could then add no path of their own, or the
   work is done twice.
3. **Own paths?** **A (recommended): any path**, by admins. B: only ready-made
   sets, such as nginx or Docker.
4. **Package updates?** **A (recommended): accepted by themselves**, kept in
   the history. B: everything is accepted by a person. Expect dozens of
   changes a host after an update.
5. **Is the alert on by default?** **A (recommended): yes, from high on.** B:
   off. A new user on a host then opens an alert, which is intended.
6. **Who accepts?** **A (recommended): operators and admins.** B: admins only.

One technical question: comparing with dpkg takes MD5 in the plugin, so the
small crate `md-5`, from the authors of the `sha2` that is in use. OK?
