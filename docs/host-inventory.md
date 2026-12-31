# Host inventory

Platypus collects what is on each Linux host and stores it on the server: you
can read it while the host is offline. It is collected when the agent
connects, on a [schedule](#scheduled-collection), and when you press *Collect
now*.

| What | View on the host's page | Every |
|---|---|---|
| <a id="what-is-collected"></a>[Environment variables](inventory/environment.md#environment) of processes and files | System → Environment | day |
| [Command history](inventory/environment.md#command-history) of shells and other programs | Logs & plugins → Command history | day |
| <a id="ssh-audit"></a>[SSH](inventory/access.md#ssh-audit): settings of sshd, who can log in with which key | Security & network → SSH | hour |
| <a id="login-timeline"></a>[Logins](inventory/access.md#login-timeline), failed logins, sudo and su | Security & network → Logins | hour |
| <a id="credential-files"></a>[Credential files](inventory/access.md#credential-files): who can read or change them | Security & network → Credential files | day |
| <a id="autostart"></a>[Autostart](inventory/software.md#autostart): what starts by itself, and what sudo allows | Security & network → Autostart | day |
| <a id="containers"></a>[Containers](inventory/software.md#containers) and images; <a id="what-the-collector-may-run"></a>[what the collector may run](inventory/software.md#what-the-collector-may-run) | System → Containers | day |
| <a id="updates-and-package-trust"></a>[Updates](inventory/software.md#updates-and-package-trust) and package repositories; <a id="changed-programs-and-libraries"></a>[changed programs](inventory/software.md#changed-programs-and-libraries) | System → Updates & trust | day |
| [Known vulnerabilities](inventory/software.md#known-vulnerabilities) of packages; off by default | Security & network → Vulnerabilities | day |
| <a id="developer-tools"></a>[Developer tools](inventory/software.md#developer-tools) and their versions | System → Developer tools | day |
| <a id="git-repositories"></a>[Git repositories](inventory/software.md#git-repositories) | System → Repositories | day |
| <a id="network"></a>[Network](inventory/network.md#network): open ports and the processes behind them | Security & network → Network | read live, not stored |
| <a id="network-security"></a>[Network security](inventory/network.md#network-security): what can be reached, firewall, DNS, certificates | Security & network → Network security | hour |
| <a id="machines-on-the-networks"></a>[Machines on the networks](inventory/network.md#machines-on-the-networks) without an agent; off by default | Security & network → Neighbours | day |
| <a id="hardware"></a>[Hardware](inventory/health.md#hardware), kernel and <a id="disk-health"></a>[disk health](inventory/health.md#disk-health) | System → Hardware | hour |
| <a id="services"></a>[Services](inventory/health.md#services) that failed or keep restarting | System → Services | 5 minutes |
| <a id="backups"></a>[Backups](inventory/health.md#backups): whether they are there | System → Backups | hour |
| <a id="file-integrity"></a>[File integrity](inventory/changes.md#file-integrity): which important files changed | Security & network → File integrity | hour |

For all hosts of a project, *Inventory* has [search and
export](#fleet-search-and-export), [vulnerabilities](inventory/software.md#known-vulnerabilities), <a id="problems"></a>[problems](inventory/health.md#problems),
<a id="comparing-hosts"></a>[compare](inventory/changes.md#comparing-hosts), file changes and
network machines. <a id="changes"></a>[Changes](inventory/changes.md#changes) says what appeared,
went or changed between two collections.

## Requirements

- **Linux.** For the environment and the command history there are also
  collectors for [macOS and Windows](inventory/environment.md#macos-and-windows), which you install.
  [Updates](inventory/software.md#updates-of-windows) work on Windows too.
- **Root.** The collectors read through the agent. An agent that does not run
  as root sees only what its user can read.
- **A recent agent.** An older one gets no collector; the view says so and has
  an *Upgrade* button.

## Permissions

| Permission | Allows | Built-in roles |
|---|---|---|
| `inventory:read` | Open all views but the command history and the logins. Values, commands and serial numbers are masked. Also changes, problems, network machines, compare, and the search for variables and SSH keys | viewer, operator, admin |
| `inventory:secrets` | See what is masked: values of variables; commands of the SSH audit, autostart and containers; serial numbers, module parameters and the kernel command line; [names in failed logins that may be passwords](inventory/access.md#names-that-may-be-passwords) | operator, admin |
| `inventory:history` | Read and search the command history and the logins | operator, admin |
| `inventory:refresh` | *Collect now* | operator, admin |
| `inventory:accept` | Accept [changes of watched files](inventory/changes.md#file-integrity); mark [problems](inventory/health.md#problems) and [vulnerabilities](inventory/software.md#known-vulnerabilities) as expected | operator, admin |
| `inventory:policy` | Change the policy, the watched files and the [backup checks](inventory/health.md#backups) | admin |

The *Network* view, *Read now* in a comparison and the kernel's messages need
`rpc:invoke`. The content of watched files needs `files:read`. All permissions:
[permissions](permissions.md).

## Policy

*Settings → Data collection* of a project has the policy. A host can have its
own, set with the [API](api.md)
(`PUT /api/v1/projects/{pid}/hosts/{hid}/inventory/policy`;
`{"inherit": true}` removes it).

- **`full`** (default): collect. Values are shown to those with
  `inventory:secrets`.
- **`masked`**: collect, but mask secrets for everyone. A secret is a variable
  whose name matches the policy's patterns (upper and lower case are the same;
  empty means the built-in list: `*TOKEN*`, `*SECRET*`, `*PASSWORD*`, `*_KEY`
  and others), and a value that looks like one: a private key, a token of AWS,
  GitHub, GitLab, Slack or Platypus, a JWT, a password in a URL. In commands,
  `NAME=value`, `--flag=value` and `--flag value` are masked by the same
  rules, in logs also `"name": "value"` of JSON.
  A pattern without `_` also matches names with `_` or `-`: `*APIKEY*` finds `api_key` and `apiKey`.
  The built-in list leaves out `author`, `authority`, counts such as `max_tokens` with a number, and `pass` with a number of up to 4 digits.
- **`disabled`**: do not collect, also not with *Collect now*, and do not
  record [usage](hosts.md#usage). What is stored stays readable.

Masking happens when values are read, so a new policy also applies to what is
stored.

The policy can also switch off a single kind. *Collect now* still works for it,
except for the machines on the networks.

## Data and privacy

- **The database has every secret that was collected**, unmasked, and so have
  its backups. Protect them like the credentials of the hosts.
- Commands of the history, autostart, containers, sudo and sshd are stored as
  they are, with the passwords in them.
- Not collected: private keys, the content of credential files, the content of
  scripts and startup files, the environment of containers.
- Names, comments, paths and commands are written by the users of the host,
  and anyone who reaches sshd can send any text as a user name. Do not trust
  them.
- The logins show when and from where people work, and are kept for good
  unless you set a limit. Machines on the networks can be the phones of people.
- Archiving a host keeps its inventory; deleting it deletes it. Mode
  `disabled` deletes nothing.

<a id="audit"></a>Every view, search, export, collection and change of the
policy is in the [activity log](api.md), with names that start with
`inventory.`; refused calls are there as `denied`. The same view within five
minutes is one entry with a count. The text of a search for a value or for a
login's user is not logged. Calls of [AI clients](mcp.md) have `origin: mcp`.

## Scheduled collection

| Setting (*Admin → Server settings → inventory*) | Default | Collects |
|---|---|---|
| `inventory.schedule_interval_hours` | 24 | everything marked *day* above; `0` turns the schedule off for **every** kind |
| `inventory.access_interval_hours` | 1 | everything marked *hour*; most [alerts](alerts.md) are based on it; `0` turns only these off |
| `inventory.services_interval_minutes` | 5 | services; `0` turns only them off |

- The hosts are spread over the interval, and those of the same minute start one after another. Hosts that are offline are left out.
- A host that connects again is collected from only for what is older than its interval, or
  than the default with `0`. After a restart of the host, a failure or an update of
  the plugin that collects, it is collected at once.
- After a failure the server tries again after 5 minutes, then waits longer each
  time, up to the interval.
- When many hosts connect at once, their collections wait in a queue: one to
  four minutes for 1,000 hosts ([performance](performance.md)).
- After a [login that follows failed attempts](alerts.md#collected-sooner),
  autostart, containers and command history of that host are collected at once,
  then every hour for up to a day.

## Fleet search and export

*Inventory → Search* looks through all hosts of the project that are not
archived: variables, command history, SSH keys (by fingerprint or a part of
the comment) and logins. Typed text, dates and *Exact* apply when you press
**Search**. What you typed is not kept in the URL.

- A search or an export returns at most 10,000 rows, and says when there is
  more. Exports are CSV or JSON. In CSV, a cell that a spreadsheet would read
  as a formula starts with `'`.
- Masking comes before the search: what is masked for you cannot be found.
- There is no search by host tag and no regular expressions.
- On many hosts, narrow the search for variables by host or name. With 1,000
  hosts, all pages took 9 seconds on SQLite and 31 on PostgreSQL.

## Storage lifecycle

Of most kinds the server keeps the last collection. Commands, logins, changes
and versions of files add up. Once an hour it deletes:

| Setting (Admin → Server settings → inventory) | Default | Deletes |
|---|---|---|
| `inventory.history_retention_days` | 180 | entries not seen in a collection for this many days |
| `inventory.history_max_entries_per_host` | 100000 | the least recently seen entries of a host over this count |
| `inventory.auth_events_retention_days` | 0 (off) | login events older than this many days |
| `inventory.auth_events_max_per_host` | 0 (off) | the oldest login events of a host over this count |
| `inventory.neighbours_retention_days` | 0 (off) | [machines on the networks](inventory/network.md#machines-on-the-networks), unless someone marked them, and their addresses, not seen for this many days; also what a host saw at a collection that long ago |
| `inventory.changes_retention_days` | 180 | [changes](inventory/changes.md#changes) older than this many days |
| `inventory.changes_max_per_host` | 20000 | the oldest changes of a host over this count |
| `inventory.file_versions_retention_days` | 0 (off) | versions of [watched files](inventory/changes.md#file-integrity) older than this many days, except the accepted and the current one |
| `inventory.backup_history_retention_days` | 0 (off) | what [backup checks](inventory/health.md#backups) saw more than this many days ago, except the last of each check on a host |

`0` means no limit. Keep the limit of commands per host above the number in
its history files: a command that is still in a file comes back at the next
collection. On the space used, see the
[metrics](observability.md#server-metrics) `platypus_inventory_*`.

## Findings

Most views show findings with a severity, a place, what to do, and how sure
the server is (`high`, `medium` or `low` confidence). They are also in
*Security*, and new serious ones can open an [alert](alerts.md). Hardware,
services and backups are not about security: they are in
[problems](inventory/health.md#problems).

- A kind counts in *Security* only while the policy collects it automatically.
- The checks run when a host is collected. After an upgrade of the server, new
  checks show after the next collection.
- The places never have the command in them.

**No findings does not prove that a host is clean.** Each section says what is
not looked at.

## Limits and scaling

*Collect now* goes on when you leave the page; the view says since when it runs. While it does, nobody starts a
second one of that kind on the host. If the server restarts meanwhile, press it again.
On a very busy server it [waits first](hosts.md#tasks) and starts by itself, also after a restart.

A collection has two minutes and starts no new part after 75 seconds. What a
limit left out is named in the view (*Not collected* or *incomplete*).

| Kind | At most per collection |
|---|---|
| Environment | 4,096 processes, 2,048 files, 16 MiB |
| Command history | 50,000 commands; a command is cut at 64 KiB; a file over 4 MiB is skipped |
| SSH | 2,000 keys of an account, 20,000 of a host, 16 MiB |
| Logins | 50,000 events of a log; the rest follows with the next collections |
| Credential files | 20,000; 500 of an account; 1,000 entries of a directory |
| Autostart | 20,000 entries; 2,000 from a user's own files |
| Containers | 5,000 containers and 5,000 images; 10 seconds and 8 MiB for a command |
| Updates | 2,000 updates (all are counted), 500 repositories, 500 keys, 5,000 items in all |
| Developer tools | 20,000 versions; 1,000 of a home, 200 of a version manager |
| Git repositories | 20,000; 500 of a home; 20 remotes of a repository |
| Network security | 5,000 items, 2,000 ports, 50 DNS servers of a file, 1,000 entries of a directory, 256 KiB of a file, 50,000 open files |
| Watched files | 2,000 files, 8 levels of directories, 16 MiB of a file, 64 MiB in all |
| Neighbours | 4,096 addresses of a host, 10,000 machines of a project |

Autostart, containers, credential files, network security and updates also stop
at 32 MiB and 2,000 warnings.

A page of the environment needs about five times the size of the snapshot in
memory. A comparison of 10 hosts at the limits needs up to 290 MiB; a server
makes two at a time, and a third one waits 10 seconds and then gets `503`.

## Troubleshooting

| What you see | What to do |
|---|---|
| `409` “… is held back from this agent” | <a id="older-agents"></a>The agent is too old for the collector. Upgrade it; it then gets the collector and is collected. |
| `409` with `plugin_not_installed` or `plugin_disabled` | The host is not Linux, or the collector was removed or switched off in the host's *Plugins*. On [macOS and Windows](inventory/environment.md#macos-and-windows) you install it. |
| `409` “inventory collection is disabled by policy” | The [policy](#policy) of the project or the host is `disabled`. |
| Only *Collect now* collects | The policy switches this kind off. |
| `404` “agent not connected” | The host is offline. What is stored stays readable. |
| Few processes or files; a user's history is missing | The agent does not run as root, or the file is not where the collector looks. See *Not collected* in the view. |
| Incomplete | A [limit](#limits-and-scaling) was reached, or a process changed while it was read. Collect again. |
| *The plugin lacks a permission* | The collector was installed without a permission that it asks for, for example through the API without `granted_capabilities`. Install it again and grant it. |
| Values are masked | You do not have `inventory:secrets`, or the policy is `masked`. |

## API and AI clients

<a id="per-host-api"></a>The views and lists have [API](api.md) routes, described
in the [API reference](https://platypus.overflow.host/docs/api-reference/inventory/). <a id="ai-agents-mcp"></a>AI
clients read the same data with [MCP tools](mcp.md#tools). They get no secret
values unless the server allows it
([details](mcp.md#environment-values-and-secrets)).
