# Deleting people

**Status: accepted and built.** Somebody who had made a project, sent a file or changed a
setting could not be deleted: other rows referred to them, and the database refused it.

**Deleting ends every access for good, and the history keeps the right name.** The row of
the user stays, as a deleted person that only the history knows.

## What goes and what stays

| Goes, in the transaction of the deletion | Stays |
|---|---|
| password, second factor and recovery codes | what they made in projects: scripts, rules, enrollment tokens, join keys |
| sessions, tokens, a link for their password | the activity log, tasks, transfers, recordings, comments, reports |
| memberships and the role on the server | who archived, revoked, approved or changed something |
| invitations that they made, links of displays | who invited somebody |
| tunnels and other work on hosts | |

- **What they have open ends at once**: terminals, desktops, tunnels, SSH, transfers. The deletion
  asks for the same check as every loss of a right (`Tunnels.Recheck`), on every replica.
- **Schedules** of scripts that they saved last stop at the next run, with the alert that a
  schedule has stopped, as when their maker loses the right.
- The rules of before hold: nobody deletes the last global admin, the last lasting admin of a
  project, or somebody who may do more than they themselves.

## The name

The name of the row becomes `ada (deleted 1f3a9c2b)`, with 8 random hex digits. `ada` is free at
once, and may be deleted a second time.

- One place writes the mark and the same file reads it (`internal/storage/deleted_users.go`). The web
  UI shows `ada (deleted)` or `ada（已删除）` (`lib/personName.ts`); API, messages and reports have the
  whole name, by which the activity log can be filtered.
- A new user cannot take a name of this form. Whoever has had one since before keeps it and
  signs in as ever.

## Decisions

| Question | Decision | Reason |
|---|---|---|
| Delete the row, and give what refers to it to the system user | No | The history would name the wrong one |
| Copy the name into every row of the history | No | Two dozen columns, and each new one could forget it |
| The mark in the name, or a field beside each name | In the name | Every list and message that shows a name shows the mark; none can forget it |
| Erase the name as well | Not now | The history needs it. The dialog and the guide say that it stays |
| Undo | No | Memberships and tokens are gone. Make a new user |
| Who reads the row | `Names`, `FindByName` and the queries of the history | Everything else asks for users who live (`deleted_at = 0`), so a role check, a list or a sign-in finds nobody |

A test reads every column that refers to users from the schema of both databases, and deletes
somebody whom a row refers to in it. A new column that would stop a deletion fails there.
