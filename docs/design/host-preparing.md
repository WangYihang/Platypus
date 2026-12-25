# A new host while its plugins are installed (#677)

**Status: proposed**, nothing is built. The web UI shows how far a new host is
and when it can be used.

## Today

After an agent connects, the server installs the system plugins, one after
another: 31 for Linux (9.8 MB), 17 for Windows (3.9 MB), 16 for macOS (4.5 MB).
At most 8 hosts have their turn at once; a host that takes over 5 s gives its
place up and goes on. The agent checks hash and signature, writes the files and
loads the plugin; it compiles it at the first use. After an upgrade of the
server, every plugin with a new version goes the same way at the next connect.

- The plugin for commands and the terminal is the 18th, that for files the 16th.
- A failed installation is only a line in the server's log. It is tried again
  at the next connect, and nobody is told.
- No event and no timeline entry speaks of plugins. The page of the host is
  read again every 15 s, and says "install the plugin" in the meantime.

Measured with a real server and agent on one shared, busy machine (4 cores,
development build), in seconds from the connection. "First" is with the three
plugins for commands and files moved to the front. Terminal, commands and files
were tried every 60 ms, which itself costs time; one to three runs each.

| Host | Order | Terminal | Commands | Files | All 31 |
|---|---|---|---|---|---|
| as is | today | 1.2-2.1 | 1.2-2.1 | 1.4-2.2 | 1.6-2.5 |
| as is | first | 0.7-1.0 | 0.7-0.9 | 1.0-1.5 | 1.8-2.8 |
| a tenth of a CPU | today | 13.9-14.7 | 14.1-14.3 | 16.1-17.2 | 19.0-19.7 |
| a tenth of a CPU | first | 5.4-6.0 | 5.6-6.1 | 8.7-9.9 | 18.3-19.1 |
| 5 Mbit/s, 100 ms | today | 13.1-16.7 | 13.1-16.7 | 12.2-15.4 | 21.3-27.5 |
| 5 Mbit/s, 100 ms | first | 1.1-2.0 | 1.6-2.0 | 2.5-2.8 | 20.9-22.5 |

## 1. The order

`sys-process`, `sys-files-read` and `sys-files-write` go first, before the
plugins chosen for the host. This is the largest gain and needs no UI: on the
slow line the terminal opens after 1-2 s, not 13-17 s. The total stays the same.

## 2. The state on the server

One row per host, `host_preparation`, in the shared database: any replica can
answer, and it survives a restart. The replica that holds the agent writes it at
the start, at most once a second, at a failure and at the end. An ordinary
reconnect with nothing to install writes nothing.

If the link or the replica is lost, the round goes on at the next connect with
what is missing. The row is shown as running only while the host is online and
the row is younger than 30 s; the writer renews it every 10 s.

`GET …/hosts` and `…/hosts/{id}` get `preparing`, absent when there is none:

| Field | Meaning |
|---|---|
| `kind` | `first` or `upgrade` |
| `state` | `waiting` (for its turn), `running`, `done`, `failed` |
| `total`, `done`, `current` | plugins of this round, ID of the one being installed |
| `basics_ready` | terminal, commands and files can be used |
| `started_at`, `finished_at`, `seconds_left` | the last absent until it is honest |
| `failed[]` | plugin ID, reason as a code, detail, time |

## 3. Live in the UI

No new event. `hosts.changed` and `host.online` tell that a host arrived; they
come from a look at the database every 3 s, so a fast host is often ready before
the page knows of it. An open host page and the add-host dialog read the host
once a second, only while `preparing` runs. The list follows `hosts.changed`,
which has to count the start and the end of a round as a change.

- **Estimate**: bytes left divided by the bytes per second so far, after 3
  plugins, 1 MB and 1 s. Before that only "2 / 31". Rounded up; over 10 s in
  steps of 5. The dialog and the page show the same number.
- **No flicker**: nothing in the first second of a round. What was shown stays
  for a second, then says "ready" for a second. The bar never goes back.
- **Upgrade**: a bar only on the page of the host; the host stays usable.

## 4. Terminal, files, commands

They build on the repair in v2.2.0: a request in the first seconds waits for its
plugin. The UI says why it waits, and goes on by itself. The terminal keeps what
is typed. Pages of plugins not there yet show the progress, not "install the
plugin". A command for many hosts waits per host. If the plugin failed, all of
them say so at once.

## 5. Failure

The other plugins go on. The server tries a failed one once more at the end of
the round. If it fails again, the page names it, the reason in plain words and
"Retry", which installs only what is missing. Reasons are few codes with a text
each (no space, timeout, signature, refused by the host); the detail is one
click away.

## 6. Timeline

Entries by the system in the source Platypus: one when a host is prepared ("31
plugins in 4 s", or "30 of 31"), one per plugin that finally failed, one per
upgrade round. A retry is an entry of the person. Never one per plugin.

## 7. Rights

`hosts:read` shows the bar, the numbers and that something failed; `plugins:read`
the names and details; `plugins:manage` "Retry". The timeline needs
`activity:read`, as today.

## 8. 272 hosts at once

8 at a time, about 1.5 s each when every plugin is new: the last is done after
some 50 s (calculated, not measured). It shows "waiting" until its turn. At most
8 to some 20 writes a second; one list query per browser every 3 s, as today.

**Left out**: several plugins at once, compressed plugins (gzip would send 37 % of the bytes
on Linux), a new event type, one timeline entry per plugin.

## Questions for the owner

1. Install the plugins for terminal and files first? **Recommended: yes**, at once.
2. Does the add-host dialog stay open and show the arrival, instead of closing
   with "Done"? **Recommended: yes**; closing it stays possible.
3. Show an upgrade round in the list of hosts too? **Recommended: no**.
