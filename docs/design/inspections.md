# Scheduled inspections (#470)

**Status: built.** For users: [inspections](../inspections.md). An inspection is a named set of checks for some hosts,
on a schedule. Each run stores a result per host and check, to compare with
the run before.

## What exists, and what is missing

| Exists | Used for |
|---|---|
| SSH, autostart, containers, credential files and network security, collected every 1 or 24 hours. Rules in Go turn them into findings with severity, evidence and remediation | Nearly all checks. They are not judged a second time |
| When each kind was last collected, the last error, what was incomplete (`host_inventory_status`, heads) | "Unknown" instead of a false "passed" |
| Disk, memory and CPU by the minute (#553) | Disk check |
| Listening ports with program and address (#477) | Allowed ports |
| Tags and `AlertScope` | Choosing hosts, as in alert rules |
| Alerts on new findings, disk and offline hosts | They tell at once. An inspection does not open alerts |
| Channels with events (#549) | "An inspection ended" |
| Stored host reports (#471), bulk tasks | Not used: a report is one host in depth, and a run starts nothing on hosts |

**Missing:** what *should* hold (findings only say what is wrong now, and
nobody can show that a host was fine in March), a schedule for it, and history. Alerts say "this is new"; an inspection says "12 of 80 hosts fail".

## Checks, first version

A check reads stored data and has a parameter or two. Its result is one of:

| Result | When |
|---|---|
| `passed` | The data is fresh and complete, and nothing was found |
| `failed` | A finding of the group at or above the severity (default medium), or the limit is passed |
| `warning` | Only findings below that severity |
| `unknown` | Never collected, older than the check allows (default 48 h) or incomplete, whether because collection is switched off, the plugin is missing or the host is offline. With the reason, never counted as passed. What was found nevertheless still fails |
| `not_applicable` | The kind does not exist for the host's system |

| Check | Fails on | Parameters |
|---|---|---|
| SSH logins | findings on root, password and empty-password login | severity |
| SSH keys, SSH server | weak, unrestricted, shared or badly protected keys; the other SSH findings, such as weak ciphers | severity |
| Sudo, Persistence | the sudo findings of autostart; the other autostart findings | severity |
| Containers, Credential files | their findings | severity |
| Exposed services | findings on services and firewall | severity |
| Certificates | expired or expiring | severity |
| Allowed ports | a listener reachable from outside whose port is not in the list | ports |
| Disk | a mount at or above P % in the newest minute stored | P (90) |
| Hardware | findings on hardware and kernel (#449) | severity |
| Updates | pending security updates, old package lists, a needed restart (#451). Unknown when it is not known which updates fix a security flaw | severity |
| Package sources | repositories that are not signed, or that others can change (#451) | severity |

A check names its findings by group in Go; a test fails when a new rule is in
no group, or a new kind of findings has no check. A result keeps up to 5
findings (id, severity, title) and the total, and the time of the data. **Evidence is not copied**: the link to the host's
view has it, under that view's permission.

**Not in the first version, though the issue names them:**
- **Persistence drift.** Only the last collection is stored, so a new cron job
  that no rule objects to is not seen. Recommended as the next step.
- **Kernel settings, SUID files.** Only the security scan has them, and it
  runs when a person starts it: see decision 1.

## Running

- **Schedule:** daily or weekly at a time in a time zone, or by hand only.
  The leader looks every 2 seconds, and moving `next_run_at` in the transaction
  that creates the run lets one server win. After an outage one run is made
  up for, not all. A run that is still going stands for the one that is due.
- **A run** takes the hosts in its scope at the start, approved and not
  archived, and evaluates 100 at a time in a transaction each. It reads only
  the database, also for offline hosts. After a restart it continues with the
  hosts that have no result. One run per inspection at a time.
- The run stores the checks and scope as they were, so later edits do not
  change old results.
- At most 20 inspections in a project.

Measured on 4 cores with every kind of data on each host, the first 11 checks, two
of them failing and three a warning on every host, compared with a run before
(`go test ./internal/inspections -run '^$' -bench . -benchtime 1x`):

| | SQLite, 1,000 | 5,000 hosts | PostgreSQL, 1,000 | 5,000 hosts |
|---|---|---|---|---|
| A run | 0.24 s | 1.4 s | 0.43 s | 2.3 s |
| First page of results | 1 ms | 2 ms | 26 ms | 120 ms |
| A filter that nothing matches | 27 ms | 200 ms | 32 ms | 140 ms |
| Deleting a run | 10 ms | 100 ms | 5 ms | 30 ms |

## Storage (one migration)

`inspections` (name, checks, scope, schedule or none), `inspection_runs`
(definition as it was, times, counts, who started it), `inspection_hosts`
(run, host, name, times of its data) and `inspection_results` (run, host, check, result,
reason, findings). **Only results other than `passed` have a row**; passed is
a host of the run without a row. 1,000 hosts daily, two rows each: about 1.1
million rows a year with the hosts. `inspections.retention_days`, default 0.

Comparing joins the run before: *newly failed*, *fixed*, *still failing*, *no
longer known*. Hosts and checks that only one run has are named.

## API, permissions, UI

- Under `/api/v1/projects/{pid}`: `inspections` (list, create, change,
  delete), `inspections/{id}/run`, `inspections/{id}/runs`,
  `inspection_runs/{id}` and `inspection_runs/{id}/results` (filter by result,
  check, host and change; paged in SQL), CSV of the same. MCP: list runs and
  read results.
- Reading needs `hosts:read`, and per check what its source needs
  (`inventory:read`); the page says how many are left out. Running by hand:
  `hosts:scan`. Changing: see decision 2. All in the activity log.
- Channels get the event `inspection.ended` with counts, no host names;
  the inspection can leave out runs in which nothing fails that did not fail
  before. A host or check that is new counts as such.
- **UI:** *Security → Inspections*: the list, a run with counts, changes and
  table, and one form. A template "Baseline" fills in all checks but Allowed
  ports; nothing is on by itself.

## Decisions

1. **Collect first?** Recommended: no; a run judges what is stored and says
   how old it is. Later an option can start the security scan before it.
2. **Who may change inspections?** Recommended: `alerts:manage` (admins), as
   for rules, rather than a new permission.
3. **Exceptions** (this host may allow root login)? Recommended: not yet; an
   excluded tag does it. An exception needs a reason and an end date.
4. **Package updates:** an issue of its own? Recommended: yes. Done: #451 collects
   them, and two checks judge them.
