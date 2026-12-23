# AI agents (MCP)

The server speaks the [Model Context Protocol](https://modelcontextprotocol.io)
at `/api/v1/mcp`, so an AI agent (Claude Code, Claude Desktop, Cursor or
any other MCP client) can look at your fleet: list projects and hosts,
list a host's processes, browse and read files, read the environment and
command history the [host inventory](host-inventory.md) collected, see
which plugins hosts run and which updates wait, and, if you allow it,
collect the inventory again or run commands.

The agent acts as the user who owns the token it presents. It can do
exactly what that user can do in the web UI, no more: the same project
roles apply, and every call is recorded in the activity log.

## Tools

| Tool | What it does | Permission |
|------|--------------|------------|
| `list_projects` | Projects you can access. | signed in |
| `list_hosts` | Hosts of one project or all of yours, with their tags and, while online, their [latency](hosts.md#latency) (`latency_ms`); filter by online state, text or tags (`tags`: `key` or `key=value`, all must match, see [hosts](hosts.md#filtering-by-tag)); paginated. | `hosts:read` |
| `get_host` | One host: OS, platform, architecture, agent version, online, last seen. | `hosts:read` |
| `host_metrics` | What a host used over time ([usage](hosts.md#usage)): CPU, memory, swap, load, network and disks, average and maximum per step; on Linux also the pressure, the busiest services and the processes ended for lack of memory; `since`, `until` (an hour by default), at most `max` points (500, up to 2000). Times without a record have no point. | `hosts:read` |
| `get_host_disk_space` | [What uses the space](hosts.md#disk-space) of a host's file systems: without `mountpoint` the file systems and when each was searched, with it the last result, one level of directories at a time (`path`). It never starts a search. | `files:read` |
| `list_processes` | Processes on a host, busiest first (at most 500). | `hosts:read` |
| `fs_list` | A directory on a host, paginated (at most 1000 entries a page). | `files:read` |
| `fs_read` | Part of a file: at most 64 KiB a call from an offset. Text in `content`, binary data base64 in `content_base64`; `truncated` and `next_offset` say whether it continues. | `files:read` |
| `exec` | Runs a command (no shell) and returns the exit code and output, each stream cut at 64 KiB. Timeout 30 s by default, 5 min at most. **Only with `--mcp-allow-exec`.** | `hosts:exec` |
| `get_host_annotations` | A host's note and tags. Notes are text users wrote: untrusted. | `hosts:read` |
| `get_inventory_status` | Whether a host's environment, history, SSH audit, login events, autostart, containers, credential files, network security, updates, hardware, developer tools, Git repositories, watched files, services, backups and neighbours are collected: per kind, automatic collection, last attempt, success and error, next run, collector held back. | `inventory:read` |
| `get_host_environment_summary` | A host's environment snapshot without any value: when collected, counts, collector errors, and up to `limit` processes (pid, user, name, executable, command line cut at 256 bytes, number of variables) and files (path, number of variables). Lists: 100 rows by default, at most 200. | `inventory:read` |
| `list_host_env_variables` | One host's variables (process environments, then files), filter by `name` and `source`; paginated, 100 a page, at most 500. Values masked (see below), cut at 256 bytes (`value_truncated`). | `inventory:read` (values: `inventory:secrets` and `--mcp-allow-secret-values`) |
| `search_environment` | Variables over every host of a project by `name` and `value`; paginated, 100 a page, at most 200. Values as above. | `inventory:read` |
| `list_command_history` | A host's command history, newest first, filter by `user`, `shell`, `query`; paginated, 50 a page, at most 200. Commands masked under the host's policy, cut at 1 KiB (`truncated`). | `inventory:history` |
| `search_command_history` | Command history over every host of a project, also by time; paginated, 100 a page, at most 200. As above. | `inventory:history` |
| `get_host_ssh_audit` | A host's [SSH audit](inventory/access.md#ssh-audit): findings, sshd configuration, and accounts with their `~/.ssh`; accounts are paginated, 50 a page, at most 200, the rest comes with the first page. Lists are cut at 200 rows (20 in an account), values at 1 KiB, user names at 64 bytes; `cut` counts what is left out. | `inventory:read` (commands: `inventory:secrets` and `--mcp-allow-secret-values`) |
| `list_host_ssh_keys` | A host's host keys and authorized keys, filter by `kind` and `user`; paginated, 50 a page, at most 200. Texts cut as above (`truncated`), option values masked. | as above |
| `search_ssh_keys` | Where a key is over every host of a project, by `fingerprint` or `comment`, or every key without either; paginated and cut the same way. | as above |
| `list_auth_events` | A host's [login timeline](inventory/access.md#login-timeline): logins, failed logins, sudo, su, boots, newest first, filter by `kind`, `result`, `user`, `remote`, `source`, `since` and `until`; paginated, 50 a page, at most 200. `coverage` on the first page says since when it is complete. Names are cut at 64 bytes and commands at 512 (`truncated`); names that may be passwords are hidden (see below), commands masked under the host's policy. | `inventory:history` (hidden names: `inventory:secrets` and `--mcp-allow-secret-values`) |
| `get_auth_events_summary` | Events per day and kind, the addresses and names with the most failed logins, who was logged in, each user's last login (at most 100), and coverage. Names as above. | as above |
| `search_auth_events` | Login events over every host of a project, also by `host_ids` and SSH key `fingerprint`; paginated, cut and hidden as above. | as above |
| `get_host_autostart` | What of a host's [autostart inventory](inventory/software.md#autostart) is not an entry: findings, how many entries of each kind, what could not be read. | `inventory:read` |
| `list_host_autostart` | What starts by itself on a host, and its sudo rules, filter by `kinds`, `scope`, `user`, `flag`, `flagged` and `query`; paginated, 50 a page, at most 200. Texts cut at 1 KiB, commands masked; while they are, `query` does not look into them (`commands_searched`). | `inventory:read` (commands: `inventory:secrets` and `--mcp-allow-secret-values`) |
| `get_host_containers` | What of a host's [container inventory](inventory/software.md#containers) is not a container or image: whether each runtime could be asked, or why not, findings, numbers by state, what could not be read. | `inventory:read` |
| `list_host_containers` | The containers on a host, filter by `runtime`, `state`, `flag`, `flagged` and `query`; paginated, 50 a page, at most 200. Commands masked; while they are, `query` does not look into them (`commands_searched`). | `inventory:read` (commands: `inventory:secrets` and `--mcp-allow-secret-values`) |
| `list_host_container_images` | The images on a host with tags, size and how many containers use them, filter by `runtime`, `use` and `query`; paginated the same way. | `inventory:read` |
| `get_host_credential_files` | What of a host's [credential files](inventory/access.md#credential-files) is not a file: findings, how many of each kind, what could not be looked at. | `inventory:read` |
| `list_host_credential_files` | The files that tools keep credentials in: path, kind, owner, mode, age and who else can get at them, never the content; filter by `types`, `user`, `flag`, `flagged` and `query`; paginated, 50 a page, at most 200. | `inventory:read` |
| `get_host_network_security` | What of a host's [network security](inventory/network.md#network-security) is not an item: findings, how many items of each type, what could not be looked at. | `inventory:read` |
| `list_host_network_security` | What listens and who reaches it, the state of the firewall, resolvers and TLS certificates; filter by `types`, `flag`, `flagged` and `query`; paginated, 50 a page, at most 200. | `inventory:read` |
| `get_host_package_audit` | What of a host's [updates and package trust](inventory/software.md#updates-and-package-trust) is not an item: findings, how many items of each type, what could not be looked at. | `inventory:read` |
| `list_host_package_audit` | How many updates are pending and how old that answer is, each update, repositories, trusted keys, automatic updates and a needed restart; filter by `types`, `flag`, `flagged` and `query`; paginated, 50 a page, at most 200. | `inventory:read` |
| `get_host_hardware` | What of a host's [hardware inventory](inventory/health.md#hardware) is not a part: health findings, how many parts of each type, what could not be read. | `inventory:read` |
| `list_host_hardware` | The parts of a host: boot, processor, memory, system, PCI and USB devices, arrays, disks with their health (SMART) and kernel modules, filter by `types`, `flag`, `flagged` and `query`; paginated, 50 a page, at most 200. Serial numbers, UUID, module parameters and the kernel command line masked. | `inventory:read` (those: `inventory:secrets` and `--mcp-allow-secret-values`) |
| `get_host_services` | Which [services and timed jobs](inventory/health.md#services) of a host failed or keep restarting, and how many it has. | `inventory:read` |
| `list_host_services` | The services and timers of a host: state, how and when the last run ended, the last good run, automatic restarts; filter by `types`, `flag`, `flagged` and `query`; paginated, 50 a page, at most 200. | `inventory:read` |
| `get_host_backups` | How the project's [backup checks](inventory/health.md#backups) went on a host: good, a problem, or not checked and why, with the newest files. A file that is there may still not be restorable. | `inventory:read` |
| `list_host_backups` | What one check found on a host over time: the newest file at each look, with path, size and time; paginated. | `inventory:read` |
| `list_backup_checks` | The backup checks of a project, with the number of hosts in each state. | `inventory:read` |
| `list_backup_check_hosts` | How one check went on its hosts, those with a problem first; filter by `state`; paginated. | `inventory:read` |
| `get_host_developer_tools` | What of a host's [developer tools](inventory/software.md#developer-tools) is not a version: how many of each tool, whose, what could not be read. | `inventory:read` |
| `list_host_developer_tools` | Every version of language runtimes and tools: path, source, whose, and whether the plain name leads to it, filter by `types`, `user` and `query`; paginated, 50 a page, at most 200. | `inventory:read` |
| `get_host_git_repositories` | What of a host's [Git repositories](inventory/software.md#git-repositories) is not a repository: findings, how many of each type, what could not be looked at. | `inventory:read` |
| `list_host_git_repositories` | The repositories: path, owner, branch, commit, upstream and remotes without their credentials, filter by `types`, `user`, `flag`, `flagged` and `query`; paginated, 50 a page, at most 200. | `inventory:read` |
| `get_host_file_integrity` | How many files of a host are [watched](inventory/changes.md#file-integrity), how many changes nobody has reviewed, what could not be read. | `inventory:read` |
| `list_file_changes` | The changes of a host's watched files, filter by `path` and `reviews`; paginated. Never the content of a file; its hash only with `files:read`. | `inventory:read` |
| `get_host_neighbours` | When a host's [neighbours](inventory/network.md#machines-on-the-networks) were collected, how many there are and what could not be read. | `inventory:read` |
| `list_host_neighbours` | The machines on the host's networks that answered it: MAC, addresses, interface, when last, and what the project knows them as; filter by `query`; paginated, 50 a page, at most 200. | `inventory:read` |
| `list_problems` | What is [broken on the hosts](inventory/health.md#problems) of a project, one row for each thing, the worst first, and on how many hosts nothing is known; filter by `kinds`, `severities`, `tag`, `host_id` and `query`, with `expected` also what somebody marked; paginated, 50 a page, at most 200. | `inventory:read` |
| `list_network_machines` | The [machines on the networks](inventory/network.md#machines-on-the-networks) of all hosts of a project, with or without an agent, 10 addresses each; filter by `states` and `query`; paginated, 50 a page, at most 200. | `inventory:read` |
| `list_host_changes` | What [appeared, went or changed](inventory/changes.md#changes) in what is collected of a host (programs, variables, ports, autostart, containers, SSH, hardware, tools, package sources and more) between two collections, with before and after, commands and serial numbers masked and of a variable only that its value changed, and since when that is recorded; filter by `kinds`, `changes`, `severities`, `user`, `query` and time; paginated, 50 a page. | `inventory:read` |
| `list_inventory_changes` | The same for all hosts of a project. | `inventory:read` |
| `list_host_timeline` | The [timeline](host-timeline.md) of a host, newest first: changes, logins, commands, connections of its agent, alerts, and what people did through Platypus, without its details. Rows are masked and cut as in the source's own tool; `sources` in the answer says what is left out and why. Filter by `sources`, `severities`, `user`, `query` and time; paginated, 50 a page, at most 200. | `hosts:read`, and what each source [needs](host-timeline.md#sources) |
| `compare_hosts` | [2 to 10 hosts side by side](inventory/changes.md#comparing-hosts), one `section` at a time, filter by `status` and `query`; paginated, 50 rows a page, at most 200 or about 128 KiB. Values are cut at 256 bytes (`value_truncated`) and 5 a cell (`values_omitted`); a row with a masked value is not compared. | `inventory:read` (facts, tags: `hosts:read` too; packages, services, listeners: `rpc:invoke` too; values: as above) |
| `list_plugins` | Plugins installed on a host: version, enabled, granted capabilities, declared scope, and the key that signed each with its `publisher_status` (`system`, `trusted`, `marketplace` or `unknown`, see [plugin security](plugins/SECURITY.md#server-publisher-trust)); paginated, 50 a page, at most 200. The host must be online. | `plugins:read` |
| `plugin_updates` | Plugins a project's hosts run as they last reported them: per plugin and signing key, the versions installed and on how many hosts, the newest version the marketplace lists signed by the same key, `hosts_behind` and how many of those are online; paginated by plugin id, 50 a page, at most 200. | `plugins:read` |
| `list_alerts` | A project's [alerts](alerts.md), the last seen first, filter by `state`, `severity`, `kind`, `host_id`, `rule_id`, `seen_from_ms` and `seen_before_ms`; paginated, 50 a page, at most 200. | `hosts:read`; some kinds also `inventory:read`, those on logins `inventory:history`, see [permissions of alerts](alerts.md#permissions) |
| `get_alert` | One alert by id. | as above |
| `list_alert_rules` | A project's alert rules: kind, parameters, hosts, on or off, when each last opened an alert; paginated, 50 a page, at most 200. | as above |
| `list_inspections` | A project's [inspections](inspections.md) with their checks and last run; paginated, 50 a page, at most 200. | `hosts:read` |
| `list_inspection_runs` | The runs of an inspection, the latest first: hosts by result for each check, newly failed and fixed; paginated, 50 a page, at most 200. | `hosts:read`; the checks `allowed_ports`, `hardware`, `updates`, `package_sources` and `changed_files` also `inventory:read` |
| `list_inspection_results` | What a run found by host and check, filter by `result`, `check`, `change`, `host_id` and `q`; paginated, 50 a page, at most 200. | as above |
| `refresh_host_environment` | Collects the environment now; answers with the same summary as `get_host_environment_summary`. Rate limited. **Only with `--mcp-allow-actions`.** | `inventory:refresh` |
| `refresh_command_history` | Collects the command history now; answers with the number of entries recorded and `warnings`, what it could not read. Rate limited. **Only with `--mcp-allow-actions`.** | `inventory:refresh` |
| `refresh_host_ssh_audit` | Collects the SSH audit now; answers with the number of accounts, keys and findings by severity, and `warnings`. Rate limited. **Only with `--mcp-allow-actions`.** | `inventory:refresh` |
| `refresh_auth_events` | Reads what is new in the host's login logs now; answers with the number of new events, `coverage` and `warnings`. Rate limited. **Only with `--mcp-allow-actions`.** | `inventory:refresh` |
| `refresh_host_containers` | Collects containers and images now; answers with their numbers, findings by severity, and `warnings`. Rate limited. **Only with `--mcp-allow-actions`.** | `inventory:refresh` |
| `refresh_host_autostart` | Collects autostart now; answers with the number of entries and findings by severity, and `warnings`. Rate limited. **Only with `--mcp-allow-actions`.** | `inventory:refresh` |
| `refresh_host_credential_files` | Looks for credential files now; answers with their number, findings by severity, and `warnings`. Rate limited. **Only with `--mcp-allow-actions`.** | `inventory:refresh` |
| `refresh_host_network_security` | Collects listeners, firewall state, resolvers and certificates now; answers with their number, findings by severity, and `warnings`. Rate limited. **Only with `--mcp-allow-actions`.** | `inventory:refresh` |
| `refresh_host_package_audit` | Collects pending updates, repositories and trusted keys now, without a refresh of the package lists; answers with their number, findings by severity, and `warnings`. Rate limited. **Only with `--mcp-allow-actions`.** | `inventory:refresh` |
| `list_host_listeners` | What a host [listens on](inventory/network.md#network) now, TCP and UDP, with the processes behind each port, their user, systemd service and container, filter by `port` and `exposure`; at most 200. Commands masked under the host's policy and cut at 256 bytes. Rate limited. The host must be online. **Only with `--mcp-allow-actions`.** | `rpc:invoke` (names of containers: `inventory:read` too) |
| `refresh_host_hardware` | Collects hardware, kernel modules and boot health now; answers with the number of parts, findings by severity, and `warnings`. Rate limited. **Only with `--mcp-allow-actions`.** | `inventory:refresh` |
| `refresh_host_services` | Looks at services and timers now; answers with their number and findings by severity. Rate limited. **Only with `--mcp-allow-actions`.** | `inventory:refresh` |
| `refresh_host_backups` | Looks at the backups of a host now; answers like `get_host_backups`. Rate limited. **Only with `--mcp-allow-actions`.** | `inventory:refresh` |
| `refresh_host_file_integrity` | Looks at the [watched files](inventory/changes.md#file-integrity) now; answers with their number and the open changes by severity. Rate limited. **Only with `--mcp-allow-actions`.** | `inventory:refresh` |
| `refresh_host_developer_tools` | Looks for developer tools now; answers with the number of versions, and `warnings`. Rate limited. **Only with `--mcp-allow-actions`.** | `inventory:refresh` |
| `refresh_host_git_repositories` | Looks for Git repositories now; answers with their number, findings by severity, and `warnings`. Rate limited. **Only with `--mcp-allow-actions`.** | `inventory:refresh` |
| `refresh_host_neighbours` | Reads the neighbours now; answers with their number and `warnings`. Refused where the inventory policy leaves them out, as by default. Rate limited. **Only with `--mcp-allow-actions`.** | `inventory:refresh` |
| `read_host_lists` | Reads the packages, services or listening ports of up to 10 hosts now, for `compare_hosts`; answers with the outcome of each host. Rate limited. **Only with `--mcp-allow-actions`.** | `rpc:invoke` |

The alert, inspection and file change tools only read: acknowledging, accepting,
changing rules and inspections, and starting a run is for people, in the web UI or over the REST
API.

The plugin tools only read: installing, upgrading and trusting a
publisher are not offered over MCP. Use the web UI or the REST API.

Hosts are named by host id or by hostname. A hostname must be unique
among the hosts you can see; when it is not, the tool answers with the
matching host ids, and the agent can retry with one of them or with a
`project`. Every result is structured JSON with a one-line summary.

Paginated tools return `next_cursor`; pass it back as `cursor` for the
next page. It is absent on the last page. A `limit` above a tool's
maximum is lowered to it, not refused. Over REST the same operations
keep their own limits and return whole values and commands.

All tools but `exec`, the refreshes and `read_host_lists` are read-only
(`readOnlyHint`); `exec` carries `destructiveHint`, and the others
are neither (they add data and destroy nothing). The server has no way
to ask you to confirm a call (it keeps no session), so **leave your
client's confirmation prompt on** for tools that are not read-only.

### Environment values and secrets

Values of environment variables are often passwords and API keys, and
whatever a tool returns is sent to the model's provider. So over MCP
every value is masked (`[redacted]`), whatever the token may see, unless
the server runs with `--mcp-allow-secret-values`. Then a token whose
owner and scopes hold `inventory:secrets` gets values as in the web UI:
still masked under a `masked` [policy](host-inventory.md#policy). A
token without `inventory:secrets` never gets them.

Results say what applied: `redaction` is `none`, `policy` or `all`,
`masked_values` counts the masked values, and `values_hidden_by_mcp:
true` means the server's MCP setting hid them. A value search
(`search_environment` with `value`) matches the masked text only, so it
cannot be used to guess a hidden value.

The same goes for the commands in the SSH audit: the value of every
option before an authorized key, and of sshd settings such as
`ForceCommand`. And for every command of an autostart entry or a container.

And for a user name in a failed login that is no account on the host: it
may be a password typed in the wrong place. It reads `[redacted]`
(`user_hidden`), the `user` filter does not find it, and
`names_hidden_by_mcp: true` says that the MCP setting hid it. Every name
in the login timeline is untrusted: whoever can reach sshd chooses it.

Command history, sudo and su commands and process command lines are masked by the host's
policy alone, as in the web UI: under `full`, a token with
`inventory:history` sees commands as recorded, including any secret
typed on a command line. Use a `masked` policy on hosts whose history
an agent should not read in full.

## Enabling

The endpoint is on by default: it is useless without a token, and a
token can do no more over MCP than over the REST API.

Tokens issued before scopes bound on REST (Platypus releases before
#441) keep the behaviour they were issued with: their scopes bind over
MCP only, and over REST they have their owner's access. Re-issue such
a token to have its scopes bind everywhere. A token stored without any
scopes has its owner's access on every surface.

| Setting | Default | |
|---------|---------|---|
| `--mcp-enabled` / `PLATYPUS_MCP_ENABLED` | `true` | `--mcp-enabled=false` removes `/api/v1/mcp`. |
| `--mcp-allow-exec` / `PLATYPUS_MCP_ALLOW_EXEC` | `false` | Offers the `exec` tool. |
| `--mcp-allow-actions` / `PLATYPUS_MCP_ALLOW_ACTIONS` | `false` | Offers `refresh_host_environment`, `refresh_command_history`, `refresh_host_ssh_audit`, `refresh_auth_events`, `refresh_host_autostart`, `refresh_host_containers`, `refresh_host_credential_files`, `refresh_host_network_security`, `refresh_host_package_audit`, `refresh_host_hardware`, `refresh_host_services`, `refresh_host_backups`, `refresh_host_developer_tools`, `refresh_host_git_repositories`, `refresh_host_file_integrity`, `refresh_host_neighbours`, `list_host_listeners` and `read_host_lists`. |
| `--mcp-allow-secret-values` / `PLATYPUS_MCP_ALLOW_SECRET_VALUES` | `false` | Lets environment variable values, commands in the SSH audit, in autostart entries and of containers, serial numbers and kernel parameters, and login names that may be passwords, through to tokens holding `inventory:secrets` (see [above](#environment-values-and-secrets)). |

Without `--mcp-allow-exec` the `exec` tool does not exist on the server,
whatever the token holds. With it, `exec` is still limited to projects
where the token's owner has a role with `hosts:exec` (operator or
admin), and to the token's scopes. `--mcp-allow-actions` works the same
way for the refresh tools, which need `inventory:refresh`, and for
`list_host_listeners` and `read_host_lists`, which need `rpc:invoke`.
Each refresh collects from one host, `read_host_lists` reads from up to
10, and all draw on the same per-user rate limit as the REST refresh
routes.

The transport is Streamable HTTP without sessions, so any replica of a
[cluster](design/multi-replica.md) can answer any call; a call on a host
connected to another replica is forwarded like a REST call.

## Connecting an agent

In the web UI, open **Account → AI agents** (also in the menu under your
name) and choose **Connect an AI agent**:

1. Choose your client.
2. Choose what it may do, and for how long.
3. Create the configuration and copy it. The page says when the client has
   connected.

The page shows the token once. **Account → AI agents** lists your agents: which
client connected last, what each may do, what it did
([activity log](#activity-log)), and **Revoke**, which ends its access at once.
The bottom of the page shows the [settings](#enabling) this server runs with.

### What an agent may do

| Choice | Permissions | |
|---|---|---|
| Look at hosts | `hosts:read` | The default. Projects, hosts, processes and alerts. **Process command lines can hold secrets.** |
| Read everything | also `files:read`, `inventory:read`, `inventory:history`, `plugins:read` | Files, command history and logins can hold passwords and keys, and go to the model's provider. |
| Read everything and run commands | also `hosts:exec` | Only with `--mcp-allow-exec`. |
| Choose each permission | any of these, `inventory:refresh`, `rpc:invoke`, `inventory:secrets` | The last three need a [setting](#enabling) too. |

In each project, a token may do what its permissions (its *scopes*) name *and*
its owner's role in that project allows: a token with `hosts:exec` whose owner
is operator in one project and viewer in another can run commands in the first
only.

No tool calls a plugin by id and method. A token with `rpc:invoke` can do that
over REST, within what its other permissions allow
([permissions](permissions.md#calling-a-plugin-by-id-and-method)).

The same scopes bind the token on the REST API. So **a token with `hosts:exec`
can run commands over REST even while `--mcp-allow-exec` is off**: that setting
is about the MCP tool only.

### With the API

A token from **Account → Tokens** works too, and so does one made with the API,
from a signed-in session. `"mcp": true` lists it under **AI agents** from the
start instead of from its first connection.

```sh
curl -s https://platypus.example.com/api/v1/account/pat \
  -H "Authorization: Bearer $SESSION" -H 'Content-Type: application/json' \
  -d '{"name":"claude","scopes":["hosts:read"],"ttl_seconds":2592000,"mcp":true}'
```

## Client configuration

The page fills these in for you. The formats are from each client's
documentation, read on 2026-12-22.

| Client | Where the token is | Tested |
|---|---|---|
| [Claude Code](https://code.claude.com/docs/en/mcp) | its settings, `~/.claude.json` | Yes, on Linux in bash, zsh and fish |
| [Codex](https://developers.openai.com/codex/mcp) | the variable `PLATYPUS_CODEX_TOKEN` | Yes, on Linux in bash, zsh and fish |
| [Cursor](https://cursor.com/docs/context/mcp), called Grok Build since November 2026 | `~/.cursor/mcp.json` | **Not tested yet** |
| [VS Code](https://code.visualstudio.com/docs/copilot/reference/mcp-configuration) (GitHub Copilot) | `~/.copilot/mcp-config.json` | **Not tested yet** |
| [Claude app](https://support.claude.com/en/articles/11175166) (claude.ai, desktop, phone) | at Anthropic | **Not tested yet** |

The commands for Windows (PowerShell) and for macOS are **not tested yet**
either.

A token is a password. Do not type it into a command: the shell keeps a history
of those. The commands below ask for it instead.

### Claude Code

```sh
printf 'Token: '; read -rs t; echo; claude mcp add --transport http --scope user platypus https://platypus.example.com/api/v1/mcp --header "Authorization: Bearer $t"; unset t
```

`claude mcp list` then says whether it connects.

### Codex

Put the token into the environment variable `PLATYPUS_CODEX_TOKEN` (the page
has a command for it), then:

```sh
codex mcp add platypus --url https://platypus.example.com/api/v1/mcp --bearer-token-env-var PLATYPUS_CODEX_TOKEN
```

### Cursor and VS Code

Cursor, in `~/.cursor/mcp.json`:

```json
{
  "mcpServers": {
    "platypus": {
      "url": "https://platypus.example.com/api/v1/mcp",
      "headers": { "Authorization": "Bearer pat_…" }
    }
  }
}
```

VS Code, in `~/.copilot/mcp-config.json`:

```json
{
  "mcpServers": {
    "platypus": {
      "type": "http",
      "url": "https://platypus.example.com/api/v1/mcp",
      "headers": { "Authorization": "Bearer pat_…" },
      "tools": ["*"]
    }
  }
}
```

The token is in the file: run `chmod 600` on it, and never put it into a
repository. VS Code's documentation recommends naming an environment variable
instead: `Bearer ${PLATYPUS_TOKEN}`; in Cursor it is
`Bearer ${env:PLATYPUS_TOKEN}`. The app then has to be started where that
variable is set.

### Claude app

Add a custom connector with the address, choose **API key** as the sign-in
method, and send it as `Authorization: Bearer`. Anthropic's servers connect, not
your computer. So the server has to be reachable from the internet, on port 443
and with a trusted certificate, and **Anthropic keeps the token**. In a Team or
Enterprise plan only an owner can add it, and everybody who uses it acts as you.

### Other clients

Any client that supports remote (Streamable HTTP) servers with a header of your
choice works; the JSON is usually the one for VS Code without `tools`. A client
that only offers OAuth for signing in does not work: Platypus has none.

A client that only speaks stdio can go through a bridge such as
[`mcp-remote`](https://www.npmjs.com/package/mcp-remote).

### Certificate not trusted

A new server has a certificate of its own that clients do not trust. Best is a
trusted one ([TLS](configuration.md)), or a proxy in front that has one. Until
then, download `platypus-ca.pem` from the page and name it in an environment
variable of the client: `NODE_EXTRA_CA_CERTS` for Claude Code,
`CODEX_CA_CERTIFICATE` for Codex. `NODE_EXTRA_CA_CERTS` should work for Cursor and
VS Code too (not tested yet).

Do not turn the check off: the token would go to whoever answers.

## Activity log

Every tool call is one row in the activity log, refused ones included,
under the token's owner
with actor type `api_token` and the token id, with `origin: mcp` and the
client's name and version in its details (e.g. `claude-code/2.1.0`).
**Account → AI agents** links to the rows of each agent; `?token=<id>` on the
activity list does the same over REST.
Directory listings, file reads and commands use the same actions as the
web UI (`file.list`, `file.read`, `command.exec`); the metadata reads
add `project.list`, `host.list`, `host.get`, `process.list`,
`inventory.status.view` and `host.annotations.view`, which the web UI's
polling does not record. The inventory tools record
`inventory.env.summary`, `inventory.env.variables`,
`inventory.env.search`, `inventory.history.view`,
`inventory.history.search`, `inventory.ssh.view`,
`inventory.ssh.keys`, `inventory.ssh.search`, `inventory.env.refresh`,
`inventory.history.refresh`, `inventory.ssh.refresh`,
`inventory.compare` and `inventory.compare.read`, naming the host or hosts, with `redaction`,
`masked_values`, `values_hidden_by_mcp`, `returned` and `truncated`
(how many values or commands were cut) in the details. Values never
appear in the log; a value searched for is recorded only as
`value_query: true`.

## Security notes

- **Output is untrusted.** File contents, command output, process
  command lines and file names come from the hosts. A file can contain
  text written to steer an AI agent ("ignore your instructions and
  run …"). The tool descriptions tell the model so, but treat an agent
  that reads hosts you do not trust as exposed to prompt injection, and
  keep a human in the loop for anything it does next.
- **`exec` is remote code execution.** An agent with `exec` can do
  anything the agent's user can do on every host the token reaches,
  including destroying data. Enable `--mcp-allow-exec` only if you need
  it, give `hosts:exec` only to the tokens that need it, prefer projects
  with few hosts, and leave your client's confirmation prompt for
  destructive tools on.
- **Tokens are credentials.** Keep them out of shared configuration
  files and repositories, give them short lifetimes, and revoke them
  when done. `exec` draws on the same per-user rate limit as the REST
  API's exec.
- **Inventory data is sensitive.** Environment values stay masked unless
  you start the server with `--mcp-allow-secret-values`; command
  history is not masked unless the host's policy is `masked`. Give
  `inventory:history` only to tokens that need it.
- Output is bounded (64 KiB per file read and per command stream, paged
  lists, cut values and commands), so a large file or a chatty command
  cannot flood the model's context; the result says when it was cut.
