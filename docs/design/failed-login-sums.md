# Sums of old failed logins

**Status: accepted and built** (#684). A host with sshd open to the internet gets thousands of
failed logins a day, and each one was kept for ever. After a month nobody asks for the single
attempt, only who tried it, how often and when.

**A failed login is kept one by one for 30 days. After that one row stays per hour, host,
address and user, with the number of attempts. Logins that worked are kept one by one for
good**, as are sudo, su, boots and shutdowns.

## The row

A sum is a row of `host_auth_events` like the others, so that search, time line, counts and
exports find it without a second query.

| Column | In a sum |
|---|---|
| `times` | how many attempts |
| `sum_from_us` (migration 161) | the first of them; 0 in a row that is no sum |
| `ts_us` | the last of them |
| `event_key` | the hour and a hash of what the attempts share, so that a later step finds the row and adds to it |

- Log (`source`), kind, address, host name, user and reason are the same for all of a sum. The kind
  is part of it, because sshd writes several lines for one attempt, and the counts by day and kind
  must stay as they were. The port, the process, the method and the key of the attempts are lost.
- The records that other logs have of the same attempt (`dup_of`) go with it.
- `disconnect` with a reason is summed too: sshd writes it for a connection that ended before a
  login, once for nearly every attempt.
- An hour is one of UTC, and never in two days.

The API has `sum_from_us` on such a row, a CSV export the column `sum_from`, and the web UI says
"Sum of one hour, first at 14:02:11".

## When

The hourly cleanup (`internal/inventory/gc.go`) does it last, `SumFailed` in
`internal/storage/auth_events_sum.go`.

- **Older than 31 days, not 30**: rules of alerts look back 30 days, and from there up to a day
  further. In a sum all attempts have one time, which would look like an attack.
- **Stored for a day or more.** A collection that broke off reads its part again and has to find
  what it had stored.
- **500 at a time**, each step a transaction of its own that deletes and adds up. It counts what it
  deleted itself, so two servers can do it at once. After each step it rests for as long as the step
  took, so half of the time is free for others.
- A partial index has only what is still to be summed, so an hour without work costs one look per host.

## Not counted twice

Each collection reads a log again from 65 minutes before its last record. In a log without
anything new these records can be older than a month, and their keys are gone. So the collector leaves
out what is older than 31 days **and** was read before. A host that was off for longer brings
old records that are new: they are stored, and summed a day later.

One case is left: a log that could not be read for more than a month, and then can. Its records of
the attempts that another log has are not recognized any more and count as well.

## Measured

480,000 rows of 120,000 attempts (three lines in the journal and one in `btmp` for each), 20 addresses at a time, a fifth
of the names from a dictionary of 3,000; 4 cores, while another client wrote all the time:

| | SQLite | PostgreSQL |
|---|---|---|
| Time | 46 s | 64 s |
| Rows left | 1 of 4 | 1 of 4 |
| Longest wait of the other writer | 0.09 s | 0.17 s |
| An hour with nothing to do | 0.6 ms | 9 ms |

How much it saves depends on the attackers: an address that tries one name again and again leaves
one row an hour for each kind, a name that is tried once leaves a row of its own. The migration adds an index, about 0.5 s
for a million rows. The first run after the upgrade works through all that is there, some 20 million rows an hour. The file of the
database does not shrink; the space is used again.

## Decisions

| Question | Decision | Reason |
|---|---|---|
| A table of its own? | No | Every reader would need both, and pages in one order |
| A setting? | No | `inventory.auth_events_retention_days` still deletes all of it earlier |
| One row for all kinds? | No | The counts of the past would change |
