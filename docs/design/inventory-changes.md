# Inventory changes (#453)

**Status: all steps are built**; it is
described in [Changes](../inventory/changes.md#changes). What appeared, went or changed on a host
since the last collection, as rows the host's timeline (#468) can read.

## What exists

| Question | Answered today by | Missing |
|---|---|---|
| New or worse finding, new SSH key, suspicious login | [Alerts](alerts.md), with a *baseline* per host and source | A record when no rule applies: rule off, severity below it, key removed |
| Who logged in or ran sudo, when | `host_auth_events`, one row per event with its own time | nothing |
| Which command is new | `host_command_history.first_seen_at_unix` | Reliable only while the file grows: rows are keyed by position, so a shell that trims its file makes old commands new |
| Which file changed (content) | #466, not built: hashes against an approved baseline | the whole of #466. It is not repeated here |
| What differs between two hosts | [Compare](../inventory/changes.md#comparing-hosts) | differences in time |
| New program, variable, cron job, container, sshd setting | nothing: each collection replaces the last | **this design** |
| New listening port | nothing: read live, or by *Read now* in Compare | a scheduled collection, then this design |
| Host went on or offline | alerts of `host_offline` only. `agent_connection_events` exists but nothing writes it | left to #468 |

So logins, commands and findings get **no** change rows; #468 reads them there.

## Where changes are found

In the alerts engine, not in a second one. It already gets a revision for a
collection (new: also of `environment`), runs on the leader, and commits
baseline and result together, so nothing is written twice. Two additions:

- `alert_sources.items`: what was known, compressed: per item its title, place
  and fields. A text over 1 KiB and an environment value (step 2) have an HMAC
  digest, whose key is derived from the KEK: a copy of the database alone does
  not let anyone guess them. A column of its own, so an older replica leaves it
  alone.
- `AlertChanges` also carries change rows, written in the same transaction.

A kind gives one function: its items (type, key, title, user, fields) and what
it could not read. Comparing, limits and storing are shared (`internal/changes`).

| Kind | Item | Key | Fields compared |
|---|---|---|---|
| `environment` | program | executable, user; for an interpreter also its script | working directory |
| | variable | program or file, name | value: **only that it changed** |
| `ssh_audit` | accepted key | user, fingerprint | options |
| | sshd setting | match block, keyword | value |
| `autostart` | entry | kind, path, name, user | command, schedule, enabled, owner, mode |
| `containers` | container | runtime, pod or name | image, command, flags |
| `network_security` | port | protocol, address, port; from 32768 on the program | programs, reach |
| #449, #478, #448/#452 | disk, module, credential file, firewall rule set, tool, repository | as in their lists | per kind |

**Never compared:** PIDs, times, container ids and state, sizes, line numbers,
kernel threads, and a fixed list of variables that differ per login or start
(`SSH_CONNECTION`, `INVOCATION_ID`, `PWD`, …).

**Against false changes:**

- **First collection:** becomes the baseline, no rows. So does a kind whose
  collector or rules changed what they report (a version in the baseline).
- **Not read is not gone.** Items of a place that was not read (cut snapshot,
  account skipped, runtime silent) stay in the baseline. An item first seen in
  a place that was not read before has `after_at` 0: it may be older.
- **Programs and ports come and go.** *Removed* is written after two
  collections without the item; *added* only if it was not seen for 30 days. A
  nightly job is one row, and *removed* is written again only after it was
  back for 30 days. What lives only between two collections stays unseen.
- A new program or file is one row, not one more per variable. One item gone and
  one new under the same path (an edited cron line) is `changed`.

## One row for all kinds

Table `host_inventory_changes`, by host and by project; deleted with the host.

| Column | Meaning |
|---|---|
| `seen_at` | when the collection saw it. **The order of a timeline is `(seen_at, id)`** |
| `after_at` | the collection before; it happened in between. 0 = not known |
| `host_time` | what the host says (mtime, process start), or 0. Shown, never sorted by: a host can lie |
| `kind`, `item`, `change` | `autostart`, `entry`; `added`, `removed`, `changed` or `many` |
| `item_key`, `title`, `place` | the key, hashed when long; "Cron job in /etc/cron.d/x"; its path or name |
| `username` | whose it is, or empty. **Not who did it**: that is not known |
| `severity` | the worst flag the item carries (autostart, containers), else `info` |
| `details` | per field that changed its name, before and after, each at most 1 KiB, and whether it is private |

- **Environment values are never in a row**, an alert or a log. The baseline has
  only their HMAC digests, which no API returns.
- Commands in `details`, those in key options and sshd settings too, are masked
  when read as in the kind's view (`inventory:secrets`, policy). Titles have none.
- **For #468:** logins, commands and alerts map to the same shape at read time
  (`after_at` = `seen_at`: exact). #466 should write its changes here as kind
  `file_integrity` and keep only its approved baseline itself. The link to the
  source follows from `kind` and `item_key`.

## Limits and retention

- At most 200 rows per collection and item type; the rest is one `many` row with
  counts. A baseline holds what a collection may bring, and up to 8 MiB of what
  was not read again.
- `inventory.changes_retention_days` = 180, `inventory.changes_max_per_host` =
  20,000, both through the existing GC. `0` turns a limit off.
- Load: a collection with the same content hash is compared only while an item
  waits for its second absence. The environment is measured in step 2.

## Reading and notifying

- `GET hosts/{hid}/changes` and `GET inventory/changes` (project), filters
  `kind`, `change`, `severity`, `user`, `q`, `since`, `until`, cursor;
  MCP `list_host_changes` and `list_inventory_changes`. Needs `inventory:read`; views are audited.
- Host page: **Changes**, newest first, "between 09:00 and 10:00", with a link.
- One new alert rule, `item_new`, for chosen items (program, autostart entry,
  container, port). Keys and findings keep theirs. A message has the title only.

## Steps

1. Table, engine, `autostart`, `containers`, `ssh_audit`, API, view.
2. `environment`: programs and variables, with noise and load measured.
3. Ports, from `network_security` (#477), which has them already, so there is no
   kind of their own; then #449, #478, #448/#452 and the sources of #451.
4. The alert rule. #468 can start after step 1.

## Decisions for the owner

1. **Keep before and after of commands** (cron line, container), masked on read?
   Recommended: yes, like command history. No = only the field name.
2. **All variables** but the fixed list, or only those of files? Recommended: all.
3. **Collect listening ports** hourly, on by default? Recommended: yes, like the
   SSH audit, since a port is a way in. **They are:** with
   `inventory.access_interval_hours`. To find the program of a port the agent
   follows only open files that can be a socket, and stops when each port has
   its program. One collection takes 0.3 to 0.4 s of CPU with 4,400 open files
   and 20 ports (0.9 s if nearly all can be sockets), 2.3 to 3.5 s with 17,500
   and 1,000 ports, and 4.2 s, 0.12% of a core, with 2,000 processes, 23,000
   such files and 300 ports. A port that no process has makes it look at all.
4. **Keep 180 days?** Recommended: yes, as command history.
5. **Alert rule off by default?** Recommended: yes; every deployment would raise it.
