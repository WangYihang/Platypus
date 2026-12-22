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
| `list_processes` | Processes on a host, busiest first (at most 500). | `hosts:read` |
| `fs_list` | A directory on a host, paginated (at most 1000 entries a page). | `files:read` |
| `fs_read` | Part of a file: at most 64 KiB a call from an offset. Text in `content`, binary data base64 in `content_base64`; `truncated` and `next_offset` say whether it continues. | `files:read` |
| `exec` | Runs a command (no shell) and returns the exit code and output, each stream cut at 64 KiB. Timeout 30 s by default, 5 min at most. **Only with `--mcp-allow-exec`.** | `hosts:exec` |
| `get_host_annotations` | A host's note and tags. Notes are text users wrote: untrusted. | `hosts:read` |
| `get_inventory_status` | Whether a host's environment, history, SSH audit, login events, autostart and containers are collected: per kind, automatic collection, last attempt, success and error, next run, collector held back. | `inventory:read` |
| `get_host_environment_summary` | A host's environment snapshot without any value: when collected, counts, collector errors, and up to `limit` processes (pid, user, name, executable, command line cut at 256 bytes, number of variables) and files (path, number of variables). Lists: 100 rows by default, at most 200. | `inventory:read` |
| `list_host_env_variables` | One host's variables (process environments, then files), filter by `name` and `source`; paginated, 100 a page, at most 500. Values masked (see below), cut at 256 bytes (`value_truncated`). | `inventory:read` (values: `inventory:secrets` and `--mcp-allow-secret-values`) |
| `search_environment` | Variables over every host of a project by `name` and `value`; paginated, 100 a page, at most 200. Values as above. | `inventory:read` |
| `list_command_history` | A host's command history, newest first, filter by `user`, `shell`, `query`; paginated, 50 a page, at most 200. Commands masked under the host's policy, cut at 1 KiB (`truncated`). | `inventory:history` |
| `search_command_history` | Command history over every host of a project, also by time; paginated, 100 a page, at most 200. As above. | `inventory:history` |
| `get_host_ssh_audit` | A host's [SSH audit](host-inventory.md#ssh-audit): findings, sshd configuration, and accounts with their `~/.ssh`; accounts are paginated, 50 a page, at most 200, the rest comes with the first page. Lists are cut at 200 rows (20 in an account), values at 1 KiB, user names at 64 bytes; `cut` counts what is left out. | `inventory:read` (commands: `inventory:secrets` and `--mcp-allow-secret-values`) |
| `list_host_ssh_keys` | A host's host keys and authorized keys, filter by `kind` and `user`; paginated, 50 a page, at most 200. Texts cut as above (`truncated`), option values masked. | as above |
| `search_ssh_keys` | Where a key is over every host of a project, by `fingerprint` or `comment`, or every key without either; paginated and cut the same way. | as above |
| `list_auth_events` | A host's [login timeline](host-inventory.md#login-timeline): logins, failed logins, sudo, su, boots, newest first, filter by `kind`, `result`, `user`, `remote`, `source`, `since` and `until`; paginated, 50 a page, at most 200. `coverage` on the first page says since when it is complete. Names are cut at 64 bytes and commands at 512 (`truncated`); names that may be passwords are hidden (see below), commands masked under the host's policy. | `inventory:history` (hidden names: `inventory:secrets` and `--mcp-allow-secret-values`) |
| `get_auth_events_summary` | Events per day and kind, the addresses and names with the most failed logins, who was logged in, each user's last login (at most 100), and coverage. Names as above. | as above |
| `search_auth_events` | Login events over every host of a project, also by `host_ids` and SSH key `fingerprint`; paginated, cut and hidden as above. | as above |
| `get_host_autostart` | What of a host's [autostart inventory](host-inventory.md#autostart) is not an entry: findings, how many entries of each kind, what could not be read. | `inventory:read` |
| `list_host_autostart` | What starts by itself on a host, and its sudo rules, filter by `kinds`, `scope`, `user`, `flag`, `flagged` and `query`; paginated, 50 a page, at most 200. Texts cut at 1 KiB, commands masked; while they are, `query` does not look into them (`commands_searched`). | `inventory:read` (commands: `inventory:secrets` and `--mcp-allow-secret-values`) |
| `get_host_containers` | What of a host's [container inventory](host-inventory.md#containers) is not a container or image: whether each runtime could be asked, or why not, findings, numbers by state, what could not be read. | `inventory:read` |
| `list_host_containers` | The containers on a host, filter by `runtime`, `state`, `flag`, `flagged` and `query`; paginated, 50 a page, at most 200. Commands masked; while they are, `query` does not look into them (`commands_searched`). | `inventory:read` (commands: `inventory:secrets` and `--mcp-allow-secret-values`) |
| `list_host_container_images` | The images on a host with tags, size and how many containers use them, filter by `runtime`, `use` and `query`; paginated the same way. | `inventory:read` |
| `compare_hosts` | [2 to 10 hosts side by side](host-inventory.md#comparing-hosts), one `section` at a time, filter by `status` and `query`; paginated, 50 rows a page, at most 200 or about 128 KiB. Values are cut at 256 bytes (`value_truncated`) and 5 a cell (`values_omitted`); a row with a masked value is not compared. | `inventory:read` (facts, tags: `hosts:read` too; packages, services, listeners: `rpc:invoke` too; values: as above) |
| `list_plugins` | Plugins installed on a host: version, enabled, granted capabilities, declared scope, and the key that signed each with its `publisher_status` (`system`, `trusted`, `marketplace` or `unknown`, see [plugin security](plugins/SECURITY.md#server-publisher-trust)); paginated, 50 a page, at most 200. The host must be online. | `plugins:read` |
| `plugin_updates` | Plugins a project's hosts run as they last reported them: per plugin and signing key, the versions installed and on how many hosts, the newest version the marketplace lists signed by the same key, `hosts_behind` and how many of those are online; paginated by plugin id, 50 a page, at most 200. | `plugins:read` |
| `list_alerts` | A project's [alerts](alerts.md), the last seen first, filter by `state`, `severity`, `kind`, `host_id`, `rule_id`, `seen_from_ms` and `seen_before_ms`; paginated, 50 a page, at most 200. | `hosts:read`; alerts on SSH keys also `inventory:read`, on logins `inventory:history` |
| `get_alert` | One alert by id. | as above |
| `list_alert_rules` | A project's alert rules: kind, parameters, hosts, on or off, when each last opened an alert; paginated, 50 a page, at most 200. | as above |
| `refresh_host_environment` | Collects the environment now; answers with the same summary as `get_host_environment_summary`. Rate limited. **Only with `--mcp-allow-actions`.** | `inventory:refresh` |
| `refresh_command_history` | Collects the command history now; answers with the number of entries recorded and `warnings`, what it could not read. Rate limited. **Only with `--mcp-allow-actions`.** | `inventory:refresh` |
| `refresh_host_ssh_audit` | Collects the SSH audit now; answers with the number of accounts, keys and findings by severity, and `warnings`. Rate limited. **Only with `--mcp-allow-actions`.** | `inventory:refresh` |
| `refresh_auth_events` | Reads what is new in the host's login logs now; answers with the number of new events, `coverage` and `warnings`. Rate limited. **Only with `--mcp-allow-actions`.** | `inventory:refresh` |
| `refresh_host_containers` | Collects containers and images now; answers with their numbers, findings by severity, and `warnings`. Rate limited. **Only with `--mcp-allow-actions`.** | `inventory:refresh` |
| `refresh_host_autostart` | Collects autostart now; answers with the number of entries and findings by severity, and `warnings`. Rate limited. **Only with `--mcp-allow-actions`.** | `inventory:refresh` |
| `read_host_lists` | Reads the packages, services or listening ports of up to 10 hosts now, for `compare_hosts`; answers with the outcome of each host. Rate limited. **Only with `--mcp-allow-actions`.** | `rpc:invoke` |

The alert tools only read: acknowledging and changing rules is for
people, in the web UI or over the REST API.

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

All tools but `exec` and the refreshes are read-only
(`readOnlyHint`); `exec` carries `destructiveHint`, and the refreshes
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
| `--mcp-allow-actions` / `PLATYPUS_MCP_ALLOW_ACTIONS` | `false` | Offers `refresh_host_environment`, `refresh_command_history`, `refresh_host_ssh_audit`, `refresh_auth_events`, `refresh_host_autostart` and `refresh_host_containers`. |
| `--mcp-allow-secret-values` / `PLATYPUS_MCP_ALLOW_SECRET_VALUES` | `false` | Lets environment variable values, commands in the SSH audit, in autostart entries and of containers, and login names that may be passwords, through to tokens holding `inventory:secrets` (see [above](#environment-values-and-secrets)). |

Without `--mcp-allow-exec` the `exec` tool does not exist on the server,
whatever the token holds. With it, `exec` is still limited to projects
where the token's owner has a role with `hosts:exec` (operator or
admin), and to the token's scopes. `--mcp-allow-actions` works the same
way for the refresh tools and `inventory:refresh`: each collects
from one host, and draws on the same per-user rate limit as the REST
refresh routes.

The transport is Streamable HTTP without sessions, so any replica of a
[cluster](design/multi-replica.md) can answer any call; a call on a host
connected to another replica is forwarded like a REST call.

## Creating a token

Agents authenticate with a personal access token (`pat_…`):

1. In the web UI, open **Account → Tokens** and issue a token.
2. Give it only the scopes the agent needs: `projects:read`,
   `hosts:read` and `files:read` for the read-only tools, plus
   `hosts:exec` for `exec`; `inventory:read` for the environment
   and SSH tools, `inventory:history` for the command history,
   `inventory:refresh` for the refreshes and `inventory:secrets` for
   values (with `--mcp-allow-secret-values`). In each project, a token may do what its
   scopes name *and* its owner's role in that project allows: a token
   with `hosts:exec` whose owner is operator in one project and viewer
   in another can `exec` in the first only. The same scopes bind the
   token on the REST API.
3. Copy the token; it is shown once.

Or with the API, from a signed-in session:

```sh
curl -sk https://platypus.example.com:9443/api/v1/account/pat \
  -H "Authorization: Bearer $SESSION" -H 'Content-Type: application/json' \
  -d '{"name":"claude","scopes":["projects:read","hosts:read","files:read"],"ttl_seconds":2592000}'
```

Revoke it under **Account → Tokens** when the agent no longer needs it.

## Client configuration

### Claude Code

```sh
claude mcp add --transport http platypus https://platypus.example.com:9443/api/v1/mcp \
  --header "Authorization: Bearer pat_…"
```

### Other clients

Any client that supports remote (Streamable HTTP) servers with a custom
header works. The usual JSON configuration (Cursor's `mcp.json`, VS Code,
Claude Desktop's custom connectors, …) looks like:

```json
{
  "mcpServers": {
    "platypus": {
      "type": "http",
      "url": "https://platypus.example.com:9443/api/v1/mcp",
      "headers": { "Authorization": "Bearer pat_…" }
    }
  }
}
```

A client that only speaks stdio can go through a bridge such as
[`mcp-remote`](https://www.npmjs.com/package/mcp-remote):
`npx mcp-remote https://platypus.example.com:9443/api/v1/mcp --header "Authorization: Bearer pat_…"`.

With the self-signed certificate of a first install, the client has to
trust it (for Node-based clients, `NODE_EXTRA_CA_CERTS=<server cert>`), or
put the server behind a proxy with a trusted certificate.

## Activity log

Every tool call is one row in the activity log, refused ones included,
under the token's owner
with actor type `api_token` and the token id, with `origin: mcp` and the
client's name and version in its details (e.g. `claude-code/2.1.0`).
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
