# Server status: is all well? (#682)

**Status: drawn, waits for the owner's yes. No server code yet.** *Admin → Server status* gets one sentence and a list of checks at its top.
What is there today stays below.

| Picture | 1440 | 390 |
|---|---|---|
| All well | ![](server-status/1-well-1440.webp) | ![](server-status/1-well-390.webp) |
| A disk that is almost full, and a channel that fails since yesterday | ![](server-status/2-problems-1440.webp) | ![](server-status/2-problems-390.webp) |
| Three replicas; the backup of PostgreSQL is not known | ![](server-status/3-not-known-1440.webp) | ![](server-status/3-not-known-390.webp) |
| In English | ![](server-status/4-problems-en-1440.webp) | |

`server-status/draw.mjs` draws them over the demo, on made-up data. The version at the right end of the status bar and the notice to load the
page again are drawn, but not part of the steps below.

## The page

- **States:** OK, warning, problem, not known. Each has a sign and a word, not only a colour.
- **The sentence** counts rows. Warnings and problems both count as problems. "The server runs normally" needs every row to be OK: with a row that is
  not known it says "No problem found, 1 check is not known". A full disk can fail three rows, which then count as three.
- **Order:** problems, warnings, not known, OK. Only the first three have a second line: what to do, with a link.
- **Time:** "since" for a problem, if known. Else how old the fact is: the last backup, the last message, the last look for a release.
- A check that does not apply has no row: replicas without `--cluster`, alerts without a channel, a check that is switched off.
- The warnings inside the cards *Storage* and *Backup* go, as the rows say the same.

## The checks

| Row | Warning | Problem | Not known | From |
|---|---|---|---|---|
| Database | | no answer in 2 s, wrong structure, takes no writes | | `/readyz`: `database`, `migrations`, `database_writes`; since: `DB.Saving()` |
| File storage | | folder cannot be written, bucket does not answer | | `/readyz`: `data_dir`, `objects` |
| Disk, one row each | low: less than a tenth free, 1 to 10 GB | critical: below 200 MB | cannot be asked; today such a disk is left out without a word | `datadisk` |
| Backup | older than `backup.warn_days` | | the database is PostgreSQL, which the server does not back up | `server_state.last_backup` |
| Alerts, a row for each channel that is not OK, one for all others | | the last message did not arrive | nothing was sent yet | `alert_channels`: `last_ok_at`, `last_error`; `alert_deliveries` for the number |
| Replicas | one stopped without saying so, for 1 hour | no leader | | `server_replicas`, `cluster_leases` |
| TLS certificate | ends in 14 days; one the server makes itself: in 5, as it renews it 10 days before | has ended | | the certificate in use |
| Security updates | a newer version fixes a known problem | | no answer from GitHub for 3 days | `server_state.new_version` |

- A check that fails to run, or takes longer than 2 s, is not known, except where the table says that this is the problem.
- **If the database does not answer at all, nobody can open this page.** `/readyz` and the metrics remain the way to watch the server from outside.
- `backup.warn_days` = 0 switches the backup row off, as it does with the reminder today. `updates.notice` = off does the same for security updates.
- "OK" for a channel means that its last message arrived, not that the next one will. The row shows when that was.

## What has to be stored

Most is there. Missing are three things, in one additive migration:

1. `alert_channels.failing_since`: `last_error_at` moves with every attempt, so today nobody knows since when a channel fails. Set with the first
   error, cleared when a message arrives. For channels that fail during the upgrade it is empty, and the row shows no "since".
2. `server_replicas.checks`: the results of a replica about itself, as JSON.
3. In the JSON of `new_version`, when GitHub last answered: `checked_at` also moves when it did not. No change of the structure.

Since when a disk is low stays in memory. After a restart the row shows no "since" until the state changes: no time is better than a wrong one.

## How often, and replicas

- `GET /api/v1/admin/checks` runs the checks when it is asked, with the caches that `/readyz` has (5 and 10 s). The page asks every 10 s, the status
  bar every 5 minutes, as today for the disks.
- Database, bucket, backup, alerts, replicas and security updates are the same for all replicas, so the one that answers can tell.
- **Disks, data directory and certificate belong to one replica.** Today no replica knows those of another, and only the leader warns about a disk,
  its own. So each replica checks itself once a minute and writes the result into its row of `server_replicas`. The one that answers reads them.
  Older than 3 minutes: not known.
- A replica that was stopped properly deletes its row. One that vanished is a warning until the leader forgets it after 1 hour. The server does not know
  how many replicas there should be.

## Who may see it

`admin:settings`, as the page today. A role of one's own can have it without `alerts:manage`: then the row of a project's channel says
"a channel of a project", without name, reason and link. Reasons have no secrets: the settings of a channel are never in them.

## The status bar

One notice, "2 server problems", takes the place of those for the disk and the backup. It leads to this page, only for administrators, also on a
phone. A failing channel is seen there first, because it cannot report itself. Checks that are not known are not in the bar.

## Steps

1. The migration, the checks behind the small interface (name, state, reason, time), the endpoint, with tests for each state.
2. Replicas: each writes its own results; a test with two replicas and a full disk on the other one.
3. The page and the notice, both languages, the demo, `docs/observability.md`, `database.md` and `backup.md` with their Chinese pages.
