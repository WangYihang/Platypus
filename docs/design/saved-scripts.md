# Saved scripts, schedules and package updates (#615, #616)

**Status:** both are built, with the guides for [scripts](../scripts.md) and
[updates](../inventory/software.md#installing-updates). What was decided is [at the end](#decisions), and [what is left for later](#left-for-later).

One engine, the [bulk tasks](../hosts.md#bulk-tasks), for two things: a script that is written once
and can run by itself, and a button that installs the updates the server already lists.

## What exists, and what is missing

| Exists | Used for |
|---|---|
| Bulk tasks: stored and sealed request, one claim for each host, output kept, cancel, retry, the creator's right checked again before each host | Every run of a script and every update |
| At most N hosts of a task at once | Groups. **Missing: stop after failures** |
| Schedules of inspections: day or week, time, time zone, changes of the clocks, one leader | The same code, moved to `internal/schedule` |
| `storedCaller`: work that runs later runs with the present rights of who set it up | Schedules |
| Alerts and channels | A failed run. **Missing: an alert that is about no host** |
| Activity log with complete commands up to 64 KiB, for `inventory:history` | The text of each run |
| `package_audit` (#451): pending updates, security or not, whether a restart is needed | The list with the button, and the result afterwards |
| Resumable jobs | Not used: they call one plugin method in parts, on one host for each job |
| One command: 5 minutes at most on the server; the agent allows an hour | **The limit for scripts becomes an hour** |

From others:

- **Rundeck**: a scheduled job [runs as the user who last saved it](https://docs.rundeck.com/docs/administration/security/authorization.html). Taken.
- **AWX**: schedules [with a time zone](https://docs.ansible.com/projects/awx/en/24.6.1/userguide/scheduling.html). Taken. Its
  inventories, surveys, projects and workflows are not: tags are our inventory.
- **Cockpit**: [all or only security updates, and a switch for the restart](https://docs.oracle.com/en/operating-systems/oracle-linux/cockpit/cockpit-softwaremanage_manage_manual_software_updates.html). Taken. Its PackageKit
  is not: servers often do not have it.

## The engine gets one thing: stop after failures

A bulk task may have `stop_after`: when that many hosts are `failed` or `unknown`, the queued ones
become `cancelled` with the code `stopped`. The transaction that stores a host's result does it, so no host is
claimed after it. `offline` does not count. *Retry* offers the stopped hosts too.

"Groups of 5" are 5 hosts at a time: the next host starts when one is done, not when all five are.
When one fails, at most four others are under way, as with fixed groups, and one slow host holds up nobody.

## Scripts (#615)

A script is one row: name, text (64 KiB), interpreter (`sh`, `bash`, `python3`, `powershell`), time
limit (5 minutes, up to 60), hosts (all, or by tag as in alert rules), and a schedule or none.

- **One schedule for each script, in the same row**, as with inspections. For a second time or
  other hosts, duplicate the script. This saves a table and a form, and it settles whose right counts.
- The text is passed as an argument (`bash -c`), so nothing is left on the host. PowerShell takes about 12,000
  characters that way. The process list of the host shows the text while it runs: no passwords in scripts.
- `sh`, `bash` and `python3` run on all but Windows, `powershell` only on Windows. Other hosts are left out, and the
  dialog says how many. A host without the interpreter fails.
- Stored sealed with the KEK, as bulk commands are.
- **No versions.** Each change and each run has the full text in the activity log, and each run keeps its own. The script
  shows who changed it last and when. Whoever saves an outdated copy is told so and overwrites nothing.
- **No parameters.** See question 2.

### Who may do what

`hosts:exec` for everything: read, write, run, schedule, delete. Whoever has it can run any text on every
host of the project already, so a finer split would protect nothing. Viewers do not see scripts.

**A schedule runs with the right of whoever saved the script last**, with the text, the hosts
or the time: the form shows all three, so who saves it answers for all three. Hence nobody's text runs with somebody else's
right. The right is checked when a run starts and again before each host. When that user, their role or the access token they used is
gone, the schedule turns off, says why, and opens an alert. Anybody with the permission opens it, reads it and saves it to
take it over.

By hand, a script runs with the right of who starts it, on its hosts or on those ticked in the host list, where
*Run command…* gets a choice of saved scripts.

### A scheduled run

- **When:** every day, or on one day of the week, at a time in a time zone. The leader moves `next_run_at` first and creates
  the task after that: a crash in between loses a run and never doubles one.
- **Server was down:** a run that is up to an hour late is made up for, a later one is not. A cleaning meant for 3 at night should not
  start at 10 in the morning. (An inspection only reads, so it always catches up.)
- **Hosts:** those that match at that moment, approved and not archived. No limit of 500.
- **Offline host:** `offline`, not run later, and no failure. The run shows it and has *Retry*.
- **Overlap:** while the last run has unfinished hosts, the new one is left out, and the script says so. No task is made for it.
- **Output:** 16 KiB each of output and errors for a host, as today. The last 30 runs of a schedule are kept, or fewer
  with `bulk_tasks.retention_days`. The activity log keeps text and counts for longer.
- **Connection lost:** `unknown`, as for commands now. The script may have run.

### Alert

A new built-in rule *Scheduled script failed*, medium, on by default. **One alert for each script**, not for each host: "Clean old logs
failed on 3 of 40 hosts: web-1, web-2, web-7", with a link to the run. A run without failures resolves it. A schedule that
turned itself off uses the same rule. Reading it needs `hosts:exec`. An alert without a host is new for the list, the
page and the channels: `host_id` is empty.

This is also the comparison with the run before that #615 asks for: failed now, and good again. Comparing output is left out.

### Ready-made scripts (#647)

Ten files in `internal/readyscripts`, compiled into the server, with a catalog that has the name, what
it changes and the systems it was tried on. The page only copies one with `POST /scripts`: there is no link back, no
update of copies and no table. Plain `sh`, so they run on Alpine too. `DELETE=no` in the first line of what deletes is the
preview: no second script and no parameter. They stop with an error on a system they do not know.

Tried as root in containers of Debian 12 and 13, Ubuntu 22.04, 24.04 and 26.04, Rocky Linux 9 and 10, AlmaLinux 9,
Fedora 43 and 44, Alpine Linux 3.23, Arch Linux, openSUSE Leap 15.6 and 16.0. That Docker and the timers of the updates
start was tried with systemd on Debian 12, Ubuntu 24.04 and Rocky Linux 9 only. Not tried: Red Hat, CentOS, OpenRC, that an update
installs at night, a restart of the host.

### New hosts (#649)

`new_hosts` of a script, beside its schedule: once on each host that comes later. It takes the same way as a scheduled run
(`runAsSaved`): the right of who saved it, checked again, `stopped_at` and the alert when it is gone, a bulk task as the result.

- **The table `script_new_hosts` has the hosts that are no longer new to a script**, not a list of the new ones. Turning
  it on puts every approved host there, and confirming a host as reinstalled puts that one there. So nothing has to happen
  at the approval, and a server that was down misses nothing.
- **The row and the bulk task are stored in one transaction**, and the key is script and host. Two servers that both
  look create one run. After that the bulk task has its own claim for each host and survives a restart.
- Nothing was sent (offline, or cancelled by the loss of the right): the host is new again after a minute. It may have been sent (`unknown`): it is
  not run again, the alert tells. *Retry* takes over the row, so the page of the host shows the latest try.
- The leader looks every 10 seconds, not at an event: approval, link, plugin and tag come in any order and on any server. It waits for
  the plugin that runs commands, and up to two minutes for the machine ID that would show an old host.
- The alert is a second one for the script, as a schedule without failures says nothing about the new hosts.

## Installing updates (#616)

It is two kinds of bulk task, `package_check` and `package_install`, with a script that is part of the server. So the engine is the same, but it is not a row in the
list of scripts: nobody can edit it, it has to survive a lost connection, and it has a result that is more than text. No
plugin changes, as it goes through the same command call.

1. **Check.** *Install updates…* on a host's *Updates* or for ticked hosts: security updates or all. A
   first task refreshes the package lists on each host and simulates. It installs nothing.
2. **See.** Its page shows how many packages change on each host, and for a host each package with old and new version, what is new,
   what is held back, and what would be removed.
3. **Install** on the hosts of that check, if it is not older than a day: 5 at a time, stop after 1 failure (both fixed), restart or not.
   The host works the list out again by the same rule, and the result says what really changed.
4. Afterwards the server collects `package_audit` for that host again, so the finding goes away.

| | apt | dnf 4 and 5 |
|---|---|---|
| Refresh | `apt-get update` | `dnf makecache` |
| Security | names from `apt list --upgradable -a` with a suite ending in `-security`, as #451 counts them, then `apt-get install --only-upgrade --no-remove <names>` | `dnf upgrade --security` |
| All | `apt-get upgrade --with-new-pkgs`, which removes nothing | `dnf upgrade` |
| Simulate | the same with `-s` | the same with `--assumeno` |
| Held | names of `apt-mark showhold` are left out and shown | dnf leaves out what is locked or excluded |
| Lock | `DPkg::Lock::Timeout`, and `apt-get update` is tried again, for 5 minutes, then `busy` | dnf waits; the time limit ends it |
| Configuration files | `DEBIAN_FRONTEND=noninteractive`, `--force-confdef`, `--force-confold`: a changed file stays, the new one is beside it as `.dpkg-dist` | rpm never asks: `.rpmnew` |

Tried in containers (Debian 11 and 12, Ubuntu 22.04 and 24.04, Rocky Linux 9, Fedora 40 and 41):

- `apt-get upgrade <names>` upgrades **everything**, not only the names. Hence `install --only-upgrade`.
- That refuses to run when one name is held, so held names have to be taken out first.
- It also marks the packages as installed by hand, so they would never be cleaned up. The script marks them `auto` again.
- `DPkg::Lock::Timeout` waits for the lock of dpkg, but not for that of the lists: `apt-get update` fails at once.
- `--security` of dnf 5 has to come after `upgrade`.

Tried with a server and agents, in containers with and without systemd:

| What happened | Result |
|---|---|
| The agent was stopped or killed during the install | The install went on, and succeeded |
| The server was killed during the install, and started again | `unknown`; the retry found the same run on Ubuntu, Rocky and Fedora |
| `unattended-upgrades` held the lock | It waited, then installed |
| A changed configuration file | Kept and named, on Debian and Rocky |
| A restart was needed: ticked, not ticked | Restarted and came back; said so and did not restart |
| The host never came back from its restart | `not_back` after 10 minutes |
| The host was killed during the install | `interrupted`; the retry repaired dpkg and went on |

Not tried: an agent that is upgraded during an install, only its stop and kill; a virtual machine or real hardware.

**A connection that breaks.** The update does not run under the agent: `systemd-run --unit=platypus-update-<time>` starts it, without
systemd `setsid`. It writes its output and exit code to `/var/lib/platypus-update`. The server asks every few seconds
until it is done, for up to an hour, and simply goes on when the agent is back. So a restart of the agent does not stop it either.
If the *server* restarts, the host becomes `unknown`; *Retry* finds the update that runs or ended, and starts no second one.

**Restart.** Never, unless "Restart if needed" is ticked. Then the host restarts when the collection says that it is needed, and counts as done
when its agent is back within 10 minutes, else as failed (`not_back`), which stops the others. Services: packages restart their own;
`needrestart` only lists and restarts nothing.
In a container it is not known whether a restart is needed, so none happens.

**Not possible:** an agent that is not root, and hosts without apt or dnf. They fail in the check, with the reason,
and the install leaves them out. So does a host whose dnf repositories have no advisories, if only security updates were asked for. Permission:
`hosts:exec`.

## Left for later

Of what #615 asks for:

- **Versions of a script**: who changed it last is shown, earlier texts are in the activity log only.
- **Parameters**: two scripts do for 7 and 30 days. If they come, as environment variables and never pasted into the text.
- **Comparing the output of two runs**: the alert says "failed now" and "good again", no more.

And: several schedules for a script, cron syntax, hourly and monthly, catching up for offline hosts, steps and conditions,
scripts from Git, MCP tools.

For updates: choosing single packages, updates on a schedule (the systems have
`unattended-upgrades` and `dnf-automatic`), zypper, pacman, apk, yum on RHEL 7, Windows, undoing.

## Storage and API

Migration 000128 (#649): `scripts.new_hosts`, `bulk_tasks.new_hosts`, table `script_new_hosts`. Migration 000125: table `scripts`; `bulk_tasks` gets `script_id`, `scheduled` and `stop_after`. #616 needs none, so
000126 is free. Under `/api/v1/projects/{pid}`: `scripts` (list, create, change, delete), `scripts/{id}/run`; `package_updates/check` and
`package_updates/install`. Runs are bulk tasks and need no new routes. All of it is in the activity log.

## Pictures

| | 1440 | 390 |
|---|---|---|
| Scripts, beside *Tasks* | ![](saved-scripts/1-scripts-1440.webp) | ![](saved-scripts/1-scripts-390.webp) |
| One script with its runs | ![](saved-scripts/2-script-1440.webp) | ![](saved-scripts/2-script-390.webp) |
| The form | ![](saved-scripts/3-form-1440.webp) | ![](saved-scripts/3-form-390.webp) |
| What will change | ![](saved-scripts/4-check-1440.webp) | ![](saved-scripts/4-check-390.webp) |
| Installed, stopped after a failure | ![](saved-scripts/5-install-1440.webp) | ![](saved-scripts/5-install-390.webp) |
| Ready-made scripts (#647), as built | ![](saved-scripts/6-ready-1440.webp) | ![](saved-scripts/6-ready-390.webp) |
| The form with new hosts (#649), as built | ![](saved-scripts/7-new-hosts-form-1440.webp) | ![](saved-scripts/7-new-hosts-form-390.webp) |
| The page of a new host, as built | ![](saved-scripts/8-new-host-1440.webp) | ![](saved-scripts/8-new-host-390.webp) |

## Decisions

| | |
|---|---|
| No versions, no parameters | The owner of the project |
| `hosts:exec` for scripts, schedules and updates, so operators do all of it | The owner |
| One schedule for each script | To have a second one, copy the script |
| A host that was offline does not run it later; a run that the server missed is made up for within an hour | |
| 30 scheduled runs are kept | |
| One alert for each script | |
| A host that comes while a script is stopped gets it when somebody saves the script again | It is still new, and nobody would remember it |
| 5 hosts at a time, not fixed groups | |
| *Activity → Scripts*, beside *Tasks* | |
