# Host inventory

Each Linux host's **environment** (every readable process's environment
variables, plus the variables in system and per-user environment and
shell startup files) and **command history** (shell and REPL history
files in every user's home directory) are collected by the
`sys-env-linux` and `sys-command-history-linux` system plugins and
stored on the server, so the host page shows them while the agent is
offline. Collection runs after every agent connect and on demand
("Collect now").

The host page has a view for each. **Environment** (under *System*) summarises the
latest snapshot and lists the processes and files it covers; pick one
to see its variables, and search across names, values, command lines
and paths:

![Environment view of a host: the snapshot summary, the list of processes, and one of them open with its variables](screenshots/host-environment.png)

**Command history** (under *Logs & plugins*) lists the recorded commands newest first, with the user,
shell and the history file each came from; the search matches
commands, paths and users:

![Command history view of a host: commands with user, shell, time and source file](screenshots/host-history.png)

Before the first collection each view says so and offers *Collect now*
([Environment](screenshots/host-environment-empty.png),
[Command history](screenshots/host-history-empty.png)).

A third kind, the [SSH audit](#ssh-audit), covers the host's sshd
configuration and SSH keys; a fourth, the [login timeline](#login-timeline),
its logins, failed logins, sudo and su; a fifth, [autostart](#autostart),
what starts by itself; a sixth, [containers](#containers), the containers
and images; a seventh, [credential files](#credential-files), who can get
at the files that tools keep credentials in; an eighth, [network
security](#network-security), what can be reached on it; a ninth, [updates and
package trust](#updates-and-package-trust), how far behind its packages
are; a tenth, [hardware](#hardware), the hardware, kernel modules and boot health; an
eleventh, [developer tools](#developer-tools), its language runtimes and tools;
a twelfth, [Git repositories](#git-repositories); a thirteenth, [file
integrity](#file-integrity), which important files changed; a fourteenth, its
[services](#services), which failed or keep restarting; a fifteenth, whether its
[backups](#backups) are there; a sixteenth, switched
off until you want it, the [machines on its networks](#machines-on-the-networks).
**Services**, **Backups**, **Containers**, **Updates & trust**, **Hardware**,
**Developer tools** and **Repositories** are under *System*, the others under
*Security & network*. **SSH** shows the findings, the settings sshd
runs with, the host keys, and who can log in with which key, each with its
last login. **Logins** shows a summary, what the timeline does not cover,
and the timeline itself, filtered by user, source, address, kind, result and
time. **Autostart** shows the findings, every entry with its file, user,
trigger and command, and what was not read. A value your role or the policy
hides is labelled *Hidden*. SSH keys and logins can be
[searched across hosts](#fleet-search-and-export).

![SSH view of a host: what could not be read, two findings, and the effective sshd settings with their value for root](screenshots/host-ssh.png)

![Logins view of a host: counts and last logins, the logs and times not covered, and the timeline of logins, sudo and failed attempts](screenshots/host-logins.png)

The inventory routinely contains credentials, so access is split into separate
permissions and every view is audited (#460). How the two collector
plugins page their data under the agent link's frame limit is written
up for plugin authors in [plugins/COLLECTORS.md](plugins/COLLECTORS.md).

## What is collected

**Environment** (`com.platypus.sys-env-linux`, methods `collect_env`
and `collect_env_files`):

- every process under `/proc` whose `environ` the agent can read: its
  variables, plus pid, parent pid, uid, gid, user name, name, command
  line, executable, working directory and start time. A process whose
  environment cannot be read is listed with the error. The snapshot
  records the agent's own pid;
- a process too large for one collection page (about 400 KB; Linux
  allows about 2 MB of command line and environment) is collected in
  full: the collector sends it in chunks over several pages and the
  server joins them before storing the snapshot (#521). If the
  sequence breaks off (the process exited or its pid was reused
  between pages, its command line was rewritten, or the page or 16 MiB
  limit below was reached) the process is kept with what arrived and
  marked incomplete (`cmdline_truncated` and `environment_truncated`
  on the process, or only `environment_truncated` when the command
  line was complete); the snapshot's `errors` say why and the
  processes after it are still collected. A variable whose name alone
  does not fit half a page is left out and counted in
  `omitted_variables`; a process whose executable and working directory
  alone do not fit a page is skipped. Each of these marks the snapshot
  truncated (#511);
- variables parsed from environment and shell startup files:
  `/etc/environment`, `/etc/environment.d/*.conf`, `/etc/profile`,
  `/etc/profile.d/*.sh`, `/etc/bash.bashrc`, the zsh files under `/etc`
  and `/etc/zsh`, and in each home directory `.profile`,
  `.bash_profile`, `.bash_login`, `.bashrc`, `.zshenv`, `.zprofile`,
  `.zshrc`, `.zlogin`, `.pam_environment` and
  `.config/environment.d/*.conf`. Files are read as text, never run:
  `KEY=value` lines (with `export`, `declare -x` or `typeset -x` in
  shell files) are taken literally, quotes stripped, nothing expanded.

**History** (`com.platypus.sys-command-history-linux`, method
`collect_history`): in each home directory (every account in
`/etc/passwd` with a home, wherever it is, service accounts such as
`postgres` in `/var/lib/postgresql` or `www-data` in `/var/www`
included; plus `/root` and every directory under `/home`) the files
`.bash_history`, `.zsh_history`, `.zhistory`, `.sh_history`,
`.ksh_history`, `.history`, fish's `fish_history` (under
`.local/share/fish` or `.config/fish`), `.python_history`,
`.mysql_history`, `.psql_history`, `.rediscli_history`,
`.redis_history`, `.node_repl_history`, `.sqlite_history`,
`.irb_history`, `.php_history`, `.scala_history`, `.ghci_history`,
`.csh_history` and `.tcsh_history`, and, in homes under `/home` and
`/root`, any other top-level file whose name contains `history` and
`.zsh_sessions/*history*`. A history file that exists but cannot be read
is not skipped silently: the Command history view's status lists it under
*Not collected* (a home whose files the agent was denied, a history
file that is a symlink out of the collector's scope such as one to
`/dev/null`, a file over the read limit), as does `warnings` in the
inventory status and in the *Collect now* response (#512). Formats:

| Format | Parsed as |
|---|---|
| bash | one command per line; a `#<unix time>` line before it gives its time (`HISTTIMEFORMAT`) |
| zsh | extended history (`: <time>:<elapsed>;<command>`, multi-line commands joined) when the file uses it, else one command per line. zsh's own encoding of letters beyond ASCII is undone (from plugin 1.1.1 on; what an older one stored damaged is corrected in place at the next collection) |
| fish | `- cmd:` entries with their `when:` time; escapes decoded |
| everything else | one command per line, no time |

Each entry records the user, the shell (the file's format), the file,
its place in the file and line number, the time when the file has
one, and the command. The server compares the order of a file's commands
with what it has stored: what a shell drops from the start of its file at
its size limit stays stored, what goes on is not stored again, and a
command entered twice is two rows (`entry_index` counts from the first
collection). When commands are removed elsewhere, as with bash's
`erasedups`, one without a time that is entered again is not told from
the one before.

Collection limits, per collection: 4 096 processes, 2 048 files,
16 MiB of environment data and 128 pages each for processes and files
(beyond that the snapshot is marked truncated, and a process cut off
by the limit is marked incomplete); 50 000 history entries; a single command over 64 KiB is cut
(the entry is marked truncated). A file larger than the agent's 4 MiB
read limit is skipped. Each page has 30 seconds on the agent and a whole
collection 2 minutes.

### macOS and Windows

The same two kinds, with collectors of their own that return the same
data: permissions, masking, policy, search and export are those above. They
are not installed by default: the *Environment* and *Command history* views
of such a host offer to install them.

> These collectors were **not tried on a real host** yet. Their parsers are
> tested on files that zsh, bash, fish and PowerShell wrote, and the plugins
> ran in the agent's runtime on Linux with stand-ins for `ps` and
> PowerShell. The [checklist](#checklist-for-a-real-host) is what is left.

| | macOS | Windows |
|---|---|---|
| Processes | All, with arguments and environment | Only the agent, with its environment |
| Variables from | `/etc/paths`, `/etc/paths.d`; `/etc/profile`, `/etc/zshrc` and the like; launchd jobs in `/Library` and `~/Library/LaunchAgents`; startup files of root and of each home in `/Users` | The registry: the machine, users who are logged in, accounts of services; PowerShell profiles in *Documents*, also in OneDrive |
| History of | zsh with `~/.zsh_sessions`, bash and the other files of Linux, PowerShell | PowerShell (PSReadLine), one file per program with a prompt |
| Runs | `/bin/ps`, three times per page | `powershell.exe`, one fixed script that only reads, once per page; nothing for the history |

What to expect less of:

- **macOS** hides the environment of the programs it protects; such a
  process says so. `ps` prints variables in one line, so where a value with
  spaces ends is a guess. A launchd job in the binary format that sets
  variables is named in the notes and not read. What `launchctl setenv` set
  is in no file.
- **Windows** has no command that shows the environment of another process.
  A user who is not logged in has no registry loaded. Values of users show
  `%NAME%` as it is stored. PSReadLine stores no times and leaves out lines
  with `password`, `asplaintext`, `token`, `apikey` or `secret`; `cmd.exe`
  keeps no history. Profiles outside `C:\Users` are not read.
- An agent that is not root, or not SYSTEM or an administrator, sees only
  its own user.

#### Checklist for a real host

On a Mac, then on Windows, with an agent as root or SYSTEM:

1. Open *Environment* on the host's page and install the offered plugin; the
   same in *Command history*.
2. In a new terminal (zsh; PowerShell on Windows) run `echo één 日本語`, then
   type a command over several lines: `for i in 1 2; do`, `echo $i`, `done`,
   or `1..2 | % {`, `$_`, `}`. Close the terminal.
3. *Collect now* in *Command history*. Both commands are there once, letters
   intact, the second one as one entry, with the right user.
4. *Collect now* again. The number of entries has not grown.
5. The status names nothing under *Not collected* that the agent should be
   able to read.
6. Set a variable: `export CHECK_TOKEN="a b"` in `~/.zshrc`, or `setx
   CHECK_TOKEN "a b"`. *Collect now* in *Environment*: *Files* has it, with
   the right user.
7. macOS: start `CHECK_TOKEN=1 sleep 600` with a `sleep` that is not
   Apple's (Homebrew's `gsleep`), collect, and look for it under
   *Processes*. Note how many processes have variables and whether those of
   other users do. Windows: the agent is the one process, with its `Path`.
8. Set the project's inventory policy to `masked`: `CHECK_TOKEN` reads
   `[redacted]`.
9. Note how long *Collect now* takes in *Environment*, and any message in
   the notes above the table.
10. Remove the variable, and write down the system's version and the result.

## SSH audit

`com.platypus.sys-ssh-audit-linux` (#444) collects on Linux:

- the sshd version, the configuration files with their mode, owner and
  hash, each explicit setting with its file and line (`Include` and
  `Match` followed), and the settings in effect for an ordinary user
  and for root;
- the public host keys, and the mode and owner of the private ones;
- per account in `/etc/passwd` or directory in `/home`: the authorized
  keys (type, size, SHA256 fingerprint, comment, options), the mode and
  owner of the home, `~/.ssh` and the private keys in it and whether
  those are encrypted, the number of `known_hosts` entries, and the
  hosts in `~/.ssh/config`.

**Private keys are never collected**: a private host key is only
stat'ed, and of a user's key file at most the first 512 bytes are read
on the host, to tell whether it is encrypted.

The server applies its rules to each collection and stores the findings
with the audit; new rules or a changed rule therefore show after the
host's next collection. Each finding has evidence (`file:line`, or
`user:path:line`, at most 20 places, the last line saying how many more
there are), a remediation and a confidence:

| Confidence | Meaning |
|---|---|
| `high` | `sshd -T`, or the file itself, says so |
| `medium` | worked out from the configuration files because `sshd -T` failed, or set in a `Match` block |
| `low` | as `medium`, and the value is an assumed default |

The algorithm rules run only on the output of `sshd -T`.

| Check (`ssh_audit.…`) | Severity |
|---|---|
| `permit_empty_passwords` | critical; medium while password login is off |
| `protocol_1` | critical |
| `root_password_login`, `strict_modes_off` | high |
| `config_file_permissions`, `private_key_in_config`, `weak_host_key`, `shared_host_key` | high |
| `host_private_key_permissions` | high; info if only a group may read it |
| `weak_authorized_key` | high |
| `authorized_keys_permissions`, `ssh_dir_permissions`, `private_key_permissions` | high; medium if only a group has the access |
| `password_authentication`, `hostbased_authentication`, `permit_user_environment`, `gateway_ports`, `login_grace_time_unlimited` | medium |
| `home_dir_permissions`, `unencrypted_private_key` | medium |
| `weak_ciphers`, `weak_kex`, `weak_macs`, `weak_signature_algorithms` | medium or low by algorithm (`weak_macs` also info) |
| `root_login` | medium; info when keys or forced commands only |
| `keyboard_interactive`, `max_auth_tries`, `permit_tunnel`, `x11_forwarding`, `log_level_quiet` | low |
| `cert_authority_without_principals`, `key_from_matches_everyone`, `key_sets_environment`, `unknown_key_option`, `invalid_key_lines` | low |
| `shared_authorized_key_users` (one key, several users of a host) | low |
| `shared_authorized_key_hosts` (one key, several hosts), `external_key_sources`, `root_key_unrestricted` | info |

`shared_host_key` and `shared_authorized_key_hosts` compare the host
with the last audit of the project's other hosts that are not archived.
They are computed when this host is collected, so the other host shows
the finding after its own next collection.

The findings are part of the *Security* findings: the host's latest
result, its check list and its badge, and the project's list and count.
All of them follow one rule:

- The audit counts only while the policy in effect for the host collects
  it automatically. With `ssh_audit` switched off, or mode `disabled`,
  its findings are left out and the security scan's `ssh.config` check
  shows as if there were no audit, even after a manual *Collect now*.
- An audit that counts replaces the findings of `ssh.config`, unless it
  is stale: collected more than 48 hours (twice the default interval of
  the environment) before the host's latest scan started. The findings of a
  stale audit are shown next to those of `ssh.config`, so none is hidden
  when the collector is removed or keeps failing. The 48 hours do not
  follow the collection intervals.
- A host that was never scanned shows its audit's findings in a result
  without a scan id or time; without findings it still reads as never
  scanned.

Stored scans do not change, a scan asked for by id is shown as it was,
and the audit itself, with its collection time, always stays readable on
its own route. Reading the findings needs `hosts:read`; evidence never
holds a command.

| Route (`/api/v1/projects/{pid}/…`) | Permission |
|---|---|
| `GET hosts/{hid}/ssh-audit` (`limit`, `cursor`: accounts) | `inventory:read` |
| `GET hosts/{hid}/ssh-keys` (`kind=authorized\|host`, `user`, `limit`, `cursor`) | `inventory:read` |
| `POST hosts/{hid}/ssh-audit/refresh` | `inventory:refresh` |
| `GET inventory/ssh-keys/search` (`fingerprint`, `comment`, `kind`, `limit`, `cursor`; all optional) | `inventory:read` |

Pages hold 50 rows by default, at most 200; pass `next_cursor` as
`cursor`. The configuration, findings and warnings come with the first
page of accounts. The value of every option before an authorized key
(`command=`, `from=`, …) and of the sshd settings `ForceCommand`,
`AuthorizedKeysCommand`, `AuthorizedPrincipalsCommand`, `Subsystem` and
`SetEnv` is masked without `inventory:secrets`; a `masked` policy masks
the secrets in them for everyone.

Limits per collection: 2 000 authorized keys an account and 20 000 a
host, 512 KiB of other data an account, 16 MiB a host, 400 pages, and no
new page after 75 seconds. After an account's limit the collection goes
on with the next account. Whatever a limit leaves out is reported:
`incomplete`, `incomplete_reasons`, `missing_users` (the first 1 000
names; `missing_users_total` counts all) and `incomplete` on the account.

If the collector is not on the host (another operating system, or a
server whose plugin bundle does not have it), the kind's status has
`collector_missing: true`, *Collect now* answers `409`, and everything
else works as before.

## Login timeline

`com.platypus.sys-logins-linux` (#445) collects a Linux host's logins,
logouts, failed logins, sudo, su, boots and shutdowns, as the kind
`auth_events`, from:

| Source | Has |
|---|---|
| `wtmp` | logins, logouts, boots, shutdowns |
| `btmp` | failed logins |
| `journal` | what sshd, sudo and su logged |
| `auth_log` (`/var/log/auth.log`, `/var/log/secure`) | the same, for the time the journal does not cover |
| `utmp` | who is logged in now; shown in the summary, not in the timeline |

Rotated files are read too. Only parsed fields are stored, never a line
of a log. systemd's newer `wtmpdb` is not read. The details are in
[COLLECTORS.md](plugins/COLLECTORS.md#example-logs-read-backwards).

### What is stored and for how long

The first collection of a host goes 30 days back. Later ones read from
65 minutes before the newest event stored, for records written late, and
store only what is new. Events are **kept forever**, without a limit per
host, unless an admin sets one ([Storage lifecycle](#storage-lifecycle)):
a host with sshd open to the internet can add tens of thousands of
failed logins a day.

Times are those of the host's clock. An event with a time in the future
is stored, and does not keep later ones from being collected.

A collection reads at most 50 000 events of a log, the newest first (and
as many again for each older gap), 400 pages a log, and asks for no
further page after 75 seconds. Each log has its share of that time, so a
flood of failed logins leaves some for the others. What a limit, or an
error, left out becomes a **gap**: the next collections go on where the
last one stopped, the newest gap first. If that place cannot be found
again (the log was rotated away), or there are more than eight gaps in a
log (the two oldest are then joined into one), the gap stays for good.
When sshd's log has more than fits, what is left is read once more without
failed logins, before any gap is filled: successful logins and sudo come
first. This needs version 1.1.0 of the collector. Open gaps are in the status' `warnings` and in `coverage`.

### Coverage

`coverage`, with the first page of a host's timeline, its summary and a
refresh, says since when the timeline is complete:

- `complete_from_unix` to `complete_to_unix`: every event that the logs
  had is stored. Absent when a log did not say how far back it goes, for
  example because the agent may read only part of the journal. It is
  after every gap, after what the retention settings deleted, and not
  before a log's oldest record. A log that is empty counts as complete
  since it was first found empty.
- `sources`: per file or journal, whether it could be read, why not, and
  the same per log. A log that was never readable is listed here and
  does not count above: on a host without `btmp` the failed logins come
  from the journal alone.
- `gaps`, with `open: true` when the next collection goes on there.

Two things cannot be seen: a file missing between two dated ones, and
records an intruder removed.

### One event in two logs

sshd writes a login to `wtmp` and to the journal. Such records are shown
as one event with both in `sources`. The rule: the same host, kind, user
and address (for sudo and su also the target user and the command), from
different sources, at most 5 seconds apart. The nearest in time is
taken, and a record stands for one of another source, or for as many as
it counts (`count`, for "message repeated 5 times").

The rule is applied once, when a record is stored: the later one to
arrive is marked as a duplicate of the first, and both are kept. Paging
therefore never repeats or skips an event while others are added. The
`source` filter lists every record of that log, with `duplicate_of` on
those that are part of another event. Where a log spells the user or the
address in another way (a truncated name in `wtmp`), both show.

`session` on a login says when it ended and how: `logout` (the next
record of its terminal in `wtmp`), `session_closed` (by the same sshd
process), or `boot` or `shutdown` when the machine went down first. It is
absent while the session is open, and when the terminal was used again
without a logout.

### Names that may be passwords

People type their password where the user name goes, and sshd logs it. A
name in a failed attempt (`login_failed`, `invalid_user`,
`login_denied`, `max_attempts`, `disconnect`, `pam_auth_failed`) that is
not known to be an account on the host reads `[redacted]`, with
`user_hidden: true`, for a caller without `inventory:secrets`. Such a
caller cannot find it with the `user` filter either; the summary only
counts it (`hidden_name_failures`). Accounts from LDAP or SSSD are not in
`/etc/passwd`, so their failed logins are hidden too. Names in every
other kind of event are accounts and are always shown. A user searched
for is not written to the activity log, only `user_query`.

sudo and su commands follow the command history: whoever holds
`inventory:history` sees them as recorded, and a `masked` policy masks
the secrets in them for everyone.

### API

| Route (`/api/v1/projects/{pid}/…`) | Permission |
|---|---|
| `GET hosts/{hid}/auth-events` (filters, `limit`, `cursor`) | `inventory:history` |
| `GET hosts/{hid}/auth-events/summary` (`days`: 30 by default, at most 365) | `inventory:history` |
| `POST hosts/{hid}/auth-events/refresh` | `inventory:refresh` |
| `GET inventory/auth-events/search` (filters, `host`, `fingerprint`, `limit`, `cursor`) | `inventory:history` |
| `GET inventory/auth-events/export` (as search, `format=csv\|json`) | `inventory:history` |

Filters: `kind`, `result` (`success` or `failure`), `user`, `remote` (an
address, or a host name) and `source` match exactly; `since` and `until`
are unix seconds, inclusive. Pages hold 50 events by default, at most
200, newest first; pass `next_cursor` as `cursor`. An export returns up
to 10 000 rows; `X-Inventory-Truncated: true` says that there are more,
and `X-Inventory-Next-Cursor` goes on from there. Search and export leave
out archived hosts.

The summary has the events per day (UTC) and kind, the ten addresses and
the ten names with the most failed logins, who was logged in at the last
collection (`sessions`, at most 500, `null` when not known), the last
login of up to 100 users, and `coverage`.

An authorized key in the [SSH audit's](#ssh-audit) key lists has
`last_login`, for callers who also hold `inventory:history`: when it last
logged someone in on that host (`host_us`) and in the project
(`project_us`). Neither is there when no stored event has the key's
fingerprint, which sshd logs from `LogLevel INFO` on; check the coverage
before calling a key unused.

Without the collector on the host, everything behaves as for the
[SSH audit](#ssh-audit): `collector_missing: true`, and `409` for
*Collect now*.

## Autostart

`com.platypus.sys-autostart-linux` (#443) collects what starts by itself
on a Linux host, and what sudo allows, as the kind `autostart`. It is
installed on every Linux host.

| Kind | Read from |
|---|---|
| `cron` | `/etc/crontab`, `/etc/cron.d`, each user's crontab, `/etc/cron.{hourly,daily,weekly,monthly}`, `/etc/anacrontab` |
| `at` | the queues in `/var/spool/cron/atjobs` and `/var/spool/at` |
| `systemd` | unit files and drop-ins of services, timers, sockets and paths, of the system and of users |
| `init` | `/etc/rc.local`, `/etc/init.d` with the links in `/etc/rc?.d` |
| `preload` | `/etc/ld.so.preload`: libraries that glibc loads into every program |
| `shell` | the startup files of bash and zsh and of X sessions, in `/etc` and in each home |
| `ssh` | `/etc/ssh/sshrc`, `~/.ssh/rc` |
| `desktop` | `/etc/xdg/autostart`, `~/.config/autostart` |
| `sudo` | `/etc/sudoers`, `/etc/sudoers.d` |

**The text of scripts and startup files stays on the host.** Of `shell`,
`init` and `ssh` entries and of the scripts in `cron.daily` and the like
the server gets the path, owner, mode, time and size, and the numbers of
the lines that look suspicious, with the reason. The view links to the
file in *Files*, where reading it needs `files:read` as always. Left out
too: the environment saved with an at job, `Environment=` of units,
variables in crontabs, and the values of sudoers `Defaults`. A line that
cannot be parsed is reported by its number.

A systemd unit is listed when something starts it or when it is not from
a package directory. Units from packages that nothing starts, masked
units, and init scripts that a unit replaces are only counted (`counts`).

**Not looked at**: PAM, udev rules, kernel modules,
`inittab`, transient systemd units, and the hooks of package managers,
network managers and git. No finding is no proof that nothing is hidden
there. The security scan compares the kernel's lists of processes and
modules (its `integrity` checks) and reports what is missing from one of
them; what hides from all of them stays hidden.

*Services* and *Scheduled tasks* stay as they are: they ask the host now,
and Services can start and stop units. Autostart is as of the last
collection and works while the host is offline. The views link to each
other.

| Check (`autostart.…`) | Severity |
|---|---|
| `reverse_shell` | critical |
| `writable_by_everyone`, `owned_by_other` | high |
| `download_and_run`, `encoded_command`, `runs_from_temp`, `preload` | high |
| `sudo_all_without_password`, `sudo_everyone` | high |
| `writable_by_group`, `root_runs_from_home`, `hidden_path`, `sudo_no_authentication` | medium |
| `sudo_command_without_password`, `sudo_negated_command` | low |
| `other` (a flag of a collector newer than the server) | low |

What was read from the text of a command or script has the confidence
`medium`: it may do something else than it seems. `/etc/cron.d/platypus-agent`,
which downloads and starts the agent, is `info` for that. `owned_by_other`
needs an agent that reports who owns a file; `owners_missing` says when
it does not.

The findings are part of the *Security* findings by the same rules as
those of the [SSH audit](#ssh-audit): only while the policy collects the
kind automatically, and a new one can open an
[alert](alerts.md). They replace no check of the security scan. Evidence
is places, never a command.

| Route (`/api/v1/projects/{pid}/…`) | Permission |
|---|---|
| `GET hosts/{hid}/autostart` (findings, counts, warnings) | `inventory:read` |
| `GET hosts/{hid}/autostart/entries` (`kind`, repeatable; `scope`, `user`, `flag`, `flagged=true`, `q`, `limit`, `cursor`) | `inventory:read` |
| `POST hosts/{hid}/autostart/refresh` | `inventory:refresh` |

Pages hold 50 entries by default, at most 200. Every command is masked
without `inventory:secrets`; a `masked` policy masks the secrets in them
for everyone. While anything is masked, `q` looks at names, paths and
users only (`commands_searched: false`), so a search cannot be used to
guess a hidden command. There is no search over the hosts of a project.

Limits per collection: 20 000 entries, 2 000 from one user's own files,
2 000 warnings, 32 MiB, 400 pages, and no new page after 75 seconds.
Whatever a limit or an unreadable file leaves out is in
`incomplete_reasons` and `warnings`; the rest is still collected.
Without the collector on the host, everything behaves as for the
[SSH audit](#ssh-audit).

## Containers

`com.platypus.sys-containers-linux` (#446) collects the containers and
images on a Linux host as the kind `containers`. It is
installed on every Linux host.

| Runtime | Asked with | Tested with |
|---|---|---|
| Docker | `docker`, over `/var/run/docker.sock` | 29.10 |
| Podman | `podman` | 4.9 |
| containerd and CRI-O in Kubernetes | `crictl` | containerd 2.4; CRI-O not |

Each runtime has a `status`: `ok`, `missing` (its command is not
installed, or leads to another in this list), `stopped` (nothing answers,
or it is not asked because that could start it), `denied` (the agent's user may
not ask) or `error`, with a `message`. All but `ok` and `missing` make the
collection `incomplete`, so an empty list is never taken for a host
without containers. The rows are those of the last collection: when a
runtime does not answer, its containers are gone from the list and the
reason is there instead.

**Dropped on the host**: environment variables, their names too, health
checks, log options, and the values of labels except the Compose project
and service and the Kubernetes pod. Registry settings and credentials are
not asked for.

**Not covered**: containers that other users run without root (Docker or
Podman), containerd outside Kubernetes (`nerdctl`), LXC, and a `crictl`
outside `/usr/bin` and `/usr/local/bin` such as that of RKE2. `crictl`
finds a socket in an unusual place only through `/etc/crictl.yaml`; a host
that has `crictl` but no container service is reported as `stopped`.
`podman` creates its storage directories where it was never used.

### Collecting starts nothing

After `systemctl stop docker`, systemd usually still listens on Docker's
socket and starts Docker for whoever connects, and with it every container
that restarts always. So the collector looks first, before every command:

| Command | Runs when |
|---|---|
| `docker` | `/run/docker.pid`, or `/var/snap/docker/current/run/docker.pid`, names a running process called `dockerd` |
| `podman` | always: it asks no service, so `podman.socket` does not matter |
| `crictl` | `/etc/crictl.yaml` has a `runtime-endpoint` other than cri-dockerd's, or there is no `/run/cri-dockerd.sock` |

Otherwise only `--version` runs, which connects to nothing. A Docker that
is not asked is `stopped`, and the message says which files were looked at
and what was wrong with each. **A Docker that runs with another
`--pidfile` is reported so too**: its containers are not listed. `crictl`
is held back because without a configured endpoint it tries containerd,
CRI-O and then cri-dockerd, whose `cri-docker.socket` works like Docker's
and which asks Docker; it is `missing` then, as Docker's own list has those
containers. containerd and CRI-O come without such a socket. The place of
the snap's PID file is not verified on a real host.

### What the collector may run

It may read the files above and nothing else, and has `exec` on `docker`,
`podman` and `crictl`. It runs them
only to read (`--version`, `info`, `version`, `ps`, `inspect`, `image ls`,
`image inspect`, `images`); the arguments are constants in the plugin,
followed at most by IDs, which must be 64 hex digits. Neither a caller nor
anything collected can become another argument.

The agent checks which command a plugin runs, not its arguments. Whoever
may run these commands controls the runtime, and can start a container
that owns the host. What that is worth depends on the agent's user:

| The agent runs as | It sees | The capability is worth |
|---|---|---|
| root | all containers of Docker, root's of Podman, Kubernetes' | root, which the agent is anyway |
| a user in the `docker` group | Docker's; its own of Podman | root on the host |
| another user | its own of Podman, reported as incomplete; Docker is `denied` | that user |

The collection can be switched off with the policy (`collect.containers`,
or mode `disabled`). That does not take the plugin or its capability away.

### Findings

| Check (`containers.…`) | Severity |
|---|---|
| `docker_api_without_tls` | critical |
| `privileged`, `runtime_socket` | high |
| `sensitive_mount` | high when writable, medium below such a directory or when only readable |
| `dangerous_capability` | high for `ALL`, `SYS_ADMIN`, `SYS_MODULE`, `SYS_RAWIO`, else medium |
| `host_pid`, `host_network`, `confinement_off` | medium |
| `host_device` | medium for disks and memory, else low |
| `host_ipc`, `net_admin` | low |

One level lower when the container does not run. Root inside the
container, a writable root file system, named volumes and the missing
seccomp profile of Kubernetes are shown, not judged. The findings are part
of the *Security* findings by the same rules as those of the
[SSH audit](#ssh-audit).

| Route (`/api/v1/projects/{pid}/…`) | Permission |
|---|---|
| `GET hosts/{hid}/containers` (runtimes, findings, counts, warnings) | `inventory:read` |
| `GET hosts/{hid}/containers/list` (`runtime`, `state`, `flag`, `flagged=true`, `q`, `limit`, `cursor`) | `inventory:read` |
| `GET hosts/{hid}/containers/images` (`runtime`, `use`: `used`, `unused` or `dangling`, `q`, `limit`, `cursor`) | `inventory:read` |
| `POST hosts/{hid}/containers/refresh` | `inventory:refresh` |

Pages hold 50 rows by default, at most 200. Commands are masked as in
[autostart](#autostart), and masked ones are not searched.

Limits per collection: 5 000 containers, 5 000 images, 2 000 warnings,
32 MiB, 400 pages, and no new page after 75 seconds; 10 seconds and 8 MiB
for one command. What a limit leaves out is in `incomplete_reasons`, and
one container that cannot be inspected is a warning beside the others.

## Credential files

`com.platypus.sys-credential-files-linux` (#478) looks for the files that
tools keep credentials in, as the kind `credential_files`, and says who can
read or change them. It is installed on every Linux host.

**No credential file is opened.** The collector reads `/etc/passwd`; of
everything else it asks only for owner, mode, size and time. A credential is
recognised by its path, so whether one is really in the file, and still
works, is not known. The agent has no capability for that alone: `fs.read`
on these paths would allow opening them.

| Kind | In each home | Of the system |
|---|---|---|
| `cloud` | AWS, Azure, Google Cloud, Alibaba Cloud, doctl, rclone, s3cmd, boto | |
| `cluster` | `.kube/config`, Vault, Terraform | `/etc/kubernetes`, k3s |
| `registry` | Docker, Podman, npm, PyPI, Cargo, RubyGems, Composer, Maven, Gradle | the kubelet's `config.json` |
| `git` | `.git-credentials`, `.netrc`, `gh`, `glab` | |
| `database` | `.pgpass`, `.my.cnf`, `.mylogin.cnf` | `/etc/mysql/debian.cnf` |
| `gpg` | private keys in `.gnupg` | |
| `mail` | `.msmtprc` | Postfix, Exim |
| `tls_key` | | `/etc/ssl/private`, `/etc/pki/tls/private`, Let's Encrypt |
| `network` | | WireGuard, OpenVPN, NetworkManager, IPsec, PPP, `/etc/krb5.keytab` |
| `env_file` | `.env` and `.env.{local,prod,production,staging,dev,development,test}` in the home and in the directories directly in it | the same in `/srv`, `/opt` and `/var/www` |

Every path is in the plugin's
[manifest](../examples/plugins/system/sys-credential-files-linux/plugin.yaml):
each file by its name, and each directory on the way to one, without what is
below it. Empty files are counted, not listed. A file whose name does not
say for sure that it holds a credential, such as `.npmrc`, has `certain:
false`.

| Check (`credential_files.…`) | Severity |
|---|---|
| `readable_by_everyone` | high; medium when not `certain` |
| `writable_by_everyone` (the file, or a directory above it without the sticky bit) | high |
| `owned_by_other` (in a home, by neither its user nor root) | high |
| `writable_by_group` | medium |
| `readable_by_group` | medium; low for the group of a service (gid under 1000) |
| `owner_has_no_account` (no account in `/etc/passwd` has the uid) | medium |
| `protected_by_directory_only` (open to everyone in a closed directory; only for files that are `certain`) | low |

A file open to everyone in a closed directory cannot be reached, so the
mode of every directory above counts; where one of them is not known, the
confidence is medium. A group counts when it is neither root's nor the
owner's own. The findings are part of the *Security* findings by the same
rules as those of the [SSH audit](#ssh-audit).

**Next to the other audits**: `sys-config-audit` opens files and searches
them for secrets, when asked to; this one says who can get at them, every
day. SSH keys are in the [SSH audit](#ssh-audit).

**Not covered**: other names and places, `.env` files further down, access
control lists, files in containers, keyrings, instance metadata, and the
home of an account whose home is `/`.

| Route (`/api/v1/projects/{pid}/…`) | Permission |
|---|---|
| `GET hosts/{hid}/credential-files` (findings, counts, warnings) | `inventory:read` |
| `GET hosts/{hid}/credential-files/files` (`type`, `user`, `flag`, `flagged=true`, `q`, `limit`, `cursor`) | `inventory:read` |
| `POST hosts/{hid}/credential-files/refresh` | `inventory:refresh` |

Pages hold 50 rows by default, at most 200. Nothing is masked, as there is
no secret in it. Limits per collection: 20 000 files, 500 of one account,
1 000 entries of one directory, 2 000 warnings, 32 MiB, 400 pages, and no
new page after 75 seconds.

## Network security

`com.platypus.sys-net-security-linux` (#477) collects, as the kind
`network_security`, what can be reached on a host, what filters it, who
answers its DNS questions, and its TLS certificates. It is installed on every
Linux host.

**Nothing is scanned, looked up or connected to.** The collector reads files
and `/proc`; every path is in its
[manifest](../examples/plugins/system/sys-net-security-linux/plugin.yaml).

| Type | What | From |
|---|---|---|
| `listener` | TCP sockets that listen and UDP sockets without a peer: address, port, who reaches the address (`scope`), programs with their user and systemd service but not their arguments, and what usually has the port | `/proc/net`, `/proc/<pid>/{fd,status,cgroup}` |
| `firewall` | per address family, what happens to what comes in and no rule allows: `default_deny`, `partial`, `open`, `no_tool` or `unknown` | `nft` and `iptables-save`, through the method `firewall_state` of `sys-firewall-linux` |
| `resolver`, `resolver_file`, `setting` | the servers asked, the files that say so and who can write to them, search domains, DNSSEC and DNS over TLS; what systemd-resolved asks when `resolv.conf` leads to it | `/etc/resolv.conf`, `/run/systemd/resolve/resolv.conf`, `/etc/systemd/resolved.conf` and `.d` |
| `certificate` | subject, names, issuer, validity, key and signature | the first certificate of each `.pem`, `.crt` and `.cer` file in `/etc/ssl`, `/etc/ssl/certs`, `/etc/pki/tls/certs`, `/etc/nginx/{ssl,certs}`, `/etc/{apache2,httpd}/ssl` and `/etc/haproxy/certs`, of each `.crt` in `/etc/kubernetes/pki`, and of each name in `/etc/letsencrypt/live` |

A `.pem` file may hold a private key next to the certificate. The collector
reads such a file but sends only the first certificate; the server keeps
what the table says, not the certificate. The system's list of trusted
authorities is counted, not listed.

| Check (`network_security.…`) | Severity |
|---|---|
| `data_service_exposed` (the port of the Docker API, Redis, Memcached, MongoDB, Elasticsearch, etcd, CouchDB, ZooKeeper or the read-only kubelet) | high; medium behind `default_deny` |
| `database_exposed` (MySQL, PostgreSQL, SQL Server, Oracle, Cassandra) | medium; low behind `default_deny` |
| `cleartext_service_exposed` (Telnet, FTP, TFTP, rsh, rlogin, rexec) | medium; low behind `default_deny` |
| `no_firewall` (nothing is dropped, and something listens for others) | medium |
| `ipv6_not_filtered` (`default_deny` for IPv4 only, with a public IPv6 address) | medium |
| `firewall_allows_the_rest` (`partial`, and something listens for others) | low |
| `certificate_expired` | medium |
| `certificate_expires_soon` (under a quarter of its lifetime left, and at most 30 days) | low; medium from 14 days |
| `weak_certificate` (RSA under 2048 bits, or signed with MD5 or SHA-1 by another) | medium |
| `resolver_file_writable` (by every user) | high |
| `resolver_unknown` (a public server that is not a well-known one) | low |

*Exposed* is a listener on every address, a public or a private one. A port
says what usually runs there, so these have confidence medium. What Docker
publishes does not pass the rules for what comes in, so `default_deny` does
not lower it. The expiry is judged at each collection. The findings are part
of the *Security* findings by the same rules as those of the
[SSH audit](#ssh-audit).

**Not covered**: a firewall outside the host, such as a security group;
whether a rule allows one port; other network namespaces, so what runs in a
container without a published port; rules of iptables-legacy where
`iptables-save` is the nftables variant; certificates in other places, in
binary form or in Java and PKCS #12 stores, and whether one is in use.
Without root the programs are not known, and neither is the firewall.

| Route (`/api/v1/projects/{pid}/…`) | Permission |
|---|---|
| `GET hosts/{hid}/network-security` (findings, counts, warnings) | `inventory:read` |
| `GET hosts/{hid}/network-security/items` (`type`, `flag`, `flagged=true`, `q`, `limit`, `cursor`) | `inventory:read` |
| `POST hosts/{hid}/network-security/refresh` | `inventory:refresh` |

Pages hold 50 rows by default, at most 200. Limits per collection: 5 000
items, 2 000 listeners, 50 resolvers of one file, 1 000 entries of one
directory, 50 000 open files looked at for the programs, files of 256 KiB,
2 000 warnings, 32 MiB, 400 pages, and no new page after 75 seconds.

## Updates and package trust

`com.platypus.sys-pkg-audit-linux` (#451) collects, as the kind
`package_audit`, how far behind a host's packages are, how old that answer is,
and whom its package manager trusts. It is installed on every Linux host and
knows apt, dnf, yum, zypper, pacman and apk.

**Nothing is refreshed, installed or connected to.** So the numbers are as old
as the package lists of the host, and the view says how old. The collector
reads files; every path is in its
[manifest](../examples/plugins/system/sys-pkg-audit-linux/plugin.yaml). What
the package manager says comes from the method `pending_updates` of
`sys-pkg-linux` 1.2.0 or later. Without it the updates are *not known* and the
rest is kept.

| Type | What |
|---|---|
| `updates` | how many updates and security updates are pending, and when the lists were refreshed, by the oldest one in use |
| `automatic_updates` | whether the host installs updates by itself (`on`), only looks for them (`lists_only`), neither (`off`) or `not_known`, with the settings that say so |
| `restart` | `needed` if the system asks for it or a newer kernel is installed than the one that runs, `not_needed`, or `not_known` as in a container |
| `update` | package, installed and available version, repository, whether it fixes a security flaw (`yes`, `no`, `not_marked`), severity and advisory where the distribution says so |
| `patch` | with zypper, the security patches |
| `repository` | name, addresses, whether it is in use, whether what comes from it must be signed, and the keys it is limited to. A login in an address stays on the host; only that there is one is reported |
| `key` | a trusted public key: fingerprint, name, file, and whether it counts for every repository. The server computes the fingerprint and does not keep the key |
| `file` | a repository or key file that others than root can change |
| `file_check` | the last [check of installed files](#changed-programs-and-libraries): when, how many differ, how many could not be read |
| `changed_file` | a program or library that differed then, the first 200 |

**Not known is not none.** A number that is not known is absent from the API
and the view says *Not known* with the reason:

| | Security updates |
|---|---|
| apt | those from a suite that ends in `-security`; updates of other vendors' repositories are *not marked* |
| dnf, yum | from the advisories; a repository without any is *not marked*. yum on RHEL 7 does not say |
| zypper | the patches of the category `security` |
| pacman, apk | never known, as they do not mark them, unless no update is pending |

| Check (`package_audit.…`) | Severity |
|---|---|
| `repository_writable` (others than root can change a repository or key file) | high |
| `repository_not_signed` (a repository in use whose packages are not checked) | high over plain HTTP; medium otherwise |
| `security_updates_pending` | medium |
| `lists_outdated` | low from 7 days; medium from 30 days |
| `restart_needed` | medium |
| `repository_over_http` (signed, but over plain HTTP) | low |
| `files_changed` (programs or libraries differ from their package, as of the last check) | medium |

No automatic updates and a key for every repository are shown, not judged.
The findings are part of the *Security* findings by the same rules as those
of the [SSH audit](#ssh-audit).

### Changed programs and libraries

**Check files** has the package manager compare every installed file with the
checksum in its database (`dpkg --verify`, `rpm -Va`, `pacman -Qkk`,
`apk audit --system`). That reads all of them, so it is not part of the
collection: it runs only when someone asks. It took under 5 seconds on small
hosts and 26 seconds on one with 838 packages.

- Only changed **content** below `bin`, `sbin`, `lib*`, `opt` and `boot`
  counts. Configuration, documentation, modes, times and missing files do not.
- The usual cause is harmless: a customised image, or software that patches
  files of packages. So the finding is medium and opens no alert.
- The result stays, with its age, until the next check; a collection does not
  change it. A check that fails or takes over 80 seconds stores nothing, so
  only a check without changes ends the finding.
- An agent that does not run as root cannot read every file. How many it could
  not read is shown.
- **No change is no proof**: whoever is root can change the package database
  too. Files that no package installed are not looked at.

It needs `sys-pkg-linux` 1.2.0 or later. An [inspection](inspections.md#checks)
can judge the last check with `changed_files`.

**Not covered**: what was published after the lists were refreshed; known
vulnerabilities (CVE) by version; services that still run an old library;
Snap, Flatpak, pip, npm and container images; whether the release still gets
updates; keys that were revoked or have expired.

| Route (`/api/v1/projects/{pid}/…`) | Permission |
|---|---|
| `GET hosts/{hid}/package-audit` (findings, counts, warnings) | `inventory:read` |
| `GET hosts/{hid}/package-audit/items` (`type`, `flag`, `flagged=true`, `q`, `limit`, `cursor`) | `inventory:read` |
| `POST hosts/{hid}/package-audit/refresh` | `inventory:refresh` |
| `POST hosts/{hid}/package-audit/check-files` | `inventory:refresh` |

Pages hold 50 rows by default, at most 200. Limits per collection: 5 000
items, 2 000 updates (all are counted), 500 repositories, 500 keys, 2 000
warnings, 32 MiB, and no new page after 75 seconds. The package manager has
until 10 seconds before the end of the collection, at most 90 seconds.

## Network

The Network view shows what a host listens on **now**, and on Linux the
process behind each port with its user, systemd service and container
(#447). It is read from the host each time and not stored, so there is no
policy switch and nothing to see while the host is offline.

![Network view of a host: each open port with its process, user, service and container](screenshots/host-network.png)

- One row per protocol, address and port. Of processes that share a socket,
  those whose parent does not have it are listed, at most 5: the master of
  nginx, not its workers. `processes` counts all.
- **Reachable on** says what the socket is bound to. The firewall is not
  considered.
- A UDP socket is listed when it has no peer, as `ss -lu` does. That includes
  the short-lived ones of clients: **UDP client** (`client_port`) marks a port
  from the range that the kernel gives out
  (`/proc/sys/net/ipv4/ip_local_port_range`) when a process has it. A service
  set to a port in that range is marked too.
- **Login session** instead of a service: someone started it by hand.
- The port that Docker publishes belongs to `docker-proxy`; the container is
  found by its port in the last [container collection](#containers).
- Command lines follow the host's [policy](#policy): `masked` masks secrets.
- **Not found**: no process that the agent can see has the socket. As another
  user than root it sees only its own; the view says how many processes it
  could not look into.

`GET hosts/{hid}/listeners` (`port`, `exposure`: `loopback`, `any`,
`address`) needs `rpc:invoke`, the names of containers `inventory:read` too.

The plugin is `com.platypus.sys-net-linux` from 1.1.0 on. An older one, and
those of macOS and Windows, list the ports without processes
(`owners_supported` is false). It looks at 50 000 open files at most, first
at the lowest 256 of every process; `owners_limited` says when it stopped
there. A host with 1 000 processes and 210 000 open files took 9 seconds.

**Not covered**: sockets in other network namespaces, such as the ports a
container does not publish; ports that only the firewall forwards (Docker
without `userland-proxy`, Kubernetes NodePort); Unix and raw sockets.

## Hardware

`com.platypus.sys-hardware-linux` (#449) collects what the host is made of,
its kernel modules, and whether hardware and kernel are in order, as the kind
`hardware`. It is installed on every Linux host. It reads files, most of them
under `/proc` and `/sys`, and asks disks how they are with one command, see
[disk health](#disk-health).

| Type | What |
|---|---|
| `boot` | when and with which kernel and command line it started, installed kernels, a pending reboot, crash dumps, what taints the kernel, programs killed for lack of memory |
| `cpu` | model, sockets, cores, threads, microcode, and what the kernel says about each known weakness |
| `memory`, `node`, `dimm` | memory and swap, errors that ECC counted; each NUMA node; each memory slot with size, kind, speed and part number |
| `system` | vendor, model, board, firmware, serial numbers, UUID |
| `pci`, `usb` | each device with IDs, driver, and names where the host has `pci.ids` and `usb.ids` |
| `array` | RAIDs of the kernel (md), Btrfs with several devices and ZFS pools: state, missing disks, each disk of md and Btrfs, and how far a rebuild or check of md is |
| `disk` | block devices with model, size, state, partitions, the disks a software RAID misses, and [what the disk says about itself](#disk-health) |
| `module` | loaded kernel modules with size, users, parameters and marks |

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

**These are about health, not security.** They are in the *Hardware* view
and among the [problems](#problems) of the project: not in the *Security*
findings, their counts or their badge. The rule
[Host health](alerts.md#rules) opens an alert for each part.

**Who sees serial numbers.** The serial numbers of system, board, chassis,
memory modules, disks and USB devices, the UUID, the values of module
parameters and the kernel command line need `inventory:secrets`, under the
[policy](#policy) of the host; others see that there is one. No filter and no
search looks into them, for anyone. The value of a parameter whose name is
like that of a password never leaves the host.

**Next to other views.** The view's *Kernel* tab also has the past starts of
the host, from the [login timeline](#login-timeline) (`inventory:history`),
and the warnings and errors of the kernel, read from the journal on request
(`rpc:invoke`) and not stored. A start without a shutdown before it is marked
where the logs record shutdowns: a crash, a power cut or a hard reset. Space
on file systems is under *Disks*.

**What the agent's user can read.** Serial numbers, memory modules and
crash dumps need root, and so does the health of disks. A virtual machine sees what its hypervisor shows. A
container sees the hardware of the machine it runs on; the view says so.

### Disk health

The plugin runs `smartctl --json=c -H -A -i -n standby DEVICE` for each disk,
and no other command. Install **smartmontools 7.0 or newer** on the host and run
the agent as root; membership in the group `disk` is not enough. Without it
everything else is still collected, NVMe temperature too.

A disk whose health is not known is never shown as healthy. The view says why:

| Reason | What to do |
|---|---|
| `not_installed`, `too_old` | install smartmontools, such as `apt install smartmontools`; the view has the command for the host's distribution |
| `needs_root` | run the agent as root |
| `old_plugin` | update the plugin to 1.1.0, on the page *Plugins* of the host |
| `virtual` | ask the machine that the virtual disk is on; such a disk may answer that it is fine whatever is below |
| `raid_controller` | the disks behind a RAID controller are not visible; use the tool of its maker |
| `standby` | nothing: a sleeping disk is not woken |
| `disabled`, `unsupported`, `offline`, `no_answer` | SMART is off in the disk; the disk or its adapter has none; the kernel gave up on it; it did not answer within 8 seconds or said something unexpected |

**A disk without new values keeps the last ones**, with their age, and what
they say still counts: a failing disk does not become healthy by falling
asleep. Its temperature is not kept.

**Growth.** A counter is compared with the last collection that had it, by the
serial number of the disk. One that grew counts for 7 days after it last did.
The first collection has nothing to compare with. There is no history of the
values. Only counters that mean the same with every maker are judged; the
others are in the details of the disk.

**Not verified on a physical disk.** Arrays and the health of disks were
tested with emulated disks in a virtual machine and with outputs of smartctl
made by hand from its format. Please report what looks wrong on real ones.

**An older plugin** (before 1.1.0) knows no arrays but md and no
health of disks. The view says so instead of showing none, and what the new
version finds the first time opens no alert.

**Not covered**: fans; RAID controllers with a tool
of their own; the firmware of devices; GPUs beyond their PCI entry.

| Route (`/api/v1/projects/{pid}/…`) | Permission |
|---|---|
| `GET hosts/{hid}/hardware` (findings, counts, warnings) | `inventory:read` |
| `GET hosts/{hid}/hardware/items` (`type`, `flag`, `flagged=true`, `q`, `limit`, `cursor`) | `inventory:read` (serial numbers and the like: `inventory:secrets`) |
| `POST hosts/{hid}/hardware/refresh` | `inventory:refresh` |

Pages hold 50 rows by default, at most 200.

## Services

`com.platypus.sys-systemd-linux` 1.1.0 (#583) says how the services and timers
of a host do, as the kind `services`. It asks systemd once for all that are
loaded (`systemctl show`), or OpenRC (`rc-status`) where systemd does not run.
Commands and environments are not read: they can hold passwords.

| Check (`services.…`) | Severity | When |
|---|---|---|
| `service_failed` | high | systemd says `failed`: by exit code, signal, timeout, lack of memory, or because it was started too often. With OpenRC: `crashed`. A stopped service is no problem |
| `service_looping` | medium | it was restarted automatically 3 or more times within 15 minutes, and until 15 minutes pass without a restart or somebody stops it |

These are about health, not security: they are [problems](#problems) and open the
[alert](alerts.md) *Failed service*. A timed job that failed stays failed until its
next good run.

**How restarts are counted.** The host has a counter, and the server compares it
with that of the collection before. A lower one means that somebody started the
service by hand or that the host restarted, and counting begins again. When more
than 15 minutes are between two collections, the average counts, so a service
that restarts often is found at the second collection.

**What is missed.** A service that failed and ran again between two collections,
as after a restart by hand. A job that no timer or target refers to is forgotten
by systemd as soon as it ends, so its result is not known.

The view *Services* has the failed and restarting ones on top: since when, how
they ended, what to do, and the last good run. Opening one reads its last 10 log
lines from the host, as *Logs* does, with the same permission; passwords in them
are masked and nothing is stored. The agent must be root or in the group
`systemd-journal` for that. Below are all services, read from the host, to start,
stop and restart.

**Unknown is not good.** On a host with neither systemd nor OpenRC, as in most
containers, the collection fails and says so, and with an older plugin it says that
the plugin is too old. It opens no alert. The host then counts as not checked under *Problems*.

`last_good_unix` of a service is when its last run ended that ended with exit code
0. The server keeps it when the host restarts, as long as the service is loaded.

Services are collected every 5 minutes (`inventory.services_interval_minutes`). A
collection that finds nothing new writes only a few rows, however many services
the host has. Changes of services are not in the [history](#changes).

| Route (`/api/v1/projects/{pid}/…`) | Permission |
|---|---|
| `GET hosts/{hid}/services` (findings, counts) | `inventory:read` |
| `GET hosts/{hid}/services/items` (`type`, `flag`, `flagged=true`, `q`, `limit`, `cursor`) | `inventory:read` |
| `POST hosts/{hid}/services/refresh` | `inventory:refresh` |

## Backups

Platypus makes no backups. It looks whether those that you expect are there (#585):
is there a new file, is it empty, is it much smaller than before.
**This says that a file is there, not that it can be restored.** No file is
opened, no backup program is run, and no password of a repository is asked for.

*Inventory → Backups* has the checks of the project, at most 50, and how each did on
its hosts. Who has `inventory:policy` adds, changes and deletes them. *Backups*
of a host has the checks that apply to it, with the newest files and
those before. A check has

- a name,
- a path, such as `/backup/db/*.sql.gz`, or a systemd service or timer. `*` and
  `?` stay within a name; `~` and `**` are not known. A path that ends in a directory
  looks at the directory itself,
- the hosts: all, or those with a tag. The page names them before it is saved,
- the maximum age, from one hour,
- a minimum size, or that only the age counts.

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

A check has one problem on a host at a time, the first of these. A size counts only once the
file has not changed for 15 minutes, as a backup may be running. A backup that is
written over the one before is compared with the sizes seen earlier. They are
[problems](#problems) and open the [alert](alerts.md) *Backup problem*, also at the first
look of a new check.

**All hosts or a tag.** A check for all hosts whose directory or unit was never on a
host is *Not here*, which is no problem. With a tag it is one, and so is one that
was there before.

**Unknown is not good.** *Not checked* is neither good nor bad, and says why: more than 100
directories or 100,000 files in one, a directory that the agent may not read,
a time in the future, an old plugin, or services that are not
collected. A problem from before stays open until the backup is seen to be good.
A good result that is older than a day is shown as *Out of date*.

Backups are looked at every hour (`inventory.access_interval_hours`), only on Linux hosts
with a check, and within about a minute after a check was changed. That needs
`com.platypus.sys-files-read` 1.2.0. The time and size of each new newest file are kept
for ever, or as long as `inventory.backup_history_retention_days` says. They are deleted with
the check, the host or the project.

| Route (`/api/v1/projects/{pid}/…`) | Permission |
|---|---|
| `GET hosts/{hid}/backups`; `GET hosts/{hid}/backups/{check_id}` (what was seen before; `limit`, `cursor`) | `inventory:read` |
| `POST hosts/{hid}/backups/refresh` | `inventory:refresh` |
| `GET inventory/backup-checks`; `GET inventory/backup-checks/{check_id}/hosts` (`state`, `limit`, `cursor`) | `inventory:read` |
| `POST inventory/backup-checks`; `PUT`, `DELETE inventory/backup-checks/{check_id}` | `inventory:policy` |
| `GET inventory/backup-check-preview` (`tag`): the hosts it would apply to | `inventory:read` |

## Problems

*Inventory → Problems* lists what is broken on the hosts of a project, one row
for each thing: two RAIDs without a disk on a host are two rows. It has what the
[hardware](#hardware), [services](#services) and [backups](#backups) collections find, the worst first, with what it means,
what to do, since when, and a link to the view of the host. Filter by severity,
host or tag, or search. Security findings are on the *Security* page.

**Unknown is not good.** The page says on how many hosts a check never ran, and
on how many it failed last time, where the list may be old.

**Expected problems.** Somebody who knows of a problem can mark it as expected,
with a note, on one host or on all hosts of the project that have it. It opens
no alert then, an open one ends, and it is listed only with *Show expected*.
When it becomes more severe than it was, the mark no longer covers it. When it
goes and comes back, the mark is still there.

| Route (`/api/v1/projects/{pid}/…`) | Permission |
|---|---|
| `GET problems` (`host_id`, `kind`, `severity`, `tag`, `q`, `expected=true`, `sort`, `desc`, `limit`, `cursor`) | `inventory:read` |
| `PUT problems/expected` (`kind`, `item`, `problem`, `note`, `host_id` or none for all hosts) | `inventory:accept` |
| `DELETE problems/expected` (`kind`, `item`, `problem`, `host_id`) | `inventory:accept` |

After the upgrade the list fills as the hosts are collected again.

## Developer tools

`com.platypus.sys-devtools-linux` (#452) lists the language runtimes and
developer tools of a host with every version, as the kind `developer_tools`.
It is installed on every Linux host.

**No tool is started.** A tool can be a user's own file or a shim that loads
a project's settings, and the agent is often root. Versions come from files:

| From | Tools |
|---|---|
| packages (dpkg, apk, pacman; with RPM from `/usr/bin/rpm`, the one program it may run) | all of them |
| the directories of Go, Java and .NET, and the headers of Node.js and Python in `/usr/local` | those |
| pyenv, rbenv, goenv, nvm, fnm, Volta, rustup, SDKMAN, asdf, mise and uv, in homes, `/opt` and `/usr/local` | what each has installed |

It looks for Python, Node.js, Go, Rust, Java, .NET, Ruby, PHP and Perl, and
for git, docker, podman, kubectl, helm, terraform, gcc, clang, make, cmake and
ninja. A program that none of this explains, such as a `kubectl` copied to
`/usr/local/bin`, is listed without a version.

`default` says what the plain name leads to: for the system the first hit in
the usual directories, for a user what the version manager is set to. A shell
can still change `PATH`, and the settings of mise and uv are not read.

There are no findings: whether a version is still supported is not judged.
*Copy list* in the view copies every version as text.

**Not covered**: tools in project directories (virtual environments,
`node_modules`), containers and other places.

| Route (`/api/v1/projects/{pid}/…`) | Permission |
|---|---|
| `GET hosts/{hid}/developer-tools` (counts, warnings) | `inventory:read` |
| `GET hosts/{hid}/developer-tools/items` (`type`, `user`, `q`, `limit`, `cursor`) | `inventory:read` |
| `POST hosts/{hid}/developer-tools/refresh` | `inventory:refresh` |

Pages hold 50 rows by default, at most 200. Limits per collection: 20 000
versions, 1 000 in one home, 200 of one version manager.

## Git repositories

`com.platypus.sys-git-repos-linux` (#448) finds the Git repositories of a
host, as the kind `git_repositories`: path, owner, branch, commit, upstream,
remotes, when `HEAD` last moved, and what was begun and not ended, such as a
rebase. It is installed on every Linux host.

**Git is not run.** In somebody else's repository, `git status` can start
programs that its owner chose. So the collector reads the few files that say
the above, and three things are not known: whether files are changed, how far
a branch is ahead, and who made the last commit. Whether the branch is where
its upstream was at the last fetch is known. Commits, messages, stashes and
files are not read.

It looks in every home, `/srv`, `/opt` and `/var/www`, six directories deep and
in at most 3 000 directories for each one directly in them, and says where it
stopped. It does not follow links or enter network file systems, hidden
directories, `node_modules` and the like, or repositories: submodules are only
noted.

**No credential leaves the host.** User name, password, query and fragment are
taken out of the address of a remote; `credential` says that there was one.

| Check (`git_repositories.…`) | Severity |
|---|---|
| `credential_in_config` (the address of a remote, or a header, has a password or token) | high |
| `writable_by_others` (every user can write to `.git` or its configuration, and so choose what git runs) | high |
| `in_web_root` (it is in `/var/www`; nobody asked the web server) | medium |

The findings are part of the *Security* findings by the same rules as those of
the [SSH audit](#ssh-audit). `traits` are no findings: `shallow`,
`submodules`, `hooks` (active ones) and `runs_programs` (settings that start
programs).

| Route (`/api/v1/projects/{pid}/…`) | Permission |
|---|---|
| `GET hosts/{hid}/git-repositories` (findings, counts, warnings) | `inventory:read` |
| `GET hosts/{hid}/git-repositories/items` (`type`, `user`, `flag`, `flagged=true`, `q`, `limit`, `cursor`) | `inventory:read` |
| `POST hosts/{hid}/git-repositories/refresh` | `inventory:refresh` |

Pages hold 50 rows by default, at most 200. Limits per collection: 20 000
repositories, 500 in one home, 20 remotes of one repository.

## File integrity

*File integrity* (#466) answers which important files of a Linux host changed
since somebody last said they were fine, what changed, and whether it was a
package update. It is the kind `file_integrity`, collected every hour with the
SSH audit, and needs `sys-files-read` 1.1.0. `sys-pkg-linux` 1.3.0 tells
package updates apart; without it every update has to be reviewed.

**It finds changes, not intruders.** Root on the host can stop the agent or lie
to it. What is changed and put back between two scans is not seen, and nobody
knows who made a change.

**What is watched** by default: accounts, `sudo`, SSH, PAM, the dynamic linker,
scheduled jobs, systemd units, shell startup files, kernel settings, and the
sources of the package manager. A change of `/etc/ld.so.preload` is critical;
of accounts, `sudo`, PAM and SSH high; of the others, and of `/etc/shadow`, which
every new password changes, medium. If every user can write to the file after
it, a change is high at least. *Settings → Data collection → Watched files* has the list:
an admin turns defaults off and adds up to 50 paths of the project, with a
severity. A directory counts with what is below it, `*` and `?` stay within a
name, and *Only owner and mode* leaves the content alone. `/`, `/proc`, `/sys`,
`/dev` and `/run` are refused.

**A change is open until it is dealt with.** The first scan is the baseline. After that
a file that was added, removed or changed is *to review*. It ends when

- somebody accepts it, with a note if they like: later scans compare with that
  state. If the file changed again meanwhile, accepting is refused.
- the file is again as it was accepted (*undone*).
- it is exactly what a package delivers (*from a package*). Owner and mode must
  be right too, and the package database is as trustworthy as the host.

Files that the scripts of a package write are in no package's list, so after an
update they stay to review. On Debian that was `common-session` of PAM and
`sshd_config` when going from release 12 to 13, on Rocky `/etc/group` when an
update added a group. Files that an update removes stay to review too.

A new modification time alone is no change. *Inventory → File changes* lists
the open changes of the project; the same change on many hosts is one row and
is accepted on all of them at once. The rule *Watched file changed* opens an
[alert](alerts.md#rules) from high on.

**What is kept.** The server keeps every version of a file up to 256 KB, and
shows which lines changed. Of a larger file it keeps hash, times, owner and
mode.

- The content of **password files and private keys never leaves the host**:
  `/etc/shadow`, `/etc/gshadow` and their backups by path, and any file with a
  private key by its content. The hash of such a file is not shown either. The
  database has only a keyed hash, which is no use for guessing a password
  without the server's key.
- Content and hashes need `files:read` (operators and admins). A viewer sees
  that a file changed. Content is in no alert, export, activity log or MCP
  tool, and each look at the lines is in the activity log.
- **Other files can hold secrets too**, such as a password in a configuration
  file. They are then in the database and its backups. Add such a path with
  *Only owner and mode*.
- The same content is stored once a project, compressed, however many hosts have it. Of a
  file with more than 20 versions in 7 days only the first content of each day
  stays, with the accepted and the current one; what changed is still listed.
- Versions stay for ever, or as long as `inventory.file_versions_retention_days`
  says. The accepted and the current one always stay.

**Limits:** 2 000 files, 8 directories deep, 16 MiB a file and 64 MiB a scan.
What is left out is named, and never counts as removed.

| Route (`/api/v1/projects/{pid}/…`) | Permission |
|---|---|
| `GET hosts/{hid}/file-integrity` (counts, what could not be read) | `inventory:read` |
| `GET hosts/{hid}/file-integrity/files` (`q`, `limit`, `cursor`) | `inventory:read` |
| `GET hosts/{hid}/file-integrity/changes` (`path`, `review`, `limit`, `cursor`) | `inventory:read` |
| `GET hosts/{hid}/file-integrity/changes/{id}/diff` (`against=accepted\|previous`) | `files:read` |
| `POST hosts/{hid}/file-integrity/refresh` | `inventory:refresh` |
| `POST hosts/{hid}/file-integrity/accept`, `POST inventory/file-changes/accept` | `inventory:accept` |
| `GET inventory/file-changes` (`q`) | `inventory:read` |
| `GET`, `PUT inventory/file-watch` | `inventory:read` to read, `inventory:policy` to change |

## Machines on the networks

Which machines in the networks of your hosts have no agent (#490)? A Linux
host keeps the addresses of the machines that answered it in the last minutes,
with their MAC. The agent reads that table, as the kind `neighbours`, and the
server joins those of all hosts to one list: *Inventory → Network machines*.
What one host saw is in its **Neighbours** view. **Nothing is sent into the
network**, so only machines are found that a host talked to: gateways,
databases and hypervisors rather than every device.

**It is off by default**, and while it is off *Collect now* is refused too.
Switch it on under *Settings → Data collection*, or for one host with the
[policy](#policy) in the API. The list holds machines of people as well: a phone
in the office network, with the times it was there. Before you switch it on
there, set a [retention](#storage-lifecycle).

| Stored | Until |
|---|---|
| MAC, addresses, interface and when each last answered, per host | the next collection of the host |
| MAC, addresses, first and last seen, by which host last, the note of who marked it, per project | forever, or `inventory.neighbours_retention_days` after it was last seen; one that was marked stays |
| MACs and addresses of the hosts' own network cards | they change, or the host is deleted |

Switching the collection off deletes nothing.

Each machine is one row, by its MAC, with the first of these that applies:

| State | When |
|---|---|
| `agent` | the MAC is that of a host of the project; hidden until you ask for it |
| `expected` | someone marked it, with a note such as "printer, 2nd floor" (`hosts:annotate`) |
| `on_server` | shown as *Known to this server*: the MAC is that of a host that is not in this project. Which host, and of which project, is not said to anyone |
| `router` | hosts send packets for other networks through it |
| `host_address` | a host of the project has its IP address, but reported another MAC |
| `no_agent` | nothing else applies |

What to know when reading it:

- **The networks inside a host are left out**: only what is behind a network
  card counts, not Docker's and other bridges. An agent in a container sees no
  card and says so.
- A MAC that software chose, as those of virtual machines and phones, is
  marked *made up*. It may come back with another one, as a new row.
- One MAC with many IPv4 addresses probably answers for others, as a router
  with proxy ARP does. The page says so. The last 100 addresses are kept.
- A host whose agent is older than this release is known by its main card
  only, so its other cards can show as `no_agent`. Upgrade the agent.
- When a machine last answered is what the kernel confirmed; an address that
  never answered is not listed.
- A project keeps at most 10 000 machines. When it is full, the page says so
  and new ones are not added. A host reports at most 4 096 addresses, and says
  how many it left out.

There are no findings, no [changes](#changes), no names of manufacturers and no
look-ups of names. macOS and Windows are not supported.

| Route (`/api/v1/projects/{pid}/…`) | Permission |
|---|---|
| `GET network-machines` (`state`, `q`, `sort`, `desc`, `limit`, `cursor`) | `inventory:read` |
| `PUT network-machines/{mac}` (`expected`, `note`) | `hosts:annotate` |
| `GET hosts/{hid}/neighbours` (counts, what was not read) | `inventory:read` |
| `GET hosts/{hid}/neighbours/items` (`q`, `limit`, `cursor`) | `inventory:read` |
| `POST hosts/{hid}/neighbours/refresh` | `inventory:refresh` |

## Changes

The source *Changes* of the [timeline](host-timeline.md) on the host page lists
what appeared, went or changed between two collections of
[autostart](#autostart), [containers](#containers), the
[environment](#what-is-collected), the [SSH audit](#ssh-audit),
[credential files](#credential-files), [network security](#network-security),
[hardware](#hardware), [developer tools](#developer-tools),
[Git repositories](#git-repositories) and the
[package manager's sources](#updates-and-package-trust), the last seen first
(#453). Pending updates are not recorded; logins and the command history are
sources of the timeline of their own.

| Area | Item | A change of |
|---|---|---|
| Autostart | entry, by kind, path, name and user | command, schedule, enabled, mode, owner |
| Containers | container, by runtime and pod or name | image and its ID, command, user, ports, mounts of host paths, privileges |
| Environment | program, by executable and user; of an interpreter also by the script, module or class it runs | working directory |
| Environment | file that sets variables, by path | |
| Environment | variable of a program or file, by name | value: only **that** it changed |
| Network security | port that is listened on, by protocol, address and number | programs, who reaches the address |
| Network security | firewall, by address family; DNS server; file and setting of the resolver; certificate | state; mode, owner, value; subject, issuer, names, end, key |
| Hardware | processor, memory, memory slot, machine, PCI and USB device, disk, kernel module | model, size, firmware, driver, state, serial number |
| Hardware | kernel | version, command line, installed kernels |
| Credential files | file, by path | mode, owner |
| Developer tools | tool, by path | version, default |
| Repositories | Git repository, by path | remotes, branch, commit, traits, mode, owner |
| Updates & trust | package repository; key the package manager trusts | URLs, enabled, signed, keys; whether it counts for all repositories |
| SSH | key that may log in, by user and fingerprint | comment, options |
| SSH | `sshd` setting, by keyword and `Match` block | value |

- **When** is a range: after the collection before, and before the one that
  saw it. For an item in a place that could not be read before, when
  it happened is not known. **Who** made a change is not known; *Owner* is whose item it is.
- **The first collection** of a kind is what later ones are compared with, so
  it brings no changes. The note below the list says since when changes are
  recorded, and of which area nothing was collected. A new version of the plugin
  that collects it, a new server version that reads it in another way, or another
  [KEK](configuration.md) leaves out one comparison.
- **Not read is not gone.** What could not be read keeps its last known state:
  a runtime that does not answer removes no containers.
- **Programs, ports and kernel modules come and go.** One is *removed* after two collections without it.
  When it is back within 30 days it is not new, and it is not called removed
  again until it stayed for 30 days. A variable of a program is treated alike.
- A new program or file is one change, whatever variables it has. The command
  line shown with it is that of one of its processes.
- A port from 32768 on may have been given out by the system, with another
  number after each start. It is told by its program, and a UDP one without a
  known program is left out.
- A disk or USB device is told by its serial number, a digest of which is kept,
  so a disk with another name is the same disk. Memory and disk sizes are
  rounded to half a GiB.
- Several processes of a program are one item. While they differ in a variable
  or in the working directory, that is not compared. Neither is the working
  directory of what was started from a terminal.
- Not compared are threads of the kernel, process IDs, and variables that differ
  with each login or start, such as `PWD`, `TERM`, `SSH_CONNECTION`,
  `INVOCATION_ID` and `HOSTNAME`.
- Some programs, Chromium for one, write their title over their variables.
  Those of such a process are not compared.
- A startup file that the agent may no longer read looks like one that was
  removed: the collector does not tell them apart.
- At most 50,000 items of the environment are compared; the note below the list
  says when a host has more.
- What came and went between two collections is not seen. Not compared:
  container IDs and states, times, sizes, line numbers and volumes.
- An edited cron line is one change. When several lines of a file change at
  once they are listed as removed and added.
- A collection brings at most 200 changes per type of item, the worst first,
  and one row with the number of the rest. A text is kept up to 1 KiB, a path
  up to 4 KiB. Of what could not be read again, up to 8 MiB per area are kept to
  compare with; what goes beyond that and is seen again counts as added.

Commands, key options, serial numbers and settings that run commands are masked as in their
own views (`inventory:secrets`, [policy](#policy)); the search looks at
title, path and user only. The server keeps the last known state of each area
beside the changes. Of a longer text it has a digest made with a key
derived from the KEK, which is not in the database. Of the value of a variable
it has only such a digest: values are in no change, for nobody.

| Route | MCP tool | Permission |
|---|---|---|
| `GET hosts/{hid}/changes` | `list_host_changes` | `inventory:read` |
| `GET inventory/changes` | `list_inventory_changes` | `inventory:read` |

Both take `kind`, `change` (`added`, `removed`, `changed`, `many`) and
`severity`, each repeatable, and `user`, `q`, `since`, `until` (Unix seconds),
`limit` and `cursor`.

## Requirements

- **Linux.** Only the Linux collectors are installed by default. On
  other hosts *Collect now* answers `409` with `plugin_not_installed`
  and the status shows that error; automatic collection records it
  without logging a failure. For the environment and the command history
  there are collectors for [macOS and Windows](#macos-and-windows) to
  install.
- **An agent recent enough** to have `host_fs_listdir_page`; older ones
  are covered under [Older agents](#older-agents).
- **What the agent's user can read.** The collectors read through the
  agent, so an agent not running as root sees only its own user's
  processes and files.
- **Within the plugins' `fs.read` scope:** `/proc`, `/etc`, `/home`
  and `/root` for the environment; for history `/etc/passwd`, `/home`,
  `/root`, and the standard history file names (`/**/.bash_history`,
  `/**/.psql_history`, …) wherever they are, so a home elsewhere has
  those files read and nothing else. The environment collector reads
  shell startup files only in homes under `/home` and `/root`; a home
  elsewhere (for example `/var/lib/postgresql`) is not read for it. A
  path that resolves outside the scope through a symlink is not read.

## Permissions

| Permission | Allows | Builtin roles |
|---|---|---|
| `inventory:read` | Open the Environment view: variable names, values masked; open the SSH view and search SSH keys, the Autostart and Containers views, commands masked, and the Credential files, Network security, Updates & trust, Developer tools, Repositories, Neighbours, Services, Backups and Hardware views, serial numbers masked; the [machines on the networks](#machines-on-the-networks) and the [problems](#problems); open the [changes](#changes), commands masked | viewer, operator, admin |
| `inventory:secrets` | See environment values, commands in the SSH audit, in autostart entries and of containers, serial numbers, module parameters and the kernel command line, and names in failed logins that may be passwords (subject to the policy below) | operator, admin |
| `inventory:history` | Read the command history and the login timeline | operator, admin |
| `inventory:refresh` | Collect environment, history, the SSH audit, login events, autostart, containers, credential files, network security, updates, hardware, developer tools, Git repositories, watched files, services, backups and neighbours on demand | operator, admin |
| `inventory:accept` | Accept [changes of watched files](#file-integrity); mark [problems](#problems) as expected | operator, admin |
| `inventory:policy` | Change the inventory policy of the project or a host, which files are watched and the [backup checks](#backups) | admin |

They are ordinary RBAC permissions: an admin can add or remove them from
any role under *Admin → Access control* (all permissions:
[permissions](permissions.md)). On upgrade, existing roles keep
what they could do before: every role with `hosts:read` gets
`inventory:read`, every role with `hosts:exec` gets `inventory:secrets`,
`inventory:history` and `inventory:refresh`, and every role with
`projects:settings` gets `inventory:policy`. The deliberate change is for
roles with `hosts:read` but not `hosts:exec` (the builtin viewer): they
no longer see environment values or the command history.

A refused request answers `403 {"error": "...", "permission": "inventory:history"}`
and the web UI names the missing permission.

## Policy

A project has an inventory policy, and a host may override it (the
project's *Settings → Data collection*, or `PUT /api/v1/projects/{pid}/inventory/policy`
and `PUT /api/v1/projects/{pid}/hosts/{hid}/inventory/policy`):

- **`full`** (the default): collect, and show values to callers with
  `inventory:secrets`.
- **`masked`**: collect, but mask for every caller the values whose
  variable names match the policy's patterns (case-insensitive globs;
  empty means the built-in list: `*TOKEN*`, `*SECRET*`, `*PASSWORD*`,
  `*_KEY`, …) and anything that looks like a secret whatever its name
  (private keys, AWS, GitHub, GitLab, Slack and Platypus tokens, JWTs,
  passwords in URLs). The same rules mask `NAME=value`, `--flag=value`
  and `--flag value` in recorded commands and process command lines, also
  with one dash, and `$env:NAME = value` and `SetEnvironmentVariable` of
  PowerShell.
- **`disabled`**: do not collect (on connect or on demand; on demand
  answers `409`), and do not record [usage](hosts.md#usage). Data already stored stays readable.

`{"inherit": true}` removes a host's override (or resets the project to
the default). Values are stored unredacted and masked when read, so a
policy change applies to data already collected.

Responses say how they were redacted: `redaction` is `none`, `policy`
or `all` (the caller lacks `inventory:secrets`), with `masked_values`
counting the masked values; the environment response also carries the
effective `policy_mode`.

## Data and privacy

- The collectors redact nothing, and the server stores what they
  return unredacted in its database (the policy masks values when
  they are read). Database backups therefore hold every collected
  secret: protect them like the hosts' own credentials.
- Archiving a host keeps its inventory; it is deleted with the host
  row. Command history also ages out ([Storage lifecycle](#storage-lifecycle));
  the environment snapshot is replaced by the next collection.
- Mode `disabled` stops collection but keeps what was already stored.
- The SSH audit maps who can log in where: account names, public keys and
  their comments, the `from=` addresses, and the hosts users connect to.
  It holds no private key, but `ForceCommand` and `command=` are stored
  as they are, secrets in them included. User names, key comments and
  paths are written by the host's users: treat them as untrusted text.
- The login timeline is a record of when people work and from where, kept
  forever by default. It can hold passwords typed as user names
  ([above](#names-that-may-be-passwords)) and secrets in sudo commands,
  both stored as they are. Anyone who can reach sshd can put text of
  their choice into it as a user name, and any local user can write a
  line to a text log: treat names as untrusted, and an event from
  `auth_log` as a claim.
- Autostart entries hold commands as they are, secrets in them included,
  and say who may use sudo for what. Names, paths and commands in a
  user's own files are written by that user: untrusted text.
- [Changes](#changes) keep commands as they were, also after the host no
  longer has them, for as long as the [storage lifecycle](#storage-lifecycle) says.
- The command of a container is stored as it is, a password in it
  included. Its environment is not collected.
- [Machines on the networks](#machines-on-the-networks), when switched on, are
  a record of devices of people too, and of when they were there. A MAC and
  an address can be faked by whoever is on the network.
- On the host itself, any other plugin granted `fs.read` on `/proc` or
  the home directories can read the same data; grant such scopes with
  the same care ([plugin capabilities](plugins/SECURITY.md#capability-model)).

## Audit

Every environment view (`inventory.env.view`), history view
(`inventory.history.view`), collection (`inventory.env.refresh`,
`inventory.history.refresh`) and policy change
(`inventory.policy.update`) is recorded in the activity log with the
caller, host and outcome; refused calls are recorded as `denied`.
SSH audit views (`inventory.ssh.view`, `inventory.ssh.keys`) and
collections (`inventory.ssh.refresh`) are recorded the same way.
So are those of login events (`inventory.auth.view`,
`inventory.auth.summary`, `inventory.auth.refresh`).
And those of autostart (`inventory.autostart.view`,
`inventory.autostart.list`, `inventory.autostart.refresh`) and of
containers (`inventory.containers.view`, `inventory.containers.list`,
`inventory.containers.images`, `inventory.containers.refresh`), of
credential files (`inventory.credential_files.view`, `.list`, `.refresh`), of
network security (`inventory.network_security.view`, `.list`, `.refresh`), of
updates (`inventory.package_audit.view`, `.list`, `.refresh`, `.check_files`), of hardware
(`inventory.hardware.view`, `.list`, `.refresh`), of services
(`inventory.services.view`, `.list`, `.refresh`), of [backups](#backups) and their
checks (`inventory.backups.*`), of developer tools
(`inventory.developer_tools.view`, `.list`, `.refresh`), of Git repositories
(`inventory.git_repositories.view`, `.list`, `.refresh`) and of neighbours
(`inventory.neighbours.view`, `.list`, `.refresh`). The machines of a project
are `inventory.machines.list` and `inventory.machines.mark`.
Those of [watched files](#file-integrity) are `inventory.file_integrity.*`; a look
at changed lines and accepting are recorded each time.
Views of [changes](#changes) are `inventory.changes.view` for a host and
`inventory.changes.list` for a project.
Fleet searches (`inventory.env.search`, `inventory.ssh.search`,
`inventory.history.search`, `inventory.auth.search`) and exports
(`inventory.env.export`, `inventory.history.export`,
`inventory.auth.export`), and [comparisons](#comparing-hosts)
(`inventory.compare`, `inventory.compare.export`,
`inventory.compare.read`), are recorded with their filters, except an
environment value searched for, recorded only as `value_query`, and the
user of a login event, recorded only as `user_query`. [Host
reports](host-report.md) are recorded as `host.report.*`.
Repeated identical views within five minutes share one row with a count.
AI agents read the same data through the [MCP tools](mcp.md#tools), which
are audited the same way, with `origin: mcp`.

## AI agents (MCP)

The MCP server offers the inventory as bounded, paginated tools
(`get_host_environment_summary`, `list_host_env_variables`,
`search_environment`, `list_command_history`, `search_command_history`,
`get_host_ssh_audit`, `list_host_ssh_keys`, `search_ssh_keys`,
`list_auth_events`, `get_auth_events_summary`, `search_auth_events`,
`get_host_autostart`, `list_host_autostart`,
`get_host_containers`, `list_host_containers`, `list_host_container_images`,
`get_host_credential_files`, `list_host_credential_files`,
`get_host_network_security`, `list_host_network_security`,
`get_host_package_audit`, `list_host_package_audit`,
`get_host_hardware`, `list_host_hardware`,
`get_host_services`, `list_host_services`,
`get_host_backups`, `list_host_backups`, `list_backup_checks`, `list_backup_check_hosts`,
`get_host_developer_tools`, `list_host_developer_tools`,
`get_host_git_repositories`, `list_host_git_repositories`,
`get_host_file_integrity`, `list_file_changes`,
`get_host_neighbours`, `list_host_neighbours`, `list_network_machines`,
`list_host_changes`, `list_inventory_changes`,
`get_inventory_status`, `compare_hosts`), under the same permissions and policy. Over MCP
environment values, serial numbers, and login names that may be passwords, are masked for every caller unless the server runs
with `--mcp-allow-secret-values`, and the refresh tools and `read_host_lists` exist only with
`--mcp-allow-actions`; see [MCP](mcp.md#environment-values-and-secrets).

## Scheduled collection

The environment, command history, SSH audit, login events, autostart, containers, credential files, network security, updates, hardware, developer tools, Git repositories, watched files, services, backups and, where switched on, neighbours are
collected when an agent connects, on demand (*Collect now*, `inventory:refresh`) and on a
schedule, on which the leader replica re-collects every connected host:

| Setting (Admin → Settings → inventory) | Default | Collects |
|---|---|---|
| `inventory.schedule_interval_hours` | 24 | environment, command history, autostart, containers, credential files, updates, developer tools, Git repositories and neighbours; `0` turns the schedule off for **every** kind |
| `inventory.access_interval_hours` | 1 | SSH audit, login events, [watched files](#file-integrity), network security (listening ports, firewall, certificates), [backups](#backups) and [hardware](#hardware), which most [alerts](alerts.md) are based on; `0` turns only these off |
| `inventory.services_interval_minutes` | 5 | [services](#services); `0` turns only these off |

The number of other hosts that have a key, in the findings, can be up to
10 minutes old for a key that is on 100 hosts or more.

The scheduler checks every minute, gives each collection the usual two-minute
timeout, and skips offline hosts. At most 16 collections of the hourly kinds
run at once, at most 40 of services and at most 4 of the others. Each
host and kind has its turn at a time of its own within the interval, so
the hosts are spread over it however they connected. The first turn can
therefore come soon after a collection on connect; one that comes within
a tenth of the interval of the last success is left out. After a failure it retries after 5 minutes, doubling
per consecutive failure up to the interval; an agent that went offline
is not counted as a failure.

After a [login that follows failed attempts](alerts.md#collected-sooner)
the autostart, containers and command history of that host are collected at
once and then every hour, for a day at most after the last such login. These
collections have places of their own, so other hosts do not wait for them.

A server runs at most 8 collections on connect at once; the others wait
for their turn. When many hosts come back together, as after a restart,
this takes a while: one to four minutes for 1,000 hosts in our
[measurements](performance.md). A host that does not answer holds up the
others for 5 seconds at most each time it is asked.

A policy can turn automatic collection (on connect and scheduled) off
per kind, with the `collect` map in the policy body, keyed by kind:
`"collect": {"environment": true, "command_history": false, "ssh_audit": true, "auth_events": true, "autostart": true, "containers": true, "credential_files": true, "network_security": true, "package_audit": true, "hardware": true, "developer_tools": true, "git_repositories": true, "file_integrity": true, "services": true, "backups": true, "neighbours": false}`.
Environment or command history left out is on; `ssh_audit`,
`auth_events`, `autostart`, `containers`, `credential_files`, `network_security`, `package_audit`, `hardware`, `developer_tools`, `git_repositories`, `file_integrity`, `services`, `backups` or `neighbours` left out keeps its switch, so clients that do not know it change nothing. `metrics` is the switch of the host's [usage](hosts.md#usage), which agents send
all the time, and works like the latter. An unknown kind is refused. The older
`"collect_env"` / `"collect_history"` fields still work and are used
when `collect` leaves that kind out. *Collect now* still works, except for `neighbours`, which is off by
default and then answers `409`; mode
`disabled` still stops every collection.

`GET /api/v1/projects/{pid}/hosts/{hid}/inventory/status`
(`inventory:read`) returns, per kind, the last attempt and success,
the last error and its trigger (`connect`, `manual`, `schedule`, `alert`), the
consecutive failures, the next scheduled run and `warnings`, what the
last successful collection could not read (every kind but the environment, at most 20;
a failed attempt keeps those of the last success); each kind's view on the
host page shows it.

## Older agents

The collectors (`com.platypus.sys-env-linux`,
`com.platypus.sys-command-history-linux`) call `host_fs_listdir_page`,
which agents built before it existed do not register. The server then
holds the plugin back instead of installing it (see the agent's
`GET /api/v1/projects/{pid}/agents/{agent_id}/plugin_compat`), logging
the refusal once per plugin version. For such a host:

- the inventory status (`held_back` on the kind: version, reason,
  missing host functions, `needs_agent_upgrade`) and a refused
  *Collect now* (`409`, "... is held back from this agent: needs
  agent upgrade: missing host_fs_listdir_page; upgrade the agent")
  say why;
- the kind's view shows the reason with an *Upgrade*
  button (the agent self-upgrade from the server's distributor), and
  the Plugins view names the views a held-back plugin breaks;
- the scheduler skips the kind until the agent is upgraded; the
  upgraded agent reconnects, gets the plugin and is collected on
  connect.

## Troubleshooting

| Symptom | Cause and fix |
|---|---|
| *Collect now* answers `409` "... is held back from this agent" | The agent is too old for the collector: upgrade it ([Older agents](#older-agents)). |
| `409` with `plugin_not_installed` or `plugin_disabled` | Not a Linux host (for the environment and the history: the collector is [not installed yet](#macos-and-windows)), or the collector was disabled or removed on the host's Plugins view. |
| `409` "inventory collection is disabled by policy" | The project's or host's policy mode is `disabled` ([Policy](#policy)). |
| Only *Collect now* collects | The policy's `collect` map sets that kind to `false` ([Scheduled collection](#scheduled-collection)). |
| `404` "agent not connected" | The agent is offline; stored data stays readable. |
| Few processes or files, or a user's history missing | The agent does not run as root, or the files are outside the collectors' scope ([Requirements](#requirements)); for history, *Not collected* in the status lists the homes and files it could not read. |
| The snapshot says truncated | A limit above was reached, or a process changed while it was being collected over several pages and is incomplete (the snapshot's errors name it); the processes after it are still collected. Collect again to get it in full. |
| Values show as masked | The caller lacks `inventory:secrets`, or the policy is `masked`; `redaction` in the response says which. |

## Per-host API

All under `/api/v1/projects/{pid}`, `{hid}` being the host id:

| Route | Permission |
|---|---|
| `GET hosts/{hid}/env` | `inventory:read` (values need `inventory:secrets`) |
| `GET hosts/{hid}/env/summary` (`limit`) | `inventory:read`: counts, processes and files without any value |
| `POST hosts/{hid}/env/refresh` | `inventory:refresh` |
| `GET hosts/{hid}/command-history` (`q`, `user`, `shell`, `offset`, `limit`) | `inventory:history` |
| `POST hosts/{hid}/command-history/refresh` | `inventory:refresh` |
| `GET hosts/{hid}/inventory/status` | `inventory:read` |
| `GET`, `PUT hosts/{hid}/inventory/policy`; `GET`, `PUT inventory/policy` | `inventory:read` to read, `inventory:policy` to change |

Those of the [SSH audit](#ssh-audit), the
[login timeline](#login-timeline), [autostart](#autostart),
[containers](#containers), [credential files](#credential-files), [network security](#network-security), [updates](#updates-and-package-trust), [hardware](#hardware), [services](#services), [backups](#backups), [problems](#problems), [developer tools](#developer-tools), [Git repositories](#git-repositories), [file integrity](#file-integrity), [machines on the networks](#machines-on-the-networks), [changes](#changes) and the [network](#network) are in their sections. All
are described with their parameters and response shapes in the
OpenAPI spec (`docs/swagger.yaml`). The data lives in the tables
`host_env_snapshots`, `host_ssh_audits`, `host_autostart` and `host_containers` (one row per host), `host_audits`
(one row per host and kind) with `host_audit_items`, `host_problems`, `expected_problems`, `backup_checks`, `backup_files`, `network_machines` with
`network_machine_addresses`, `host_addresses`,
`host_command_history`, `host_ssh_keys`, `host_ssh_findings`,
`host_autostart_entries`, `host_container_items`, `host_container_images`, `host_inventory_findings` and
`host_auth_events` (one row per entry), `host_auth_sources` (how far
each log was read), `inventory_policies`, `host_inventory_status` and `host_inventory_changes`.

## Fleet search and export

*Inventory* in the project navigation searches every live host of the
project at once: environment variables, command history, SSH keys (by
fingerprint, or by a part of the comment) and logins. Each opens on its
first page, newest first where there is a time. A list or a host chosen
narrows it down at once; what is typed, dates and *Exact* apply when
**Search** is pressed. Each search is audited, the one on opening
included, and nothing searches again by itself; the refresh button in the
top bar repeats the search and is audited like it. What was typed is not
kept in the URL, as it may be a secret.

| Route (`/api/v1/projects/{pid}/inventory/…`) | Permission | Filters |
|---|---|---|
| `env/search`, `env/export` | `inventory:read` | `name`, `value` (substring, case-insensitive; `exact=true` for equality), `source=process\|file`, `host` (repeatable), `limit`, `cursor` |
| `command-history/search`, `command-history/export` | `inventory:history` | `q` (command substring), `user`, `shell`, `since`, `until` (unix seconds; the shell's timestamp, else the first collection), `host`, `offset`, `limit` |

The routes for [SSH keys](#ssh-audit) and [logins](#login-timeline) are
in their sections. Results carry `host_id` and `hostname`; the UI links
each to the host's view and loads more pages on request. Exports take `format=csv` (the default) or
`json` and return an attachment. A search page holds 200 rows by
default; a search or export returns at most 10 000. Environment
searches scan the hosts' latest snapshots in host-name order and stop
at the limit (`truncated: true` with a `next_cursor` for the rest, and
`X-Inventory-Truncated` on an export); command history is paged with `total`. CSV cells that a
spreadsheet would read as a formula are prefixed with `'`.

The same redaction applies as on the host's views, per host and before
matching: a caller without `inventory:secrets` matches environment
values against the mask only, and a `masked` policy hides secrets from
value searches and searches of the command history. Entries of archived
hosts are left out of the page and counted in `withheld`.

## Comparing hosts

*Inventory → Compare* shows 2 to 10 hosts of a project side by side
(#473): tick them in the host list and press **Compare**, or choose them
on the page. The hosts, the section and the filters are in the URL, so a
comparison can be linked. It uses what the server has stored, so hosts
may be offline.

| Section | A row is | From | Needs besides `inventory:read` |
|---|---|---|---|
| `facts` | a fact of the host page, without name, addresses and boot time; memory to 0.1 GiB | what the agent last reported | `hosts:read` |
| `tags` | a tag key | the host's tags | `hosts:read` |
| `environment` | a variable of a process, matched by the process's name, or of a file, matched by its path | the environment snapshot | |
| `processes` | a process name, with the users and command lines it runs as; kernel threads are left out | the environment snapshot | |
| `ssh` | an sshd setting in effect, for any user and for root, and the sshd version | the [SSH audit](#ssh-audit) | |
| `packages`, `services`, `listeners` | a package and its version, a service and its state, a listening port | the last **Read now** | `rpc:invoke` |

Packages, services and listening ports are not collected automatically.
**Read now** reads them from the hosts' agents, through the plugins behind
the host page's views, and stores the last list of each host; a host that
cannot be read keeps the one before and says why. A `disabled`
[policy](#policy) blocks it. A list stops at 5 000 packages, or
20 000 services or ports, and then says that it is incomplete. A package's
architecture and a service's description are not compared.

Each row has a status:

| Status | Means |
|---|---|
| `different` | the values that could be compared differ |
| `missing` | at least one host is known not to have it |
| `hidden` (*Not compared*) | a value is masked for the caller on at least one host. Nothing more is said about the row, also when other hosts differ or do not have it: that would let a caller test guesses |
| `unknown` | fewer than two hosts have data on it, or the data may not be complete |
| `same` | the same on every host with data |

A host without data of a section does not count, and what a snapshot does
not cover is *Not known*, never *Missing*: a variable of a process that
does not run on a host, a file the agent may not read, a list that was
cut. The page says of each host when its data was collected and what is
incomplete in it, and warns when the times are more than a day apart.
Values are masked as in the host's own views, before anything is compared,
counted or searched; `q` looks at names only, never at values. Processes
of one name are one row, with all their distinct values, and the cell says
how many processes it stands for.

| Route (`/api/v1/projects/{pid}/inventory/…`) | Parameters |
|---|---|
| `GET compare` | `host` (repeatable), `section`, `status` (repeatable), `q` (part of the name or group), `row` (the `key` of a row that is cut: only that row, with whole values), `limit` (50, at most 200), `cursor` |
| `GET compare/export` | the same with `format=csv\|json`: at most 10 000 rows or about 32 MiB, with whole values; `X-Inventory-Truncated` and `X-Inventory-Next-Cursor` say when there is more |
| `POST compare/read` | `{"section", "host_ids"}`: **Read now**, for `rpc:invoke`, rate limited; answers with the outcome of each host |

Rows come by status, in the order of the table above, so differences are
first; within a status by kind, group and name. `counts` has the rows of
each status that match `q`, on every page. A page cuts values at 4 KiB
and 20 a cell, and ends early at about 4 MiB; what is cut is marked
(`value_truncated`, `values_omitted`), was still compared whole, and
**Show whole values** in the row's details fetches it. Every page is
computed from the hosts' whole snapshots, read one after another, so it
costs one environment view per host
([measured](#limits-and-scaling)). A server runs 2 comparisons at a time,
exports included. Another one waits up to 10 seconds for its turn, and is
then refused with `503` and *try again*. The lists are in the tables
`host_package_lists`, `host_service_lists` and `host_listener_lists`,
one row per host, deleted with the host.

## Storage lifecycle

The server keeps one environment snapshot per host, the latest. A
snapshot of 512 bytes or more is stored gzip-compressed (column
`payload_encoding`), with its uncompressed size in `raw_bytes`; rows
written before this existed are plain JSON and stay readable. Each
snapshot also stores a hash of its content without the collection
time: when a reconnect collects the same environment again, only the
row's timestamps change and the payload is not rewritten.

Command history, login events and changes are one row per entry. A background GC,
run hourly on the leader replica, deletes:

| Setting (Admin → Settings → inventory) | Default | Deletes |
|---|---|---|
| `inventory.history_retention_days` | 180 | entries not seen in a collection for this many days |
| `inventory.history_max_entries_per_host` | 100000 | the least recently seen entries of a host over this count |
| `inventory.auth_events_retention_days` | 0 (off) | login events older than this many days |
| `inventory.auth_events_max_per_host` | 0 (off) | the oldest login events of a host over this count |
| `inventory.neighbours_retention_days` | 0 (off) | [machines on the networks](#machines-on-the-networks), unless someone marked them, and their addresses, not seen for this many days; also what a host saw at a collection that long ago |
| `inventory.changes_retention_days` | 180 | [changes](#changes) older than this many days |
| `inventory.changes_max_per_host` | 20000 | the oldest changes of a host over this count |
| `inventory.file_versions_retention_days` | 0 (off) | versions of [watched files](#file-integrity) older than this many days, except the accepted and the current one |
| `inventory.backup_history_retention_days` | 0 (off) | what [backup checks](#backups) saw more than this many days ago, except the last of each check on a host |

`0` turns a limit off. Edits apply on the next sweep. An entry still in
a host's history file is collected again on the next refresh, so keep
the per-host cap above the size of the hosts' history files. The GC is
safe to run on several replicas at once.

Environment and command history responses of 4 KiB or more are
gzip-compressed when the client sends `Accept-Encoding: gzip`, as
browsers do. Command history is paged (`limit`, at most 1000;
`offset`).

The GC publishes `platypus_inventory_stored_rows`,
`platypus_inventory_stored_bytes`,
`platypus_inventory_gc_duration_seconds` and
`platypus_inventory_gc_deleted_total`
([metrics](observability.md#server-metrics)).

Upgrading: a server older than this release cannot read a compressed
snapshot, so during a rolling upgrade the new replicas keep writing
plain JSON until every live replica runs this release or later; then
they switch to compressed snapshots on their own (see
[upgrading](upgrading.md#new-on-disk-formats)). A single server
switches at once. Rows written plain stay plain until their content
changes.

## Limits and scaling

Every stage is bounded, and the bounds are tested (#480). Those of the
[SSH audit](#ssh-audit), the [login timeline](#login-timeline),
[autostart](#autostart), [containers](#containers), [credential files](#credential-files), [network security](#network-security), [updates](#updates-and-package-trust), [hardware](#hardware), [services](#services), [backups](#backups), [developer tools](#developer-tools), [Git repositories](#git-repositories), [file integrity](#file-integrity) and [machines on the networks](#machines-on-the-networks) are above, and stored login events have none by default:

| Stage | Bound | When reached |
|---|---|---|
| Collection | [collection limits](#what-is-collected); each page under the 1 MiB agent link reply ([collectors](plugins/COLLECTORS.md#the-limits-a-page-must-fit)) | the snapshot is marked truncated; history stops at 50 000 entries |
| Storage | one snapshot row per host, stored compressed; history GC per host ([storage lifecycle](#storage-lifecycle)) | oldest-seen entries deleted |
| REST | history pages of at most 1000; fleet search and export at most 10 000 rows | a larger `limit` is lowered (history) or refused (search) |
| MCP | the page sizes and cuts in [AI agents](#ai-agents-mcp) | `next_cursor`, `*_truncated` / `truncated` flags |

One full MCP page stays under about 270 KB of JSON whatever is stored:
500 variables with values cut at 256 bytes, or 200 history entries with
commands cut at 1 KiB.

Measured with `scripts/task bench:inventory` on a 4-core VM (SQLite file
/ PostgreSQL 17 in Docker), per call unless it says otherwise:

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

Run the benchmarks with `scripts/task bench:inventory` (`-- sqlite` or
`-- postgres` for one database; PostgreSQL is the server at
`PLATYPUS_TEST_POSTGRES_URL`, else a throwaway Docker container;
`BENCH=<regexp>` and `BENCHTIME=` narrow and lengthen it). The cap and
truncation tests run in `task test`.

## Limitations

- In `masked` mode a search of the command history reads every command that
  has the text, to leave out those that have it only where it is masked. A
  search for something common over many hosts takes longer than in `full`
  mode.
- The fleet search has no host-tag filter, no regular expressions, and
  no background export: an export is one bounded response.
