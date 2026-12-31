# Hosts: tags, usage, maps and bulk actions

The host list shows all hosts of a project. Here is what you can do with it: label
hosts, find them, see what they use, and run something on many of them at once.

![Host list filtered to online hosts tagged env=prod, with a host waiting for approval above the table](screenshots/hosts-list.webp)

Who may do what is in [permissions](permissions.md). Scripts can do the same with the
[REST API](api.md).

## A new host

**Enroll agent** makes an install command for a host. Hosts from an image, or many at once, can [join by themselves](join-key.md) with a key.

When the agent of a new host connects, the server installs its plugins: about 30 on Linux and
half as many on Windows and macOS. On a fast network this takes a few seconds. Until then the
host says *Preparing* in the list, and its page has a bar with the parts that are ready: first
terminal and commands, then files, then the others. The time left is shown once it can be
estimated. What you open before its part is ready waits and goes on by itself.

**View log** opens the log in the panel at the bottom, with each plugin, its version and how
long it took. The last 5 times are kept. If a plugin cannot be installed, the page says why, and
**Retry** installs what is missing; the server also tries again when the agent connects the next
time. The [timeline](host-timeline.md) has an entry for the whole and one for each failure.

After an upgrade of the server the plugins of all hosts are upgraded in the same way. The pages
of the hosts work meanwhile.

Everybody who sees the host sees the bar. The log and the names of the plugins need
`plugins:read`, *Retry* needs `plugins:manage`.

## Notes and tags

![Host page: the sidebar with its views in groups, and Info with the tags, the current load, the note and the system details](screenshots/host-info.webp)

A host can have a **note**, on its *Info* page, and **tags** such as `env=prod`, under its
name. Everybody who sees the host sees them. To change them you need
`hosts:annotate`, which only admins have at first. Give it to another role under *Admin → Access control*.
A tag that [decides which hosts a member sees](permissions.md#only-some-hosts-of-a-project) needs `projects:settings`.

- A note has up to 16 384 bytes. Saving an empty one deletes it.
- The key of a tag has 1 to 64 letters, digits and `- _ . : /`. A host has each key
  once: setting it again replaces the value.
- The value has up to 256 bytes and can be missing.
- Upper and lower case are different.

Notes and tags stay when an admin [replaces the host](agent-link.md#when-an-agent-was-installed-again).
Those of the new host are lost then. The activity log has every
change, but not the text of the note.

**Report** makes [a document about the host](host-report.md). **Timeline** shows
[what happened on it](host-timeline.md).

## Several hosts at once

Hosts can stay open in tabs, one for each host. Select them in the list and click **Open**, search one with `Ctrl+K` and choose
*Open in a tab*, or keep the host that is open from the menu beside its name at the top. While there are tabs, every host
that you open gets one, also from an alert. Without tabs nothing changes.

- A tab keeps its page, filters and scroll position, and the terminal that was in front. Terminals and remote desktops go on
  behind other tabs. Everything else rests there and is read again when you come back.
- A tab says if its host is offline and how many alerts are open. With hosts of several projects it has the name of the project.
- Drag a tab to move it. Its menu, a right click, can close the other tabs and reopen the last closed one.
- The tabs are those of one browser window and survive a reload. The address is that of the host in front: who gets the link
  sees that host only.

**Show side by side** has two hosts next to each other, on the same page: choose another page or another time range, and both follow.
The same chart has the same scale on both sides, and the pointer marks the same moment on both.
Drag the line between them to change their widths; a double click makes them equal again. It needs a window at least 1280 pixels wide.

There are [keys for the tabs](keyboard.md#with-hosts-in-tabs).

## Searching, filtering and sorting

Search finds text in the name, system, platform and IP address of a host, and with `inventory:secrets`
in its hardware ID and serial number. When several hosts share
[a machine](agent-link.md#how-a-machine-is-recognised), the heading says so, as in *41 hosts, 38 machines*, and lists them. You can filter by state,
system, machine type, tag and hosts whose agent is outdated. The address of the page has all of it, so you
can bookmark or share a view.

**Columns** adds more to the table: usage, addresses, machine type, security and others. Your browser remembers the
choice. Hosts that wait for approval are always above the table.

A long table draws only the rows that you see. To find text in all of them or select
all, use Ctrl+F and Ctrl+A, not the menu of the browser.

**Public IP** is the address that the agent found, or else the one it connects from. Behind a
reverse proxy or CDN that is the address of the proxy. The place and provider below it come from files
on the server, so nobody outside is asked. Most place names are in Chinese.

### Filtering by tag

Click a tag in the table, or tick tags in the **Tags** menu. A host must have all of them.

### Latency

**Latency** is the time from the server to the agent and back, over the agent's own connection, with
every proxy, VPN or CDN between them. It is measured every 20 seconds, and the median of the last three counts. So a single slow
answer does not change it, and a line that got slower or faster shows after 20 to 40 seconds. In
the host list it can be 2 minutes older. You cannot sort by it. A host that is offline has none.

### Usage

Agents send once a minute how much CPU, memory, swap, disk and network their host uses, and
its load (not on Windows).

![Usage of a host over 24 hours: CPU, memory, load and what it waited for, with a gap where the agent was off](screenshots/host-usage.webp)

*Usage* of a host shows it for up to 30 days: the line is the average, the shade the
maximum. A gap means that nothing was recorded, because the agent was off or offline for more than 10 minutes. The host list has the
columns *CPU used*, *Memory used* and *Fullest disk*, hidden at first. To be told when something is full, make an
[alert rule](alerts.md#rules).

| Setting (Admin → Server settings → metrics) | Default | |
|---|---|---|
| `metrics.interval_minutes` | 1 | Minutes between two records, 60 at most. `0` records nothing. |
| `metrics.minutes_retention_days` | 7 | After this many days only an average and maximum for each hour are left. `0` keeps every minute. |
| `metrics.hours_retention_days` | 0 | Days the hours are kept. `0` keeps them for ever. |

To leave out a project, switch off *Usage* in its *Settings → Data collection*. For one host,
write `"collect": {"metrics": false}` in the [policy](host-inventory.md#policy).
[Performance](performance.md#growth-of-the-database) says how much space it takes. When you delete a host, its records go too.

What the values mean:

- **CPU** is all processors together, without waiting for a disk. **Memory** is what programs
  cannot get any more; the cache of ZFS counts as used.
- **Disks**: the 16 largest file systems, without network file systems.
- **Network**: all physical network cards together.
- **In a container** you see the whole machine, not the limits of the container.

On Linux you also see what was short:

- **Waiting for**: how much of the time a program had to wait for a processor, memory or disk. One container at its
  own limit is enough for a high value. It needs Linux 4.20, and on some systems, such as RHEL,
  the kernel option `psi=1`.
- **Services** that used the most, for minutes in which CPU or memory was at 90 %, or programs
  waited for them 20 % of the time. Up to ten: systemd units, containers or programs, without their command lines.
- **Processes ended for lack of memory**, with their service, and whether it reached its own limit or the
  host was full. An agent without root or in a container knows only how many. The last 500 of a host are kept.

If a host shows no usage at all, [upgrade its agent](#upgrade-agents).

### When a disk will be full

When a disk has grown steadily, *Usage* and *Disk space* of the host say when it will be full: "At the rate of the last 17 days,
`/var/lib/pgsql` will be full in about 6 days (around December 31)." The rule [Disk filling up](alerts.md#rules) alerts 7 days before, and the
[weekly summary](alerts.md#weekly-summary) has all disks that will be full within 14 days.

There is no estimate rather than a wrong one. Nothing is shown when

- the disk will not be full within 14 days,
- its growth differs much from week to week, or it was cleaned up or enlarged in the last 17 days,
- the host has fewer than 17 days of data, or more than a few of these days are missing,
- `metrics.hours_retention_days` is set to less than 18.

An estimate goes on as before: new logs that are deleted after 30 days look like a disk that fills up, until the first ones are deleted.
Read-only images, such as those of snap, and network file systems get none. The [design](design/disk-forecast.md) has the rule and how often it is wrong.

### Disk space

*Disk space* of a host finds what fills a disk. Choose a file system and start the search. It
reads names and sizes, opens no file, and runs only when somebody asks. The last result stays, also
while the host is offline. Closing the page cancels a search.

You get the largest directories and files, files that were deleted but are still
open, directories that grow by themselves (logs, caches, containers, kernels), and those with the most entries.

- It needs Linux and `files:read`. The activity log has every search.
- It stays inside the file system. Network file systems cannot be searched.
- It ends after 10 minutes or 5 million directories. Then the sizes are at least what you see. It
  runs with the lowest priority, one at a time on a host.
- The page says what could not be read, and how much is used but was not found: files hidden below a
  mount, snapshots, data of the file system. An agent without root finds less.
- On Btrfs the sizes can add up to more than is used, because snapshots share space.

### Who works on a host

The page of a host shows at the top who works on it now: open terminals, remote desktops and
tunnels, running file transfers and tasks, and commands that take more than 2 seconds. Nothing is
there when nobody does, and one line when it is only you. The list is renewed every 15 seconds.

The question before something that can disturb them names the others too: stop or restart of a service or container,
installing updates, upgrading or stopping the agent, archiving or removing a host. It only
informs you. You can still go on.

- It needs `activity:read`. Nobody sees which command, file or port it is.
- With `projects:settings` you can [look on at a terminal](terminal.md#sharing-a-terminal) or [desktop](remote-desktop.md#sharing-a-desktop), or end it.
- A task that a schedule or a new host began is an *automatic task*, not a person.
- An upload in parts counts for 2 minutes after its last part.
- Work without Platypus is not in it, such as an SSH login. Those are under *Logins*.
- API: `GET /api/v1/projects/{pid}/host_work`. For AI clients: [`list_host_work`](mcp.md#tools).

## Search logs

*Activity → Logs* looks for a text in the logs of up to 100 hosts at once, such as the number of an order on
all web servers and databases in the last hour. The hosts are a tag, chosen ones, or those ticked in the
list of hosts. What is found is one list by time, the newest first.

| Where | What is read |
|---|---|
| System journal | all of it, or one service such as `nginx.service` |
| File | one path, with its rotated files (`app.log.1`, `app.log-20260131`), also those compressed with gzip |
| Container | the log of the container with this name, in Docker or Podman |

- The text is found as it is, in upper or lower case. It is not a regular expression. An entry of
  several lines, such as a stack trace, stays whole.
- The logs are read on the hosts when you search, and the server stores nothing of them. **Stop**, or closing
  the page, ends the search on the hosts too.
- It needs `files:read`. Secrets are masked as the [inventory policy](host-inventory.md#policy)
  says, and cannot be found by their value then; others stay. The activity log keeps who searched, where, and
  [the text](permissions.md#commands-in-the-activity-log).
- Times are by the clock of each host. If one is wrong, its entries are in the wrong place.
- Only Linux so far. A host without systemd, such as Alpine, has no journal: search its files.

A host reads for at most 30 seconds and the newest 256 MiB of files (32 MiB with BusyBox). All hosts
together give at most 5000 entries, one host 500, and a search covers at most 7 days. The page says
which hosts were not searched to the end, and how far they got. Two things to know:

- A file compressed with gzip is read from its start and counts as ten times its size. If the time is over
  before its end, the page counts the file as not searched, even if some of its entries are listed.
- With a [policy](host-inventory.md#policy) that masks secrets, an entry is masked as a whole before the
  page cuts it. An entry is left out without a note if the text is only within a masked secret, or if the
  text comes after more than its first 64 KiB, which is too long to check. Older entries can then be
  missing too. A note would tell that the text is in a secret.

In the API: `POST /api/v1/projects/{pid}/logs/search`.

## The public address

*Info* of a host shows its public IPv4 and IPv6 address, and under each how it was found. The
first one that is found counts, in this order:

1. **The connection of the agent.** The server sees where it comes from. This counts only if the
   address is public and nothing is between: no [other host](hosts-behind-hosts.md), no HTTP proxy
   and no proxy in front of the server, except one in `--trusted-proxy` that names the client.
2. **STUN.** The agent asks the server over UDP, at the address and port that it connects to
   anyway. An admin can add other STUN servers.
3. **Websites.** The agent asks `api.ipify.org`, and `ident.me` if that fails. It does so only for
   IPv4 or IPv6 where the first two gave nothing.

All addresses are shown when they differ. The host may then have several ways to the internet, or
a load balancer in front of the server hides the clients. The egress IP is always
the address that the connection comes from, also that of another host or a proxy.

**Open the port for UDP** as well as for TCP, 9443 by default, in the firewall and where the
port is published. If it stays closed nothing breaks: the agent waits 0.7 seconds in the
background and takes the websites. `--stun-listen` chooses another address, `off` turns it off. A Cloudflare tunnel, an Ingress and most HTTP proxies
carry no UDP.

Who gets to know what:

| Asked | Sees | Off with |
|---|---|---|
| Your server | the address of the host, which it sees anyway | `--stun-listen=off` |
| STUN servers that an admin added | the address of the host | none are asked by default |
| `api.ipify.org`, `v4.ident.me` and the same for IPv6 | the address of the host, and that a Platypus agent asks | *Admin → Server settings → Public address of hosts → Ask websites* |

Agents ask when they connect, and while somebody looks at the host at most every 5 minutes.
Agents from before v2.8 always ask the websites.

## The host map

*Hosts → Map* shows where the hosts are, on a flat map or a **globe**. Each marker has
the number of hosts at that place; the grey part of its ring is the share that is offline. With
open [alerts](alerts.md) it has their number too, and is amber or red if one is medium or higher. Click it to
open these hosts. Close up, the flat map has the names of large cities, to show where one is.

![The hosts on a map, with the number of hosts at each place, and the list of the places beside it](screenshots/hosts-map.webp)

The place comes from the public address, so it is not exact: usually the city in China,
often only the province or country elsewhere, with a dashed circle. Behind a proxy or VPN it is the
place of its exit. Hosts without a known place are counted under **Not on the map**. Hosts that wait for approval
and archived ones are left out.

The map asks no other server. It needs the ip2region files that the server [downloads at its
first start](quickstart.md), and says so when they are missing.

## The project overview

A project opens on **Overview**. **Needs attention** has one row for each kind of
problem, and what to do about it:

| Row | Counts | Shown to |
|---|---|---|
| Security findings | Critical and high findings | everyone |
| Awaiting approval | Hosts that nobody approved or rejected | admins |
| Offline | Hosts that are [not online](agent-link.md#online-or-offline) but were in the last 7 days | everyone |
| Agents | Online agents that are outdated | admins |
| Plugins | Plugins with a newer version for a host that is online | admins |

After 7 days a host is no longer in the *Offline* row. Archive a host that is gone for good, or [remove](agent-link.md#stopping-an-agent-or-removing-a-host) it with its agent. Archived hosts are never counted.

Below it, **Hosts** shows the [map](#the-host-map) or the **topology**. It is the flat map of the area where
the hosts are, or the topology if they are all in one place, or if more than half of them are connected
[through other hosts](hosts-behind-hosts.md). Another view that you choose stays, in this browser; choosing
the first one again leaves it to the hosts again.

Beside the map is each place with its number of hosts, how many are offline, and the open alerts, those
with a problem first. Click a place to move the map there and list its hosts. **Unknown location** has the hosts
without a known place. The alerts are the open ones that you may read, as on the *Alerts* page:
muted ones count, acknowledged ones do not.

**Big screen** shows the project in large numbers, also [on a wall without a sign-in](big-screen.md).

The topology has a card for each host with a line to the server.

| Line | Meaning |
|---|---|
| green | connected, and this line takes less than 50 ms |
| yellow, orange, red | it takes about 150, 300, 400 ms or more; in between, the colours blend |
| grey | connected, but its latency is not known |
| dashed | offline, or waits for approval |
| dashed and red, with a cross | the connection was just lost |
| thicker, in three steps | more than 16 KiB, 128 KiB, 1 MiB a second go over it, as when a file is copied |

A legend in the corner says the same; on a narrow screen it is behind a button. What goes over a line is also for the hosts connected through it: the
card at its end has all of that, the details only what is for the host itself. Hold the pointer on a card or line to see
its way to the server, with the others dim.

Click a card or its line for details, or a card with Ctrl or Cmd to open the host in a new tab. If not all hosts
fit, those with a problem come first, then those that others are connected through, and the last card counts the rest. A host that carries others
is always there when its line is slow, or when hosts go to it or leave it. Under *Hosts → Topology* the cards also have CPU
and memory, amber from 80 %. With several replicas of the server, how much goes over a line is not known.

When a connection fails, its line is red with a cross, and the hosts that were connected through it have red lines, too. The hosts
stay where they are for a moment, and then go one after another to where they are connected now. For an hour a dashed outline
shows where each was. A host that only found a better way goes there without a cross. If the old way had become slow, that keeps its colour
and latency until the host goes. When room is short, the cards rather lose CPU and memory than their places.

The number at a line is its own latency (on a phone without "ms"), on a card that of the whole way to the server. With more than 12 hosts only the lines that take 50 ms
or more, that have just changed, or that lead to the host below the pointer or whose details are open have one. Only whole ways are measured: a line behind a host is the difference of two, marked "≈",
or "<5 ms", which is all that can be told. When it gets slower, it shows only once two measurements agree. When a host takes another way, those behind it
follow 1 to 3 minutes later; until then the lines to them are grey and have no number.

Below the picture under *Hosts → Topology* is the last change, with its reason: "mes-01 lost its connection to the server, and with it 5 hosts
connected through it. 6 hosts came back within 4s, 5 hosts now through web-01, 1 host now through line-01". When mes-01 is back, that is
told instead, with how many hosts returned to it. While a way is slow and nobody has left it, that is told. Click it for the list of all
[changes](#the-network-in-the-past). The details of a host say since when it is on its way, and why.
For a better way, the reason has the latency before and after as the agent measured it, or how many connections the hosts on it carry. Traffic is
never a reason: agents do not go by it. Older agents do not send these numbers.

To zoom the map or topology in the overview, use the buttons, Ctrl or Cmd with the wheel, or two fingers.

![The topology with a red line to one host: the text below says that its latency rose from 45 ms to 380 ms, and that 2 hosts are connected through it](screenshots/topology-slow.webp)

### The network in the past

From v2.8.0, a bar under *Hosts → Topology* shows when hosts went offline (down), came back or
took another way (up); on a phone it is above the picture. Click or drag on it to see the network at that time, and *Back to now*
to return. ▷ plays what happened and skips the time in which nothing did. *Changes* lists it in
words, such as "gw-01 went offline, and with it 20 hosts connected through it". Click an
entry to go to its time, or open it and click a host to see its way, too.

With the bar chosen, ← and → go to the change before and after, with Shift a small step;
Home and End go to the start and to now, Space plays, Esc goes back to now.

- The bar covers from 1 minute to 90 days. The past is kept as long as closed sessions:
  `sessions.retention_days`, 90 by default.
- When hosts were online is known for the time before the upgrade, too. **Through whom** they
  were connected is known only from the upgrade of the server on, and **why** a host took
  another way only once its agent is upgraded.
- "gw-01 went offline" as the reason means that the host between was lost at about the same time. Why
  that one was lost is not known. If its agent was back within a minute and says that only the connection had failed, it is
  "gw-01 lost its connection". That an administrator had chosen *Connect no other hosts through it* cannot be told apart from that.
- Times are those of the server. The agent says how long it had heard nothing, which
  corrects when a host was lost once it is back. Until then the time has "about" and can be 40 seconds late.
- A stop of the server, as for an upgrade, is a grey line on the bar and one entry with how long the
  hosts were without a connection. They are not shown as offline but as *Reconnecting*, and as offline only if they are not back
  a minute after the first one. The topology of now, the host list and the overview do the same. In the list, the filter *Offline* still finds these hosts, and alerts
  go as before by when a host was last seen. Stops from before the upgrade to v2.8.0 look as if all hosts had gone offline.
- With more than 60 hosts there is one box for each network, and one square for each host.
- Who may see only [some hosts](permissions.md#only-some-hosts-of-a-project) sees the
  changes of these. Any other host between is "another host". The tags of now decide.
- Of a host that connects again and again, the newest 200 connections in the time shown are listed, and the
  list says so; what was before them is not shown for that host. Not more than 10,000 are kept for each host.
- With more than 5,000 changes in the time shown there is no list. Click a time on the bar to
  see a shorter time around it.

## Windows hosts

*Files* opens on the drives. Network drives that a user has mapped are not there, because
the agent runs as SYSTEM. A volume without a letter is in its folder, and under *Disks*.
Junctions and such folders open like links.
Pages leave out what Windows does not have, such as `rwxr-xr-x`, sudoers and the load.

The agent runs [as a Windows service](agent-link.md#as-a-windows-service) when an administrator installs it.
*Updates & trust* shows the [updates that are missing](inventory/software.md#updates-of-windows).
[File integrity](inventory/changes.md#file-integrity) does not cover Windows.

### Security checks on Windows

*Findings* runs these checks. They need a recent agent, and only read settings.

| Check | Finding | Severity |
|---|---|---|
| `windows.defender` | on a desktop: Defender does not run, and no other antivirus is registered | high |
| | real-time protection is off | high |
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
  Defender where it is passive or not installed, or stopped on a server:
  Windows does not say then whether another antivirus runs.
- Groups and accounts are found by their SID, so the language of Windows does
  not matter. Members of domain groups are not looked up.
- Of a password in the registry only that there is one leaves the host.

## Security scans and config audits

Both run on the server, also when you leave the page: *Security* and *Config audit* say since when, and show the
result once it is there. While one runs, the host gets no second one of the same kind, whoever asks for it. When the host
goes offline or the server restarts, an audit continues afterwards, and a security scan begins again. If who started it loses the permission `hosts:scan`, it ends with an error.

## Refreshing a page

Pages update by themselves. The refresh button in the top bar loads everything again at
once; its tooltip says how old the page is. Your filters, input and terminals stay.

- *Services*, *Files*, *Processes* and other live views ask the host again.
- Data that the server keeps, such as the environment or a security scan, is only read again. To
  make the host report anew, use **Collect now** or **Re-run all**. For the marketplace use **Sync index**.
- Searching again in [*Inventory*](host-inventory.md#fleet-search-and-export) writes to the activity log again.

## Bulk actions

Tick hosts in the list, then choose **Run command…**, **Check a connection…**, **Install updates…**, **Add SSH keys…**, **Send file…**, **Tag…**,
**Upgrade…** or **Install plugin…**. The box in the header ticks the loaded hosts, and **Select all N hosts** every one that
matches. If you filter by tag, **Bulk actions (N)** does it for all matching hosts without ticking.

The dialog lists the hosts once more, so you can leave some out. A host that matches the filter only later is not included. An offline host is
reported as offline. **One action takes 500 agents at most.**

| Action | Permission | In the activity log |
|---|---|---|
| Run command | `hosts:exec` | `command.exec.bulk` |
| Check a connection | `hosts:exec` | `connection.check` |
| [Install updates](inventory/software.md#installing-updates) | `hosts:exec` | `package_updates.check`, `package_updates.install` |
| [Add SSH keys](inventory/access.md#adding-and-removing-keys) | `hosts:exec` | `ssh_keys.add` |
| [Send file](transfers.md#one-file-to-many-hosts) | `files:write` | `file.hold`, `file.send` |
| Tag | `hosts:annotate` | `host.tag.bulk` |
| Upgrade agents | `hosts:upgrade` | `agent.upgrade.bulk`, and `agent.upgrade` for each |
| Install plugin | `plugins:manage` | `plugin.install.bulk` |

Operators can run commands, check connections, install updates, add SSH keys and send files, admins can do everything, viewers nothing of it.

### Tag hosts

Adds one tag, or removes one, on all chosen hosts or on none. It also works for offline hosts.

### Run a command

Type a command line. It runs in `sh -c`, on Windows in `cmd /c`; untick that to start the program directly. It has
30 seconds unless you give it more, at most 300. For more than one host you type their number before
**Run** works.

If the project has saved [scripts](scripts.md), the dialog offers them as well. A script has its own interpreter and time limit.

Of what a host prints, the first 16 KiB are kept, and the same of its errors.

Windows programs write in the code page of the system or in UTF-8, and the agent tells which by the bytes. With one
or two Chinese characters in all of the output it can be wrong: `echo 一` shows `һ`. Write more text, or UTF-8.

### Check a connection

"Why does the application not reach the database?" Open *Reachability* on the host of the
application, type `db.internal:5432` and click **Check**. For several hosts at once choose **Check a
connection…** in the list. The host does what an application would: it looks the name up, connects and closes
again. It sends no data. This takes 15 seconds at most.

| Answer | What it means | Where to look |
|---|---|---|
| works | The way is free. | In the application: its user, password and database name |
| the name does not exist | Neither the DNS servers nor `/etc/hosts` of this host know it. | The name in the configuration of the application, the DNS |
| refuses the connection | The machine answers, but nothing listens on this port there. | Is the service running? Does it listen only on `127.0.0.1`? |
| no answer | The packets are dropped on the way. | Firewalls and security groups, on both sides; then the address |
| there is no way | The host has no route to this address. | Network and VPN of the host |
| about the certificate | It ended, is for another name, or the host does not trust who issued it. | The certificate of the service |

**TLS** also reads the certificate and says when it ends. It is ticked for ports such as 443. PostgreSQL,
MySQL and mail servers begin without TLS: leave it off for them.

- One address and one port in each check, no ranges and no lists. Of a name with many addresses the first 8 are tried.
- An application in a container may have other DNS servers and another network than its host.
- Only TCP. For UDP, no answer means nothing.
- The [targets of port forwarding](port-forwarding.md) do not limit it, because who may run commands can connect to anything anyway.
- Every check is a [task](#tasks), also for one host, and is recorded with its result. An older agent has to be upgraded first.

### Tasks

A command, a connection check, an upgrade and an installation of a plugin on many hosts each become a **task**. It
goes on when you close the page or the server restarts. *Activity → Tasks* lists all of them. [Deleting many files](transfers.md#deleting-many-files)
of one host and making a [host report](host-report.md#while-it-is-made) are such tasks too, for their one host.

What goes on in the background on the page of a host is in the same list, with the name of the host:

- a security scan or a configuration audit, from its start. *Stop task…* stops it at its next step;
- *Collect now*, and starting, stopping or restarting a service or container, once it takes longer than two seconds
  or you leave the page.

*Collect now* on a server that is busy with 400 other collections **waits** as such a task, and starts by itself.
A server does 500 collections and actions at a time, and keeps 100 of these places for starting, stopping and restarting.
The list and the page of the host say so, and each has a button to cancel it. It goes on waiting after a restart of the server.
Of those who wait, the one with the fewest collections going on is next, so nobody holds up everybody else.
A second *Collect now* for the same shows the one that waits. After an hour it ends as `failed` with `server_busy`.

![The list of tasks: a scan of one host at 42%, a deletion that was stopped at 40%, and tasks on many hosts with their outcomes](screenshots/tasks.webp)

What a schedule reads or scans is not listed. The result of these tasks is on the page of the host. If the server restarts, an
audit goes on and a security scan begins again. An action is then `unknown`: the page of the host shows the present state, and there is no *Retry…*, as the host may
have changed since.

![Page of a finished bulk command: how many hosts succeeded, failed, were offline or are unknown, and each host's exit code and output](screenshots/bulk-task.webp)

**No host gets the request twice** in one task, whatever stops or restarts.

| State of a host | Meaning |
|---|---|
| `queued`, `running` | Not started yet; started |
| `succeeded` | The command ended with 0; the connection works; the agent has the new version and restarts; the plugin is installed |
| `failed` | The command ended with another number (`exit_nonzero`), the agent reported an error (`agent_error`), or [the connection does not work](#check-a-connection). With any other code nothing was run, except in an [install of updates](inventory/software.md#installing-updates), a task for [SSH keys](inventory/access.md#adding-and-removing-keys) or [a file](transfers.md#one-file-to-many-hosts) |
| `offline` | The agent was not connected. Nothing was sent |
| `cancelled` | Nothing was sent: somebody cancelled, the host was archived, rejected or moved, or who started the task lost the permission (`forbidden`). A scan or deletion that was stopped, also by the server when it stops, says how far it got |
| `unknown` | The server stopped (`server_stopped`), no answer came (`no_reply`), or a service took more than a minute to start or stop (`still_working`). **The command may have run**, and an upgrade or installation may still finish. Look at the host first |

| Code with `failed` | What to do |
|---|---|
| `not_sent` | Retry. |
| `server_busy` | The server was busy for an hour. Retry later. |
| `report_too_large`, `report_timeout`, `report_failed` | See [host report](host-report.md#while-it-is-made). |
| `busy` | Another task is upgrading this agent, another program installs packages on the host, or another task changes its SSH keys. Wait. |
| `incompatible` | Upgrade the agent, or use another version of the plugin. |
| `needs_approval` | The plugin wants to do more than before. Look at what, then approve it. Or nobody could [sign in by SSH](inventory/access.md#adding-and-removing-keys) after the removal of a key. The page shows such hosts as **Needs approval**. |
| `plugin_not_installed` | Install the plugin first. |
| `publisher_not_trusted`, `publisher_key_conflict`, `manifest_not_signed` | See [plugins](plugins/USERS.md). |
| `not_root`, `unsupported`, `no_security_list`, `interrupted`, `not_back` | See [installing updates](inventory/software.md#installing-updates). |
| `not_writable`, `changed_since`, `still_there`, `no_user`, `no_key_file` | See [SSH keys](inventory/access.md#adding-and-removing-keys). |
| `some_left` | Some of the files could not be [deleted](transfers.md#deleting-many-files). The page of the host names them and says why. |
| `connection_lost` | The host went offline while files were deleted. Retry once it is back: it goes on where it stopped. |
| `no_folder`, `no_owner`, `target_changed`, `file_gone` and others of a sent file | See [one file to many hosts](transfers.md#one-file-to-many-hosts). |
| `request_unreadable` | Start a new task. The [KEK](configuration.md#the-ca-key-encryption-key) changed, or the plugin is gone. |

- **Stop task…** leaves out the hosts that have not started. A command that runs cannot be stopped; a scan, and the deletion of many files, stop at their next step.
- **Retry…** starts a new task for hosts that failed or were offline. Hosts with an **Unknown** result are not
  ticked, because the command may have run there. A command with environment values cannot be retried:
  the server deleted them. A [deletion](transfers.md#deleting-many-files) with an unknown result cannot be retried either.
- Before each host the server checks again that who started the task still has the permission.
- **Do not print secrets.** The output is kept as it came, not masked and not encrypted. Everybody
  who may run commands can read it. The command itself is encrypted with the [KEK](configuration.md#the-ca-key-encryption-key); without a KEK
  only scans, readings and actions of one host can be started, and of these only the scans are listed here. Such a scan
  does not notice when the access token that started it expires or is revoked.
- Tasks are kept for ever. To delete them some days after they ended, set
  `bulk_tasks.retention_days` under *Admin → Server settings*.
- AI agents cannot start or see tasks ([MCP](mcp.md)).

### Upgrade agents

Upgrades the chosen agents to the latest version, four at a time. Some
[cannot be upgraded](agent-link.md#reboot-persistence-and-self-upgrade).
Upgrading from the page of a host starts such a task for that host alone. So does
installing, updating or rolling back a plugin there.

If hosts [reach the server through other hosts](hosts-behind-hosts.md), the farthest are upgraded first. A host that others go through waits
until those of the task are done, as they would lose their connection while it restarts.

Each downloads about 11 MB, or 25 MB when many do it at once. The
server waits 5 minutes for the result. With a slow connection the agent goes on for up to 30 minutes, and
until it reports, its result is unknown.

### Install a plugin

Installs one version from the marketplace, or [your own files](plugins/USERS.md), on four hosts
at a time. You allow once, for all hosts, what the plugin may do.
