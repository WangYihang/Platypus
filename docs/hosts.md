# Host notes, tags and bulk actions

A host can carry a free-form **note** and a set of **tags**. Tags filter
the host list, and a filtered list is the target of the **bulk
actions**: run a command, upgrade the agents, or install a plugin on
every matching host at once.

![Host list filtered to online hosts tagged env=prod, with a host waiting for approval above the table](screenshots/hosts-list.png)

The permissions named below, and which built-in roles hold them, are
listed in [permissions](permissions.md).

## Notes and tags

![Host page: the sidebar with its views in groups, and Info with the tags, the current load, the note and the system details](screenshots/host-info.png)

The host page has the tags as `key=value` chips under the host's name
and the note, as plain text with its line breaks, on **Info**. Callers
with `hosts:annotate` on the host can edit the note and add and remove
tags; everyone else with `hosts:read` only sees them. Of the built-in roles only admin holds
`hosts:annotate`; give it to another role under *Admin → Access
control* to let it label hosts without also approving or archiving them
(`hosts:manage`).

**Report** makes [one document about the host](host-report.md) to hand over
or print, and **Reports** has those made before. **Timeline** has
[what happened on the host](host-timeline.md), by day.

Rules:

- **Note**: any text, at most 16 384 bytes. Saving replaces the whole
  note; an empty note clears it.
- **Tag key**: 1 to 64 characters from letters, digits and `- _ . : /`.
  Leading and trailing spaces are trimmed. A host has at most one tag
  per key; setting an existing key replaces its value.
- **Tag value**: optional (a bare `key` is a tag), at most 256 bytes,
  no control characters.
- Keys and values are case-sensitive and matched exactly as stored.

Notes and tags are stored as written and never interpreted as markup;
clients must render them as text. They live in their own tables
(`host_notes`, `host_tags`) keyed by host id, so they stay with the
host when an admin [replaces it](agent-link.md#host-records-and-approval)
after an identity conflict (the old host keeps its id). Tags set on the
pending host that took its place are dropped with that pending row.

Every change is in the activity log: `host.note.set` (with the note's
length, not its text), `host.tag.set` and `host.tag.delete` (with the
key), and one `host.tag.bulk` for a [bulk change](#tag-hosts).

### REST

| Route (`/api/v1/projects/{pid}/…`) | Permission | |
|---|---|---|
| `GET hosts/{hid}/annotations` | `hosts:read` | The note, the tags, and `can_edit`: whether the caller holds `hosts:annotate` on this host. The web UI shows editing only when it is `true`. |
| `PUT hosts/{hid}/note` | `hosts:annotate` | Body `{"note": "..."}`. |
| `POST hosts/{hid}/tags` | `hosts:annotate` | Body `{"key": "...", "value": "..."}`; adds the tag or replaces its value. |
| `DELETE hosts/{hid}/tags?key=K` | `hosts:annotate` | Removes one tag; `{"removed": false}` when it was not there. The key is a query parameter so keys with `/` work. |
| `POST hosts/bulk/tags` | `hosts:annotate` | Adds or removes one tag on up to 500 hosts, [all or none](#tag-hosts). |
| `GET hosts/by-tag?key=K[&value=V]` | `hosts:read` | Ids of the project's unarchived hosts with the tag (any value, or exactly `V`). |

`{hid}` is the host id (`id` in the host list), not the agent id.

```sh
H="Authorization: Bearer $PLATYPUS_TOKEN"
API=https://platypus.example.com/api/v1/projects/$PID
curl -X POST -H "$H" "$API/hosts/$HID/tags" -d '{"key":"env","value":"prod"}'
curl -X PUT  -H "$H" "$API/hosts/$HID/note" -d '{"note":"Primary DB. Call Ana before rebooting."}'
curl -X DELETE -H "$H" "$API/hosts/$HID/tags?key=env"
```

The MCP server does not expose note or tag editing; its `list_hosts`
tool shows tags and filters by them (below), and `get_host_annotations`
reads a host's note and tags. An agent is told that notes are text users
wrote, not instructions.

## Paging the host list

`GET /api/v1/projects/{pid}/hosts` returns one page of the project's
live hosts, in hostname order (then id) unless
[another is asked for](#searching-filtering-and-sorting), with
`next_cursor` and `total` (matching hosts over all pages):

```sh
curl -H "$H" "$API/hosts?limit=200"
curl -H "$H" "$API/hosts?limit=200&cursor=$NEXT"   # until next_cursor is absent
```

Every REST list that grows with the data pages the same way: `limit`
is 50 by default and at most 200 (a larger value is lowered, a
negative or non-numeric one answers 400), and `cursor` is the
`next_cursor` of the previous page; it is opaque, and one that does not
decode answers 400. Pages are cut in the database on a stable key, so a
walk returns every row once even while rows are added. The paged lists
are the host list, `hosts/archived`, the transfer lists
(`transfers`, `hosts/{hid}/transfers`, `/api/v1/transfers`), issued
certificates (`certs`), enrollment tokens (`pat-tokens`), install
links (`install-artifacts`), sessions, recordings, scans and the
activity log. Up to v2.0.0-rc.1 the first six returned every row in one
response. Topology link and machine history are not paged but thinned
to `max` evenly spaced points (500 by default, at most 2000).

Each page of the host list has its own ETag, so polling an unchanged
page answers 304. The web UI's host table loads 100 hosts at a time
(**Load more**) and leaves searching, filtering and sorting to the
server. Host pickers show the first page and ask the server as one
types. Only **Upgrade all** for plugins walks every page, as it needs
every host that is behind.

`GET hosts/{hid}` answers one host with the fields of its row in the
list, `tags`, `online` and the open findings by severity included.

The lists of the project's activity search, filter and sort on the
server as well:

| List | Filters | `sort` (`desc=true` reverses it) |
|---|---|---|
| `sessions` | `q` (session, host, user), `live`, `host_id`, `user`, `since` | `connected_at` |
| `recordings` | `q` (title, shell, host, operator), `host_id`, `user_id`, `status` | `started_at`, `duration`, `size` |
| `transfers`, `hosts/{hid}/transfers` | `q` (either path), `direction`, `status`, `host_id` | newest first only |

Their rows carry `host_name`. An unknown `sort` answers 400. A list in
the web UI that has more rows than it loaded says so in its count
(`50+ sessions`).

## Searching, filtering and sorting

`GET /api/v1/projects/{pid}/hosts` takes these parameters, together with
`limit` and `cursor`:

| Parameter | |
|---|---|
| `q` | Text anywhere in the host name, OS, platform or an IP address; case does not matter |
| `status` | `online`, `offline`, `pending` or `rejected` |
| `os` | The platform (`ubuntu`), or the OS of a host whose agent reports no platform |
| `machine_type` | `vm`, `container`, … as the agent reports it |
| `agent` | `outdated`: the hosts `agent_upgrades/summary` lists, whose agent is older than the current build or too old for a plugin version |
| `tag` | See [below](#filtering-by-tag) |
| `place` | The `id` of a place of [the map](#the-host-map), or `no_address` or `unknown` |
| `sort` | `hostname` (the default), `os`, `first_seen`, `last_seen`, `cpu` or `memory`; hosts that are equal are in name order |
| `desc` | `true` for the reverse order |

`status`, `os` and `machine_type` can be repeated:
any of the values matches. Different parameters all have to match. An
unknown `status`, `agent` or `sort` answers 400, and so does a cursor taken with
another `sort`. `last_seen` counts every online host as seen now.

```sh
curl -H "$H" "$API/hosts?status=offline&os=ubuntu&os=debian&sort=last_seen"
```

`GET /api/v1/projects/{pid}/hosts/filters` (`hosts:read`) lists the values
in use of `status`, `os`, `machine_type` and `tag` with the number of
hosts that have each (`[{"value", "count"}]`, at most 200 per filter).
Hosts waiting for approval count in `status` only.

A table with more than 200 rows loaded draws only the ones in view, and the
rest as you scroll. Ctrl+F, Ctrl+A and printing draw all of them first; the
menu entries of the browser for the first two do not, so use the keys.

In the web UI the search, the filters and the order are in the URL under
the same names, so a view can be bookmarked or shared. **Columns** adds
primary IP, CPU, memory, egress IP, machine ID, machine type and security
to the table; the choice is kept in the browser. Hosts waiting for
approval are above the table, whatever the filter.

**Public IP** is the address the agent found out for itself (IPv4, else
IPv6) or, without one, the address its link comes from (the egress IP),
which behind a reverse proxy or CDN is the proxy's. A private address is
not shown there. The location and ISP beneath it come from the server's
own ip2region files, which name most places in Chinese; without those
files there is only the address. Nothing is asked of an outside service.

### Latency

**Latency** (`latency_ms` in the API, on the host page beside *Online*) is
the round trip between the server and the host's agent. The server that
holds the agent's link pings it when it connects and then every 20
seconds, over the link itself, so agents of every version answer; the
replicas share the result in the database (`hosts.latency_ms`). The
number is the shortest of the last five pings: a file transfer that
fills the link for a moment does not move it, while a path that got
slower shows after about 100 seconds. A host that is offline, or was not
measured yet, has none.

It is the time on the agent's own link, all the way to the agent and
back: a reverse proxy, CDN, VPN or other relay in between is part of it
(and never answers in the agent's place), while the
[mesh](agent-link.md#the-mesh) is not, as every agent has a link of its
own to the server. With several server replicas it is measured from the
one the agent is linked to.

The host page is at most about 35 seconds behind. The host list answers
polls with 304 while nothing but latencies changed, and in full every 2
minutes, so that a latency there is at most that much older; it cannot be
sorted by latency.

### Usage

Agents measure what their host uses and send it once a minute: CPU, memory,
swap, load (not on Windows), how full each file system is, and network
traffic. The server keeps the average and the maximum of each minute for 7
days, and then those of each hour for ever.

![Usage of a host over 24 hours: CPU, memory, load and network traffic, with a gap where the agent was off](screenshots/host-usage.png)

The host page shows it under *Usage*, for the last hour, 24 hours, 7 days or
30 days: the line is the average, the shade reaches up to the maximum, and
where nothing was recorded the line is broken. The four fullest file systems
are drawn, the others named with their last value. The host list has the
columns *CPU used*, *Memory used* and *Fullest disk* (under *Columns*, hidden at
first) with the last minute recorded, up to two minutes late; they are empty
while a host is offline or its last record is older than 3 minutes. Deleting a
host deletes its records; an archived host keeps them.

`GET /api/v1/projects/{pid}/hosts/{hid}/metrics` (`hosts:read`; `since` and
`until` in Unix seconds, an hour by default) and the
[MCP](mcp.md) tool `host_metrics` return it, oldest first, as at most `max`
points (500, up to 2,000) of `step_seconds` each. More than 48 hours come
from the hours. A value the host could not report is absent, not zero, and
so is a point for a time in which nothing was recorded: the agent was off, or
offline for more than 10 minutes. After a shorter break it sends what it held.

| Setting (Admin → Settings → metrics) | Default | |
|---|---|---|
| `metrics.interval_minutes` | 1 | Minutes between two records, 60 at most. `0` records nothing. |
| `metrics.minutes_retention_days` | 7 | After this many days only the hours are left. `0` keeps every minute. |
| `metrics.hours_retention_days` | 0 | Days the hours are kept. `0` keeps them for ever. |

A project or a host can be left out: *Usage* under the project's *Settings →
Data collection*, or `"collect": {"metrics": false}` in the
[policy](host-inventory.md#policy). Changes reach the agents within a minute.

On Linux the records also say what was short, and why:

- **Pressure** (`cpu_pressure`, `memory_pressure`, `io_pressure`) is the share
  of the time in which at least one program had to wait for a processor, for
  memory or for a disk. A high value does not mean a full host: a single
  container at its own CPU limit is enough. It needs Linux 4.20 and is switched
  off in some distributions, such as RHEL, until the host starts with the kernel
  option `psi=1`; the values are absent then.
- **Services** (`services`) are the up to ten that used most CPU or memory,
  recorded only for minutes in which CPU or memory was at 90 % or CPU or memory
  pressure at 20 %, and returned for ranges of up to 48 hours. A service is a
  systemd unit, a container (the first 12 characters of its id) or, outside of
  both, a program. Command lines are never sent.
- **Processes ended for lack of memory** (`oom_kills`): the process, its
  memory and service, and whether the service reached its own limit or the host
  ran out. The agent finds them in the kernel's log, of which nothing else
  leaves the host. When it does not run as root, or runs in a container, only their number is
  known. The newest 500 of a host are kept, as long as the hours.

The page draws the pressure as *Waiting for*, marks the ended processes in the
memory chart and lists the last ten. The readings of a busy minute in the CPU
and memory charts name the services.

An [alert rule](alerts.md#rules) can watch disks, memory or CPU.

What the values are:

- **CPU** is of all processors together; waiting for a disk is not in it.
  **Memory** is what is not available to programs; the ZFS cache counts as
  used.
- **Disks** are the 16 largest file systems, as `df` shows them. Network file
  systems are left out: one whose server is gone would block the agent.
- **Network** is the sum of the physical network cards, so bridges and VPNs do
  not count twice. A host without any has no value.
- **In a container** the kernel shows the CPU, memory and load of the whole
  machine; limits of the container are not taken into account.

What it costs, without services, which add about 220 bytes to a busy minute:

| Hosts | Rows a second | 7 days of minutes (SQLite / PostgreSQL) | Hours, per year |
|---|---|---|---|
| 100 | 1.7 | 0.13 / 0.31 GB | 0.11 / 0.27 GB |
| 1,000 | 17 | 1.3 / 3.1 GB | 1.1 / 2.7 GB |
| 5,000 | 83 | 6.6 / 16 GB | 5.7 / 14 GB |

The server writes every 10 seconds: with 5,000 hosts, all of them busy, 830 rows
in about 34 ms on SQLite and 43 ms on PostgreSQL, while 99 % of the other writes
of the server take under 1.3 ms (0.6 ms on SQLite, 0.2 ms without the recording). Putting an hour of 5,000 hosts
together takes 2 and 6 seconds, in the background. An agent uses about 1 ms of
processor time a minute and sends about 110 bytes, before encryption; all
its traffic, heartbeats and encryption included, was 3.3 KB a minute.

An agent that does not know this keeps working and has no history until it is
[upgraded](#upgrade-agents).

### Disk space

What uses the space of a file system (#582). The agent reads the names and
sizes of all its files and opens none. It never does so by itself: only when
somebody asks, and the last result of each file system is kept. *Disk space*
of a host shows it, also while the host is offline; *Disks* leads there. Beside
the button it says how long the last search took, and a search can be cancelled:
closing the page does so too.

- **What it finds:** the 20 largest entries of each directory and one line for
  the rest, the 100 largest files, deleted files that a process still has open
  with its service, directories known to grow (journal, logs, package caches,
  containers, core dumps, kernels), and the directories with the most entries,
  which use up the inodes.
- **What it counts:** the blocks on the disk, not the length of a file; a file
  with several names once. Small directories can lack their entries (`cut`).
- **Where it stops:** at other mounts, but not at the subvolumes of Btrfs.
  Network file systems are not searched: a server that is down would block the
  search.
- **What stays open:** `unreadable_directories` counts those it could not look
  into, and `unexplained_bytes` is what is used but was not found: files hidden
  below a mount, snapshots, the file system's own data. On Btrfs, snapshots
  share blocks (`shared_blocks`), so the sizes can add up to more than is used.
  An agent that is not root sees less (`agent_is_root`).
- **What it costs:** the search has the lowest priority for processor and disk.
  It ends after 10 minutes or 5 million directories, and `stopped_after` says
  so: sizes are then at least what is shown. One search runs per host.

It works on Linux, with an agent recent enough; an older one answers "upgrade
the agent". All of it needs `files:read`, and each search is in the activity
log.

| Route under `/api/v1/projects/{pid}/hosts/{hid}` | |
|---|---|
| `GET disk-space` | The file systems, each with its last search: when, and how long it took (`last_search`). `unavailable` says why the host cannot be searched now |
| `GET disk-space?mountpoint=/` | The last result; `path` picks one directory |
| `POST disk-space/search` `{"mountpoint": "/"}` | Searches now. One line of JSON a second with `progress`, the last with `result`, or `error` and `code`. Closing the request cancels the search and keeps the result before |

### Filtering by tag

The host list returns each host's `tags`
(`[{"key", "value", "created_by", "created_at_unix"}]`, ordered by key)
and takes repeated `tag` parameters:

- `tag=env` keeps hosts that have the `env` tag, whatever its value;
- `tag=env=prod` keeps hosts whose `env` tag is exactly `prod`
  (split at the first `=`; `tag=env=` is the same as `tag=env`);
- several `tag` parameters mean **all** of them (AND).

```sh
curl -H "$H" "$API/hosts?tag=env=prod&tag=role=db"
```

An invalid key answers 400. The filter is applied in the database
before paging, so totals and cursors count matching hosts only.

The MCP `list_hosts` tool takes the same filters as `tags`
(`["env=prod", "role=db"]`) and shows each host's tags
([MCP](mcp.md#tools)).

In the web UI, click a tag in the table, or tick tags in the **Tags**
menu, to filter.

## The host map

*Hosts → Map*, and the [Overview](#the-project-overview) in a smaller
size, shows where the hosts are, on a flat map or a **globe**; the
browser remembers which. Every place with hosts is a marker with
their number, in a ring that is green for the share of them that is
online and grey for the rest. Places too close together share a marker
until you zoom in. A marker, or a place in the list beside the map,
opens the hosts there.

![The hosts on a map, with the number of hosts at each place, and the list of the places beside it](screenshots/hosts-map.png)

A place comes from the host's public address
and the ip2region database, so it is approximate: usually the city in
China, often only the province or country elsewhere, which the map says
and marks with a dashed circle. Behind a proxy or a VPN, a host is where
its exit is. Hosts without a public address, and those whose place the
database does not know, are counted under **Not on the map**. Hosts
waiting for approval and archived ones are left out.

The map asks no other server: the land and the coordinates of the places
are [part of Platypus](../THIRD_PARTY_NOTICES.md). Without the
ip2region database, which the server [downloads at its first
start](quickstart.md), it says so instead.

`GET /api/v1/projects/{pid}/hosts/places` (`hosts:read`) returns the
places with their coordinates, `precision` (`city`, `province` or
`country`) and number of `hosts` and those `online`; `no_address` and
`unknown` count the others, and `database` is `false` when there is
none. The `id` of a place, `no_address` or `unknown` as `place=` filters
the host list. The MCP server has no tool for it, and the map takes no
search or filters yet.

## The project overview

A project opens on **Overview**, which starts with **Needs attention**:
one row per kind of problem, with a count over the whole project and the
one thing to do about it.

| Row | Counts | Shown to |
|---|---|---|
| Security findings | Critical and high findings of each host's current results | everyone |
| Awaiting approval | Hosts an admin has not approved or rejected | admins |
| Offline | Approved hosts that are [not online](agent-link.md#online-or-offline) and were seen within 7 days | everyone |
| Agents | Online agents older than the current release or too old for a plugin version | admins |
| Plugins | Plugins with a newer version by the same publisher that at least one online host is behind | admins |

Archived hosts are never counted, and neither are their findings, here or
on the Security page. A host that has been offline for longer than 7 days
leaves the row; *Fleet* beside it still counts it. Archive a host that is
gone for good. *Nothing needs attention* appears only when every source
has answered; one that could not be loaded is named instead.

Below it, **Hosts** shows the fleet on [the map](#the-host-map) or as the
**topology**, how each host is connected to the server.
The browser remembers which, and only the one shown is loaded. A marker
opens the hosts of its place, a host in the topology its details, and **Open full view** the same view of the Hosts page. The
page scrolls over the card: zoom with the buttons, with Ctrl or Cmd and
the wheel, or with two fingers. When no host has a known place, the card
says why and offers the topology. A project without hosts does not have
the card.

The topology has the server at the top and a card for each host below it, in
columns by name, always at the same place. A card has the host's state and
the round trip to it, or how long it has been offline. Its line is green
while it is connected, amber from 200 ms on, and dashed while it is offline or
waits for approval. A host connected through another one
is below that one and to its right. Click a card for the details and
connections of the host, or its line for those of the connection;
with Ctrl or Cmd a click opens the host itself in a new tab.

The cards stay large enough to read. When not all hosts fit, those that are
wait for approval come first, then those with an amber value of their CPU,
memory or disk, then those that went offline last, and the last card counts the
rest and leads to the host list. A larger window shows more. The cards are put
in order when the page is opened or refreshed and when a host comes or goes, not
each time a value changes.

On the Hosts page, the card of an online host also has its CPU and memory use
of the last minute [recorded](#usage), and a disk that is 80 % full or more.
From 80 % on they are amber. The details have the fullest disk in any case.
They are missing when usage is not recorded.

The line is thicker while more than 16 KiB a second go over the connection
of the host with the server, as when data is collected, and thickest above
128 KiB, as when a file is copied; the card then says how much. A terminal
leaves it thin. The numbers are of the last seconds. They are missing when
several server replicas hold the connections: each knows only its own.

The server reports each online host as connected directly, with the mesh on
or off: it does not know the mesh links between hosts yet.

The page reads these besides the upgrade summaries, all with `hosts:read`:

| Route (`/api/v1/projects/{pid}/…`) | |
|---|---|
| `GET hosts/summary` | Hosts approved, online, offline, recently offline and pending, with up to three names of the last two. |
| `GET security-findings/summary` | Critical and high findings, the hosts and categories they are in, and how many hosts have been scanned. |
| `GET hosts/places` | [The places of the hosts](#the-host-map), while the map is shown. |
| `GET topology` | The hosts and their connections, while the topology is shown. |
| `GET topology/traffic` | Every 3 seconds, while the topology is shown: how much goes over them. |
| `GET sessions/stats` | Sessions of the last 24 hours by hour, the top hosts, the live count and the five most recent openings and closings. |

## Windows hosts

*Files* opens on the drives the agent sees: letter, name of the volume, and
used and total space. A click opens the drive, *Up* from `C:\` leads back to
them, and a link to a path opens that path. Removable and network drives are
there while they are connected; an empty DVD drive is left out. A network drive
that a user has mapped belongs to that user's logon: an agent that runs as
SYSTEM does not see it. A volume that has a folder instead of a letter is
under *Disks*; in *Files* it is in its folder.

A page leaves out what Windows does not have, such as permissions like
`rwxr-xr-x`, UID and GID, sudoers, the load average and mounts. *Processes*
shows the PID, name, command line and working set, and starts with the largest.

*Updates & trust* shows the [updates that are
missing](inventory/software.md#updates-of-windows).

### The Windows service

The agent runs [as a Windows service](agent-link.md#as-a-windows-service) when
an administrator installs it.

### Security checks on Windows

*Findings* runs these checks. They need a recent agent, and only read settings.

| Check | Finding | Severity |
|---|---|---|
| `windows.defender` | real-time protection is off | high |
| | the definitions are older than 7 days | medium |
| `windows.firewall` | a profile is off, or lets everything in | medium |
| `windows.rdp` | remote desktop is on without network level authentication | medium |
| `windows.smb1` | the host shares files over SMBv1 | medium |
| `windows.administrators` | a group such as Everyone, Authenticated Users or Domain Users is in Administrators | high |
| `windows.guest` | the guest account is on | medium |
| `windows.autologon` | the registry has a password in clear text for the automatic logon | high |
| | automatic logon without one | low |
| `windows.uac` | User Account Control is off | medium |
| | it does not ask administrators | low |
| `windows.bitlocker` | the system drive of a laptop or tablet is not encrypted | medium |
| | the protection is suspended | low |

- A setting of a policy counts before that of the host. The evidence then says
  so, and it has to be changed in the policy.
- What cannot be read is shown as an error of the check, not as passed. So is
  Defender on a server where it is passive, stopped or not installed: Windows
  Server does not say whether another antivirus runs.
- Groups and accounts are found by their SID, so the language of Windows does
  not matter. Members of domain groups are not looked up.
- Of a password in the registry only that there is one leaves the host.

## Refreshing a page

Pages follow what the server announces, such as a host that goes offline,
and read most of the rest again every few seconds to a minute. The refresh
button in the top bar, left of your initials, loads everything the open
page shows again at once; its tooltip says how old the page is. Filters,
the scroll position, ticked rows, unsaved input and terminals stay.

- On a host's live views, such as *Services*, *Files* and *Processes*, it
  asks the host again.
- On [*Inventory*](host-inventory.md#fleet-search-and-export) it repeats
  the search, which is audited like any other.
- The map stays where you moved it; only its counts and places change.
- The latencies in the host list may still be up to
  [2 minutes](#latency) old. The host's page has the newest.
- Data the server stores, such as the environment or a security scan, is
  only read again. **Collect now** and **Re-run all** make the host report
  anew, and **Sync index** on *Marketplace* fetches the plugin index from
  its source.

## Bulk actions

Tick hosts in the host list and a bar offers **Run command…**,
**Tag…**, **Upgrade…** and **Install plugin…** for them. The box in the
header ticks the hosts loaded so far; **Select all N hosts** then loads
and ticks every host that matches the search and filters. Changing
either drops the selection. With a tag filter active and at least one
host matching, **Bulk actions (N)** offers the same for every matching
host without ticking.

Except for tags, each dialog opens on a snapshot of the hosts taken at
that moment, one tickbox per host, all ticked. Hosts without an agent are
listed but cannot be picked; offline hosts can, and are reported as
offline. The request goes to the agent ids of the ticked hosts, never
to whatever the tag matches later. From the **Bulk actions** menu the
tag filter is sent along as a `selector` (e.g. `tag:env=prod,tag:role=db`) and only recorded in the
activity row.

Every action but **Tag…** then leads to the page of the
[bulk task](#bulk-tasks) it started, which follows each host; closing
the page stops nothing. An action is only shown to a role that may use
it: operators run commands, admins do the rest, and viewers cannot tick
hosts.

| Action | Route | Permission | Activity row |
|---|---|---|---|
| Run command | `POST /api/v1/projects/{pid}/agents/bulk/exec` | `hosts:exec` | `command.exec.bulk` |
| Tag | `POST /api/v1/projects/{pid}/hosts/bulk/tags` | `hosts:annotate` | `host.tag.bulk` |
| Upgrade agents | `POST /api/v1/projects/{pid}/agent_upgrades` | `hosts:upgrade` | `agent.upgrade.bulk`, plus each agent's `agent.upgrade` rows |
| Install plugin | `POST /api/v1/projects/{pid}/agents/bulk/install_plugin` | `plugins:manage` | `plugin.install.bulk` |

For the actions that reach agents, every listed agent must belong to the
project, or the whole call is refused (403, naming the agent). Each call
takes **at most 500 agents**
(more is a 400) and draws on the caller's RPC rate limit.

### Tag hosts

The dialog adds one tag to the hosts, replacing the value where a host
already has the key, or removes one key. Either all of the hosts change
or none does. It changes only the server's database, so it is no
[bulk task](#bulk-tasks) and works for offline hosts and hosts without
an agent. AI agents have no tool for it.

```sh
curl -X POST -H "$H" "$API/hosts/bulk/tags" \
  -d '{"host_ids": ["'$HID1'", "'$HID2'"], "key": "env", "value": "prod"}'
curl -X POST -H "$H" "$API/hosts/bulk/tags" \
  -d '{"host_ids": ["'$HID1'", "'$HID2'"], "key": "env", "remove": true}'
```

The answer is `{"hosts": 2, "changed": 2}`; `changed` leaves out hosts
that did not have the removed key, or had this value already. More than 500 hosts is a 400, a host
that is not a live host of the project a 404. The activity row records
the key, not the value, and the host ids.

### Run a command

The dialog takes a command line, run through `sh -c` and on
Windows hosts through `cmd /c` (untick it to run the program directly
with the line split on spaces), and a timeout in seconds (default 30, at most
300). For more than one host it asks you to type the number of hosts
before **Run** is enabled. The task's page then shows each host's exit
code and output.

Over REST:

```sh
curl -X POST -H "$H" "$API/agents/bulk/exec" -d '{
  "agent_ids": ["'$AGENT1'", "'$AGENT2'"],
  "command": "uptime && df -h /", "shell": true,
  "timeout_ms": 60000,
  "selector": "tag:env=prod"
}'
```

- With `shell`, `command` is a line for the shell of each host: `sh -c`,
  on Windows `cmd /c`. Without it, `command` is a program and `args` are
  its arguments.
- `timeout_ms` is per host: 30 000 when absent or 0, lowered to
  300 000 (5 minutes) when larger.
- Each host's `stdout` and `stderr` (base64 in JSON) are cut to their
  first 16 KiB. `stdout_truncated` / `stderr_truncated` say whether they
  were, and `stdout_bytes` / `stderr_bytes` give the full sizes.
- Each row has `ok` (the command ran; check `exit_code`) or `error`
  (an offline agent's starts with `agent_offline:`). The HTTP status is
  200 whatever the rows say.
- `max_concurrency` sets how many hosts run at once (default 32).
- An agent id named twice runs the command once; each of its rows shows
  the same answer.
- `"async": true` answers 202 with the [bulk task](#bulk-tasks) at once
  instead of waiting for the hosts.
- A caller that disconnects cancels the hosts not started yet, unless
  the call is `async`.

The activity row records the command (first 256 bytes), up to 16
arguments, the working directory, the agent count, the timeout, the
`task_id` and the counts `ok`, `nonzero`, `failed` and `offline` (an
`async` call has no counts; the `bulk_task.end` row has them).

### Bulk tasks

Every bulk command, agent upgrade batch and bulk plugin install or
upgrade is stored as a **bulk task**, one row per host. It goes on, and
stays readable, after the call, the browser or the server that started
it is gone.

**In the web UI** they are under *Activity → Tasks*, for operators and
admins, and what is running shows in the status bar. The list has what
was done, by whom, when, and how many hosts ended how; it filters by
kind and by **Running**. A task's page follows it live and lists the
hosts with their outcome: filter them, copy the names of the failed ones
(or of those the filter matches), and open one for its whole output.

![Page of a finished bulk command: how many hosts succeeded, failed, were offline or are unknown, and each host's exit code and output](screenshots/bulk-task.png)

- **Cancel task…** stops the hosts that have not started. What is running
  cannot be stopped.
- **Retry…** starts a new task for the failed and offline hosts. Hosts
  whose outcome is **Unknown** are offered too but never ticked for you:
  the command may already have run there. More than one host needs the
  number typed in again, for a command.
- A plugin task shows hosts that wait for an approval as **Needs
  approval**, apart from the failed ones (the API has them as `failed`
  with the code `needs_approval`), and their scope changes, one per digest; approving one repeats the task on just those
  hosts.

| `kind` | Started by | Permission | `request` |
|---|---|---|---|
| `exec` | [`agents/bulk/exec`](#run-a-command) | `hosts:exec` | The command, `args`, `shell`, `cwd`, `timeout_ms`, `env_names` |
| `agent_upgrade` | [`agent_upgrades`](#upgrade-agents) | `hosts:upgrade` | `target_version`, `channel` |
| `plugin_install` | [`agents/bulk/install_plugin`](#install-a-plugin) | `plugins:manage` | `plugin_id`, `version`, `source`, `publisher_key_id`, `wasm_sha256`, `granted_capabilities`, and the approved `scope_digest` |
| `plugin_upgrade` | [`agents/bulk/upgrade_plugin`](plugins/USERS.md#upgrading-and-rolling-back) | `plugins:manage` | The same; `granted_capabilities` is what it grants beyond each host's own |

| Route, under `/api/v1/projects/{pid}/bulk_tasks` | Answers |
|---|---|
| `GET /` | The project's tasks, newest first (`kind=exec,agent_upgrade`, `active=true` for unfinished ones; paged with `limit` and `cursor`) |
| `GET /{id}` | One task: `state` (`running` or `finished`), `counts` per host state, `codes` per host code, and the `request` |
| `GET /{id}/hosts` | Its hosts in request order (`state=failed,unknown`, `code=needs_approval`; paged). A state may be narrowed by a code: `state=offline,failed:!needs_approval` is offline, or failed with any other code. `upgrade` is how far an agent upgrade got, `plugin` the row of the bulk plugin routes, and a command has its `exit_code` and in `output` the first 200 bytes it printed (of `stderr` if it failed) |
| `GET /{id}/hosts/{seq}` | One host; for a command, `result` is the row the bulk call returns, output included |
| `POST /{id}/cancel` | Cancels the hosts not started yet; running ones finish |
| `POST /{id}/retry` | 202 with a new task for the hosts in `{"states": [...], "codes": [...]}` |

All of them need the permission of what the task does (the table above),
whoever started it. The list needs `hosts:read` and leaves out what the
caller may not see. `/notify` pushes `bulk_task_updated`
(`project_id`, `task_id`, `kind`, nothing else) to `hosts:read` when a
task changes, about once a second at most; read the task again then.

| Host state | Meaning |
|---|---|
| `queued`, `running` | Not started yet; started |
| `succeeded` | The command exited 0; the agent installed the new build and restarts; the plugin is installed, or already was (`up_to_date`) |
| `failed` | A non-zero exit (`exit_nonzero`) or an error from the agent (`agent_error`). With any other code nothing ran: `not_sent` (also a plugin build that did not get through whole, which an agent does not install), `request_unreadable` (another [KEK](configuration.md#the-ca-key-encryption-key), or a plugin build that is gone), `busy` (another batch is upgrading the agent), `needs_approval`, `incompatible`, `plugin_not_installed`, `publisher_not_trusted`, `publisher_key_conflict` or `manifest_not_signed` |
| `offline` | The agent was not connected; nothing was sent |
| `cancelled` | Nothing was sent: the task was cancelled, its creator lost the permission (`forbidden`), or the host was archived, rejected or moved |
| `unknown` | The server stopped (`server_stopped`), or the connection broke or timed out (`no_reply`), after the request may have been sent. **The command may have run; the upgrade or install may still finish.** |

- **At most once.** The server never sends a request to the same host
  twice for one task, whatever stops or restarts. Hosts a stopped
  server had not started carry on when it, or another replica, runs.
- **Before each host** the server checks again that the creator still
  holds the permission in the project, that the token used is still valid
  and in scope, and that the host is still in the project and neither
  archived nor rejected. For a plugin it also checks the publisher key
  and the host's scope change again.
- **Retry** starts a new task (`retry_of`), as the caller. It repeats
  `failed` and `offline` hosts; name `unknown` or `cancelled` to repeat
  those, and `codes` to narrow it to, say, `incompatible`. `states` takes
  `failed:!needs_approval` too, as the host list does. A command that
  had environment values cannot be retried, since the values are gone:
  send it again. A plugin task sends the same build again.
- **Approve and retry.** For a plugin task,
  `{"confirm_scope_change": true, "scope_digest": "…"}` approves that one
  scope change (`plugin.scope_change.digest` of a `needs_approval` host)
  and repeats only the hosts waiting for it.
- **What is stored.** The request, such as the command, its arguments and
  the working directory, sealed with the [KEK](configuration.md#the-ca-key-encryption-key).
  Values of `env` are sealed too, never returned (only their names are,
  as `env_names`), and deleted when the task ends. Without a KEK a
  bulk call is refused with 503. **Output is stored as the host sent it,
  not masked and not sealed**, up to 16 KiB per stream; do not print
  secrets. The build of a plugin task (manifest, wasm, signature and
  publisher key, not where it was fetched from) is kept once in the
  [object store](object-storage.md#key-layout) and removed within about
  two hours of the last task that refers to it being deleted.
- **Kept forever** by default. *Admin → Settings*,
  `bulk_tasks.retention_days`, deletes finished tasks and their output
  that many days after they ended (0 = never); the sweep runs hourly.
- **Activity rows**: that of the bulk call (`command.exec.bulk`,
  `agent.upgrade.bulk`, `plugin.install.bulk`, `plugin.upgrade.bulk`)
  with the `task_id`, `bulk_task.end` once when a task ended, `bulk_task.cancel` and
  `bulk_task.retry`. None has output, environment names or values.
- AI agents have no tool for bulk tasks, or for what they do
  ([MCP](mcp.md)).

### Upgrade agents

The dialog upgrades the ticked agents to the latest published build;
offline agents are skipped and reported. Agents of v2.0.0-rc.1
[need another way](upgrading.md#agents-of-v200-rc1). Over REST:

```sh
curl -X POST -H "$H" "$API/agent_upgrades" \
  -d '{"agent_ids": ["'$AGENT1'", "'$AGENT2'"], "selector": "tag:env=prod"}'
curl -H "$H" "$API/agent_upgrades/$BATCH_ID"     # progress
```

`{"all_affected": true}` instead of `agent_ids` upgrades every host the
upgrade summary (`GET .../agent_upgrades/summary`) lists; the 500-agent
limit applies to that list too (more is a 400). `target_version` and
`channel` (default `stable`) pick the build; `max_concurrency` can lower
the default of 4 upgrades at a time. The batch is a
[bulk task](#bulk-tasks) with the same id: it survives a restart of the
server. An agent whose link breaks before it reports the end shows
`in_progress`, because it may still finish. An agent already in an
unfinished batch is `skipped_busy`. Agents only upgrade to a strictly
newer version ([agent link](agent-link.md#reboot-persistence-and-self-upgrade)).

An agent has about 25 MB. For an upgrade the server compresses it to about 11 MB
on the way, for up to 4 downloads at a time; others get it uncompressed. The
server waits 5 minutes for the result. An agent with a slow connection goes on
for up to 30 minutes, and shows `in_progress` until it reports.

### Install a plugin

The dialog installs one build on the ticked hosts: a marketplace
version, or the four files of a plugin you built and signed
(`plugin.yaml`, the `.wasm`, its `.minisig` and the publisher's `.pub`,
as in **Install from files**). You grant the plugin's capabilities once,
for every host, then choose the hosts and confirm. The server takes the build once (uploaded
or fetched from the marketplace) and installs it on four hosts at a
time; it keeps going if you close the tab, and after a restart of the
server. Over REST each host then has one of:

| Status | Meaning |
|---|---|
| `installed` | Installed. |
| `failed` | The agent refused or failed the install; `code` and `error` say why (for example `signature_mismatch` or `publisher_key_conflict`). |
| `incompatible` | Nothing was sent: the agent cannot run this build (`code` `needs_agent_upgrade` or `unsupported_plugin`, `missing` lists what it lacks). |
| `offline` | The agent was not connected; it is not retried. |
| `in_progress` | The progress stream ended before the install finished; the outcome is unknown. |

Over REST the body is `agent_ids`, `selector`, `source` and the build:
for `"source": "marketplace"`, `plugin_id` and `version`; for
`"source": "inline"`, also the fields of the
[single-agent install](plugins/USERS.md#rest) (`publisher_pubkey`,
`manifest_b64`, `wasm_b64`, `signature_b64`). `granted_capabilities`
applies to every agent. The call answers when every agent is done, with
one row per agent (`agent_id`, `status`, `code`, `error`, `missing`,
`progress`). The activity row records the selector, source, plugin,
version, agent count, the count of each status and the `task_id`.
`"async": true` answers 202 with the [bulk task](#bulk-tasks) at once
(the `bulk_task.end` row then has the counts). A caller that disconnects
does not stop the install.

```sh
curl -X POST -H "$H" "$API/agents/bulk/install_plugin" -d '{
  "agent_ids": ["'$AGENT1'", "'$AGENT2'"],
  "selector": "tag:role=web",
  "source": "marketplace",
  "plugin_id": "com.acme.disk-monitor", "version": "1.4.2",
  "granted_capabilities": ["fs.read"]
}'
```
