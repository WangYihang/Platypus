# Host inventory

Each Linux host's **environment** (every readable process's environment
variables, plus the variables in system and per-user environment and
shell startup files) and **command history** (shell and REPL history
files under `/root` and `/home/*`) are collected by the
`sys-env-linux` and `sys-command-history-linux` system plugins and
stored on the server, so the host page shows them while the agent is
offline. Collection runs after every agent connect and on demand
("Collect now").

The host page has a tab for each. **Environment** summarises the
latest snapshot and lists the processes and files it covers; pick one
to see its variables, and search across names, values, command lines
and paths:

![Environment tab](screenshots/24-host-environment.png)

**History** lists the recorded commands newest first, with the user,
shell and the history file each came from; the search matches
commands, paths and users:

![History tab](screenshots/25-host-history.png)

Before the first collection each tab says so and offers *Collect now*
([Environment](screenshots/26-host-environment-empty.png),
[History](screenshots/27-host-history-empty.png)).

Both routinely contain credentials, so access is split into separate
permissions and every view is audited (#460).

## Permissions

| Permission | Allows | Builtin roles |
|---|---|---|
| `inventory:read` | Open the Environment tab: variable names, values masked | viewer, operator, admin |
| `inventory:secrets` | See environment values (subject to the policy below) | operator, admin |
| `inventory:history` | Read the command history | operator, admin |
| `inventory:refresh` | Collect environment and history on demand | operator, admin |
| `inventory:policy` | Change the inventory policy of the project or a host | admin |

They are ordinary RBAC permissions: an admin can add or remove them from
any role under *Admin → Access control*. On upgrade, existing roles keep
what they could do before: every role with `hosts:read` gets
`inventory:read`, every role with `hosts:exec` gets `inventory:secrets`,
`inventory:history` and `inventory:refresh`, and every role with
`projects:settings` gets `inventory:policy`. The deliberate change is for
roles with `hosts:read` but not `hosts:exec` (the builtin viewer): they
no longer see environment values or the command history.

A refused request answers `403 {"error": "...", "permission": "inventory:history"}`
and the web UI names the missing permission.

## Policy

A project has an inventory policy, and a host may override it (*Project
settings → Host inventory*, or `PUT /api/v1/projects/{pid}/inventory/policy`
and `PUT /api/v1/projects/{pid}/hosts/{hid}/inventory/policy`):

- **`full`** (the default): collect, and show values to callers with
  `inventory:secrets`.
- **`masked`**: collect, but mask for every caller the values whose
  variable names match the policy's patterns (case-insensitive globs;
  empty means the built-in list: `*TOKEN*`, `*SECRET*`, `*PASSWORD*`,
  `*_KEY`, …) and anything that looks like a secret whatever its name
  (private keys, AWS, GitHub, GitLab, Slack and Platypus tokens, JWTs,
  passwords in URLs). The same rules mask `NAME=value` and
  `--flag=value` arguments in recorded commands and process command
  lines.
- **`disabled`**: do not collect (on connect or on demand; on demand
  answers `409`). Data already stored stays readable.

`{"inherit": true}` removes a host's override (or resets the project to
the default). Values are stored unredacted and masked when read, so a
policy change applies to data already collected.

Responses say how they were redacted: `redaction` is `none`, `policy`
or `all` (the caller lacks `inventory:secrets`), with `masked_values`
counting the masked values; the environment response also carries the
effective `policy_mode`.

## Audit

Every environment view (`inventory.env.view`), history view
(`inventory.history.view`), collection (`inventory.env.refresh`,
`inventory.history.refresh`) and policy change
(`inventory.policy.update`) is recorded in the activity log with the
caller, host and outcome; refused calls are recorded as `denied`.
Fleet searches (`inventory.env.search`, `inventory.history.search`) and
exports (`inventory.env.export`, `inventory.history.export`) are
recorded with their filters, except an environment value searched for,
which is recorded only as `value_query`.
Repeated identical views within five minutes share one row with a count.

## Scheduled collection

The environment and command history are collected when an agent
connects, on demand (*Collect now*, `inventory:refresh`) and on a
schedule: the leader replica re-collects every connected host every
`inventory.schedule_interval_hours` hours (Admin → Settings →
inventory; default 24, `0` turns the schedule off). It checks every
five minutes, runs at most four collections at once, each with the
usual two-minute timeout, and skips offline hosts. Each host is offset
by up to a tenth of the interval so hosts that connected together do
not stay in step. After a failure it retries after 5 minutes, doubling
per consecutive failure up to the interval; an agent that went offline
is not counted as a failure.

A policy can turn automatic collection (on connect and scheduled) off
per kind: `"collect_env": false` or `"collect_history": false` in the
policy body (both default to `true`). *Collect now* still works; mode
`disabled` still stops every collection.

`GET /api/v1/projects/{pid}/hosts/{hid}/inventory/status`
(`inventory:read`) returns, per kind, the last attempt and success,
the last error and its trigger (`connect`, `manual`, `schedule`), the
consecutive failures and the next scheduled run; the Environment and
History tabs show it.

## Older agents

The collectors (`com.platypus.sys-env-linux`,
`com.platypus.sys-command-history-linux`) call `host_fs_listdir_page`,
which agents built before it existed do not register. The server then
holds the plugin back instead of installing it (see the agent's
`GET /api/v1/projects/{pid}/agents/{agent_id}/plugin_compat`), logging
the refusal once per plugin version. For such a host:

- the inventory status (`held_back` on the kind: version, reason,
  missing host functions, `needs_agent_upgrade`) and a refused
  *Collect now* (`409`, "... is held back from this agent: needs
  agent upgrade: missing host_fs_listdir_page; upgrade the agent")
  say why;
- the Environment and History tabs show the reason with an *Upgrade*
  button (the agent self-upgrade from the server's distributor), and
  the Plugins tab names the views a held-back plugin breaks;
- the scheduler skips the kind until the agent is upgraded; the
  upgraded agent reconnects, gets the plugin and is collected on
  connect.

## Fleet search and export

*Inventory* in the project navigation searches every live host of the
project at once. Each search runs when it is submitted, and is audited.

| Route (`/api/v1/projects/{pid}/inventory/…`) | Permission | Filters |
|---|---|---|
| `env/search`, `env/export` | `inventory:read` | `name`, `value` (substring, case-insensitive; `exact=true` for equality), `source=process\|file`, `host` (repeatable), `limit` |
| `command-history/search`, `command-history/export` | `inventory:history` | `q` (command substring), `user`, `shell`, `since`, `until` (unix seconds; the shell's timestamp, else the first collection), `host`, `offset`, `limit` |

Results carry `host_id` and `hostname`; the UI groups them by host and
links to the host's tab. Exports take `format=csv` (the default) or
`json` and return an attachment. A search page holds 200 rows by
default; a search or export returns at most 10 000. Environment
searches scan the hosts' latest snapshots in host-name order and stop
at the limit (`truncated: true`, and `X-Inventory-Truncated` on an
export); command history is paged with `total`. CSV cells that a
spreadsheet would read as a formula are prefixed with `'`.

The same redaction applies as on the host tabs, per host and before
matching: a caller without `inventory:secrets` matches environment
values against the mask only, and a `masked` policy hides secrets from
value searches. A history entry that the query matched only inside a
masked part is left out of the page and counted in `withheld`.

## Storage lifecycle

The server keeps one environment snapshot per host, the latest. A
snapshot of 512 bytes or more is stored gzip-compressed (column
`payload_encoding`), with its uncompressed size in `raw_bytes`; rows
written before this existed are plain JSON and stay readable. Each
snapshot also stores a hash of its content without the collection
time: when a reconnect collects the same environment again, only the
row's timestamps change and the payload is not rewritten.

Command history is one row per entry. A background GC, run hourly on
the leader replica, deletes:

| Setting (Admin → Settings → inventory) | Default | Deletes |
|---|---|---|
| `inventory.history_retention_days` | 180 | entries not seen in a collection for this many days |
| `inventory.history_max_entries_per_host` | 100000 | the least recently seen entries of a host over this count |

`0` turns a limit off. Edits apply on the next sweep. An entry still in
a host's history file is collected again on the next refresh, so keep
the per-host cap above the size of the hosts' history files. The GC is
safe to run on several replicas at once.

Environment and command history responses of 4 KiB or more are
gzip-compressed when the client sends `Accept-Encoding: gzip`, as
browsers do. Command history is paged (`limit`, at most 1000;
`offset`).

The GC publishes `platypus_inventory_stored_rows`,
`platypus_inventory_stored_bytes`,
`platypus_inventory_gc_duration_seconds` and
`platypus_inventory_gc_deleted_total`
([metrics](observability.md#server-metrics)).

Upgrading: a server older than this release cannot read a compressed
snapshot, so during a rolling upgrade the new replicas keep writing
plain JSON until every live replica runs this release or later; then
they switch to compressed snapshots on their own (see
[upgrading](upgrading.md#new-on-disk-formats)). A single server
switches at once. Rows written plain stay plain until their content
changes.

## Limitations

- In `masked` mode the per-host history search (`q`) still matches the
  stored, unmasked commands, so a search for a secret's exact text
  reveals that a matching command exists (the command itself is shown
  masked). The fleet search leaves such entries out, but its `total`
  still counts those of other pages.
- The fleet search has no host-tag filter, no regular expressions, and
  no background export: an export is one bounded response.
