# Search the logs of many hosts (#652)

**Status: accepted.** An order fails. Somebody types its number, chooses the 10 hosts of the shop and the last hour, and reads
what nginx, the API and the database said about it, in one list by time.

| Drawing | 1440 | 390 |
|---|---|---|
| What was found, and which hosts were not searched to the end | ![](search-logs/1-results-1440.webp) | ![](search-logs/1-results-390.webp) |
| While it runs: each host and its state | ![](search-logs/2-hosts-1440.webp) | ![](search-logs/2-hosts-390.webp) |

Logs are read on the hosts when somebody searches. The server passes them on and stores none of them.

## 1. What is searched

One search has one source, a text, a time and hosts. It is a page under *Activity*, and an action on the hosts ticked in the list.

| Source | What is read |
|---|---|
| Journal | everything, or one service such as `nginx.service` |
| A file | one path, such as `/var/log/nginx/access.log`, with its rotated and `.gz` files. Regular files only, no wildcards |
| Containers | all with one name, in Docker or Podman |

- **Hosts:** a tag, or chosen by name. Up to 100, else it asks for fewer.
- **Time:** the last hour by default, at most the last 7 days.
- **A journal entry of several lines** is found and shown whole, so a stack trace stays together.
- **Files have no common format for time.** The server knows ISO 8601, syslog and nginx/Apache, and takes the time zone of the host. A line
  without a time belongs to the one before. If a file has no times at all, its lines come last, marked *no time*.

**The text is not a pattern.** It is compared as it is, without upper and lower case. `a.b(c`, `.*` and `--help` are only
characters, so no search can make a host calculate for minutes. It goes to the host as a value and is never part of a command.

## 2. How it works

- **No plugin changes, so no signature is needed, and no new agent.** The server sends a small fixed script
  through the stream that container logs use today. The journal plugin stays as it is: its search takes a regular
  expression, and it cannot be stopped halfway.
- It is not a bulk task: those store their results in the database. It is one request, whose answer grows by
  one part for each host that is done. **Stop**, or closing the page, ends the search on the hosts too.
- With several servers it works as other calls do: the one that is asked reaches hosts that are connected to another.
- The text is the first line of the script's input, so it is not among the arguments, which every user of a host can read.
- The script has low priority on the host, reads the newest first and ends as soon as it has enough.

Tried with real agents on Debian 12, Rocky 9, Alpine 3.20 and Ubuntu 24.04, and with two servers: 150,000 journal entries took 1.0 s, a file of
250 MiB 2 to 4 s. After a stop, nothing of the search was left on the hosts within about a second.

## 3. Limits, and how they are said

| | Limit | What the page says |
|---|---|---|
| Lines | 5,000 in all, shared equally among the hosts, at most 500 each: 10 hosts get 500, 100 hosts get 50 | "only the newest 500 lines are kept" |
| Bytes | 1 MiB of lines per host; a line is cut at 8 KiB | "too much text", or a mark at the line |
| Files | the newest 256 MiB per host; 32 MiB with BusyBox, whose awk takes ten times as long | "searched back to 14:20" |
| Memory | less than 32 MiB on a host for all that reads files, measured below 8: long lines are cut in pieces, and a `.gz` is read from its start instead of holding its end | |
| Time | 30 s per host, 2 minutes in all, 25 hosts at once | "searched back to 15:22" |
| Searches | 1 per person, 4 per server | "another search is running" |

- The equal share is there so that one busy host cannot push out the others.
- **An offline host** is named at once and not waited for. **A slow host** shows what it found until then. The others are not held up.
- Hosts that were not searched to the end stand above the results, never only in a menu.
- For a file and a time that ended long ago, newer lines count towards the limits too. The page then says that it did not get that far.

**One list, newest first,** with time, host, source and text. While the search runs, the page shows the state of each host; the list appears
when all are done or somebody stops, so that lines do not move while they are read. Times are those of each host's clock: if one is wrong, its
lines are in the wrong place, and the page says that it goes by these clocks.

## 4. Who may, and what is kept

- **Permission `files:read`** (operators, admins). It already covers files and the logs of containers, for the same reason: they can contain
  passwords. It is checked at the start, and for each host again just before it is read and before its lines are shown.
- Known secrets are masked by the rules of each host, as in container logs. This cannot find every secret.
- **The text is compared again after masking.** Otherwise somebody who may not see a secret could guess it by searching for it.
- **What is shown was masked as a whole.** If the policy masks, the host sends an entry from its start to 8 KB after the text, and the server cuts it only after masking. An entry whose text comes after 64 KiB is left out in silence: "too long to check" would tell that the text is there. A host keeps at most 4 MiB of entries.
- **Activity log:** one row with who, source, time, hosts and number of lines. The searched text is kept as complete
  commands are, for those with `inventory:history` only, and a sentence at the field says so. It is not in the address of the page.

## 5. Not in the first version

- Regular expressions, "and"/"or", several sources in one search, lines before and after a match.
- Following live, alerts from logs, saved searches, export (the list can be copied).
- Windows and macOS, Kubernetes logs, hosts without systemd for the journal (their files work).
- MCP and CLI. The API is there for both.

## 6. Files

- **New:** `internal/operations/ops_log_search.go`, `log_search.go`, `log_search_times.go`, `log_search.sh`; `internal/api/log_search.go`;
  `desktop/frontend/src/pages/logs/`, `lib/api/logSearch.ts`, `locales/*/logSearch.json`.
- **Changed:** `internal/operations/service.go`, the routes of the API, `layout/nav.ts`, `routes.tsx`, `docs/permissions.md` and the guide in both languages.
  `pages/fleet/bulk/bulkActions.tsx` is also changed by #651: one entry in a menu.
- **Database:** no migration.

## Decided by the owner

1. **Linux only at first.** A search over 9 Linux hosts and `ad-ams-01` shows the 9 and says that only Linux is supported. Windows needs no
   signature later either, but a second script and tests there.
2. **The searched text is recorded in the activity log**, so that it can be seen afterwards who searched for what.
