# AI agents (MCP)

The server speaks the [Model Context Protocol](https://modelcontextprotocol.io)
at `/api/v1/mcp`, so an AI agent (Claude Code, Claude Desktop, Cursor or
any other MCP client) can look at your fleet: list projects and hosts,
list a host's processes, browse and read files, and, if you allow it, run
commands.

The agent acts as the user who owns the token it presents. It can do
exactly what that user can do in the web UI, no more: the same project
roles apply, and every call is recorded in the activity log.

## Tools

| Tool | What it does | Permission |
|------|--------------|------------|
| `list_projects` | Projects you can access. | signed in |
| `list_hosts` | Hosts of one project or all of yours, with their tags; filter by online state, text or tags (`tags`: `key` or `key=value`, all must match, see [hosts](hosts.md#filtering-the-host-list-by-tag)); paginated. | `hosts:read` |
| `get_host` | One host: OS, platform, architecture, agent version, online, last seen. | `hosts:read` |
| `list_processes` | Processes on a host, busiest first (at most 500). | `hosts:read` |
| `fs_list` | A directory on a host, paginated (at most 1000 entries a page). | `files:read` |
| `fs_read` | Part of a file: at most 64 KiB a call from an offset. Text in `content`, binary data base64 in `content_base64`; `truncated` and `next_offset` say whether it continues. | `files:read` |
| `exec` | Runs a command (no shell) and returns the exit code and output, each stream cut at 64 KiB. Timeout 30 s by default, 5 min at most. **Only with `--mcp-allow-exec`.** | `hosts:exec` |

Hosts are named by host id or by hostname. A hostname must be unique
among the hosts you can see; when it is not, the tool answers with the
matching host ids, and the agent can retry with one of them or with a
`project`. Every result is structured JSON with a one-line summary.

All tools but `exec` are read-only (`readOnlyHint`); `exec` carries
`destructiveHint`, so clients that ask before destructive actions will
ask.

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

Without `--mcp-allow-exec` the `exec` tool does not exist on the server,
whatever the token holds. With it, `exec` is still limited to projects
where the token's owner has a role with `hosts:exec` (operator or
admin), and to the token's scopes.

The transport is Streamable HTTP without sessions, so any replica of a
[cluster](design/multi-replica.md) can answer any call; a call on a host
connected to another replica is forwarded like a REST call.

## Creating a token

Agents authenticate with a personal access token (`pat_…`):

1. In the web UI, open **Account → Tokens** and issue a token.
2. Give it only the scopes the agent needs: `projects:read`,
   `hosts:read` and `files:read` for the read-only tools, plus
   `hosts:exec` for `exec`. In each project, a token may do what its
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
add `project.list`, `host.list`, `host.get` and `process.list`, which
the web UI's polling does not record.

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
- Output is bounded (64 KiB per file read and per command stream, paged
  lists), so a large file or a chatty command cannot flood the model's
  context; the result says when it was cut.
