# Host timeline (#468)

**Status: accepted for now**: the coordinator took the
[decisions](#decisions-for-the-owner) as recommended, the owner can change
them. Step 1 is built, see [Host timeline](../host-timeline.md). One list
per host of what happened on it and to it, by time: logins, commands, changes,
connections, alerts, and what people did through Platypus.

## Read in place, no new table

Each source is asked for its newest page before the cursor, through an index
that starts with the host and the time. The server merges the pages by time.
Nothing is copied.

Measured with 1 million rows per source over 180 days, 900,000 of them of one
host; one page is 50 rows, median of 15, the sources asked one after the other, with
the code of step 1:

| Page of the large host | SQLite | PostgreSQL 16 |
|---|---|---|
| First | 4.9 ms | 6.1 ms |
| Middle (after 90 days) | 4.9 ms | 5.5 ms |
| Deep (after 178 days) | 8.3 ms | 5.0 ms |
| First, with failed logins | 5.8 ms | 5.9 ms |
| First, deep; nothing in memory, the queries alone | 63 ms, 75 ms | not measured |
| One copied table, for comparison | 0.2 ms | 0.5 ms |

A copy would save about 5 ms. It would cost 1.1 GB for 6 million rows, a second write
in every source, and a second place for retention, masking and merged
duplicates.

The fast pages need four indexes:

| Index | Without it |
|---|---|
| `sessions (host_id, connected_at, id)` and `(host_id, disconnected_at, id)` | only the host is indexed |
| `alerts (host_id, opened_at, id)` | alerts are indexed by when they were last seen |
| `activities (target_type, target_id, at, id) WHERE coalesce_key IS NULL` | a page takes 0.8 s (SQLite) or 0.4 s (PostgreSQL), when 900,000 rows of a host are views of its pages |

What they cost for 1 million rows, SQLite / PostgreSQL. A write is one of 100 in
a transaction, median of three runs of 20,000, without and with the index:

| Index | Built at the upgrade | Disk | One write |
|---|---|---|---|
| `sessions`, both | 3.1 s / 1.6 s | 149 MB / 154 MB | 0.08 to 0.13 ms / 0.10 to 0.11 ms |
| `alerts` | 1.4 s / 0.8 s | 51 MB / 77 MB | 0.06 to 0.08 ms / 0.10 to 0.11 ms |
| `activities`, when none is a view | 1.7 s / 1.1 s | 51 MB / 42 MB | 0.12 to 0.15 ms / 0.13 ms, no difference |
| `activities`, when 9 of 10 are views | 0.3 s / 0.2 s | 5 MB / 5 MB | a view: no difference |

The table of 1 million activities itself has 133 MB / 174 MB. The index
`sessions (host_id)` is the start of the new ones and no longer needed; a later
migration can drop it.

## Sources

| Source | From | Time | Needs |
|---|---|---|---|
| Changes, file integrity (#466) | `host_inventory_changes` | range: between two collections | `inventory:read` |
| Logins, sudo, boot | `host_auth_events`, without duplicates | exact, host's clock | `inventory:history` |
| Commands | `host_command_history` | exact, host's clock; or a range, if the shell keeps no time | `inventory:history` |
| Connections | `sessions`: online and offline are two events | exact, server's clock | `hosts:read` |
| Alerts | `alerts`, when opened | exact, server's clock | `hosts:read`, and that of the rule's kind |
| Platypus | `activities`: terminals, commands, file writes, upgrades; no reads | exact, server's clock | `activity:read` |

- An activity names its host in three ways: by host id, by agent id, and in
  transfers the host id called an agent. All three are read. What was done under
  an earlier agent id of the host is not found.
- Live data (processes, services, ports) has no past. It appears once its kind
  is compared in #453.

## Order and cursor

- The order is `(time in µs, source, key within the source)`, newest first. A
  range is placed at its end, when it was seen.
- The cursor is the position of the last row shown, not one position per source.
  Every source goes on from it, so a source added later breaks no cursor.
- **No time:** a command counts by when the shell says it ran, else by when it
  was first seen, and is marked so. The first ones without a time that are kept
  are left out, as the first collection is in Changes: they would be thousands
  of rows at one moment. The list says so and links to Command history.
- **Wrong clock:** rows more than 5 minutes in the future are not in the list. A
  line above it says how many there are and shows them. Every row says whose
  clock it is.
- What is collected later appears at its own time, also above a page that was
  already read; reloading shows it.

## Permissions

The call needs `hosts:read`. Each source is then checked with its own
permission, also for tokens and MCP. A source the caller may not read is not
queried. The answer lists every source: whether it was read, what it needs, and
how far back it goes. The page says "Logins and commands are not shown: you need
*inventory:history*". Asking for such a source by name is refused.

A row carries the object its own API returns, made and masked by the same code
(`inventory:secrets`, policy, names that may be passwords). There is no second
masking. A view is audited once, with the sources it read. Retention stays with
each source.

## Reading

`GET hosts/{hid}/timeline`, MCP `list_host_timeline`: `source`, `severity`,
`user`, `q`, `since`, `until`, `limit`, `cursor`.

- `severity` leaves only sources that have one: changes and alerts. `user` is
  the account of a login or command, the owner of a changed item, or the
  Platypus user.
- **Search is not indexed.** Without a hit it read the 900,000 rows of each
  source in 7.6 s (SQLite) and 5.9 s (PostgreSQL), 30 days of them in 1.3 s and
  1.0 s. So a search looks at 30 days unless a range is given, and offers the 30
  before.

## UI: one new page, two fewer

| Page | Answers | Then |
|---|---|---|
| **Timeline** (host, new) | What happened on this host, and around that time? | first group of the sidebar |
| Changes (host) | the same, for one source | **merged**: `/changes` leads to Timeline with that source; its filters appear there |
| Sessions (host) | when the agent was connected | **merged** in the same way; address and version are in the row's details |
| Logins, Command history (host) | who has access, from where; what was run most; export | stay, with a link "In the timeline" |
| Activity (project) | what did people do in Platypus, on every host | stays; it is the audit log, with export |

- Days as headings; time, icon of the source, title, user, severity. A row opens
  its details, with a link to its place in the source's page.
- What one can do in Sessions stays as near as it is: play a recording, end a
  live session, the count of live ones in the menu.
- Rows of the same kind in a row are folded in the page: "38 failed logins from
  198.51.100.7, 09:00 to 09:12", "Reconnected 4 times".
- Failed logins are a source of their own (`failed_logins`), off until switched on: a host on the internet has thousands
  a day. The alert about many of them is shown.
- Alerts, logins and changes get **What happened around this time**: the
  timeline an hour before and after ([diagnosis](diagnosis.md)).

## Steps

1. Indexes, merge, API, MCP. Built.
2. Page, links, documentation; the two merged views as a change of their own, so
   that it can be taken back.

#466 needs nothing here when it writes to `host_inventory_changes`.

**Not in it:** a timeline of a whole project, export, live updates, joining an
event with its cause. **Not measured:** many readers at once, search in
`activities`, which has an index of its own.

## Decisions for the owner

1. **Read in place** instead of a copy? Recommended: yes.
2. **Merge Changes and the host's Sessions** into the timeline? Recommended: both.
   Else only Changes, and Sessions stays.
3. **Include what people did through Platypus?** Recommended: yes; whoever looks
   into an incident must tell it from the attacker.
4. **Failed logins off by default?** Recommended: yes.
5. **Say what is left out** to someone without the permission? It reveals that
   the host has such data. Recommended: yes, the menu shows it already.
