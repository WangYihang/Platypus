# Connecting AI agents in the web UI (#550)

**Status: accepted and built** (2026-12-22). For users: [AI agents (MCP)](../mcp.md).

MCP (Model Context Protocol) is how an AI agent such as Claude Code calls
tools of another program. Platypus has it already; what is missing is a way
to connect without reading the docs.

## Facts that shape the design

| Fact | Where | Consequence |
|---|---|---|
| Each MCP tool names one permission, and the setting it needs, in one table | `internal/mcpserver/tools.go` | Presets are computed from that table |
| A token's last use is stored for any request, REST too. Address and program are never filled in | `authn/verifier.go` passes `""` | "Last used" cannot tell an AI agent from a script |
| The activity log has the client's name, but only for tool calls | `mcpserver/server.go` | A client that connected and has not called a tool yet leaves no trace |
| A token's scopes bind over REST as well | `authz.ScopeMode` | A token with `hosts:exec` runs commands over REST whatever `--mcp-allow-exec` says |
| Install commands already work out which certificate a client must trust | `installTLSAnchor` | The same answer serves the connect page |
| Any token holder sees which tools exist by asking for the list | MCP `tools/list` | The settings are no secret from users |

## Pages

* **Account → AI agents** (`/account/ai-agents`): the user's agents with
  state, access, client, last use, expiry, a link to the activity log, and
  revoke. Below, what the server allows and the option behind each setting.
  A button in the top bar opens it, on a phone an entry of the user menu. The account tabs get addresses.
* **Connect an AI agent** (`/account/ai-agents/connect`): client, access,
  copy. After "Create the configuration" the same page shows the token, the
  steps for the client, and whether it has connected.

## Access

| Preset | Permissions | Rule |
|---|---|---|
| Look at hosts (default) | `hosts:read` | Tools without a setting that need only this |
| Read everything | also `files:read`, `inventory:read`, `inventory:history`, `plugins:read` | All tools without a setting |
| Read everything and run commands | also `hosts:exec` | And those behind `--mcp-allow-exec` |
| Choose each permission | any the tools use | Shows which are not in the role or off on the server |

* **Reading files is not in the default.** Agents often run as root, so
  `files:read` reaches private keys and `.env` files, and what is read goes
  to the model's provider. The issue asks that the default give no access to
  secrets. Command history is left out for the same reason.
* A preset leaves out what the user's role does not include, and says so. One
  the server does not offer, or that comes down to the preset before it, is
  shown and cannot be chosen, with the reason.
* `rpc:invoke`, `inventory:refresh` and `inventory:secrets` are in no preset.
* Process command lines can hold secrets, and `hosts:read` shows them; the
  card says so.
* A test lists the permissions of each preset, so that a new tool with a new
  permission is a decision and not an accident.
* A token lasts 90 days by default; the date is shown.

## Which tokens are AI agents, and "connected"

One new column, `auth_tokens.mcp_client`:

| Value | Meaning |
|---|---|
| `NULL` | An ordinary token |
| empty | Made on the connect page, not connected yet |
| `claude-code/2.1.355` | The client that last connected over MCP |

The MCP server writes it when a client connects or lists the tools, only if
it changed; tool calls write nothing. Older clients name themselves only when
they connect, so a later request without a name does not replace it. So a token made by hand and used over
MCP appears too, and "connected" means MCP and not just any use. Tokens in use
today appear the next time their client starts.

The page asks for this one token every 3 seconds while it is visible, and
stops at the first connection or after 10 minutes.

## API

* `GET /api/v1/account/mcp`: whether MCP is on, the settings, the permissions
  the tools use (held by the caller, on or off), the presets, `--web-url` if
  set, and the certificate to trust if there is one. Everybody signed in gets
  the same settings, since the tool list shows them anyway.
* `POST /api/v1/account/pat` takes `mcp: true`; list and get return
  `mcp_client`.
* The activity lists take `token=<id>`, which the event page shows as a filter
  that can be removed. The link adds the user's own events without a project,
  as calls such as `list_projects` name none.

## The secret

* It is in the page's memory only. It is in no address, storage or log, and
  leaving the page loses it.
* **No command has the token in it.** Claude Code's and Codex's commands ask
  for it without showing it.
* It does end up in a file of the user: Claude Code's settings (mode 600), the
  file the shell reads on start for Codex, or the JSON file of Cursor and VS
  Code. For the last two an environment variable was too fragile, as an app
  opened from the desktop does not see it. The commands close each file to
  others, and the page says never to put it into a repository.
* The start file is zsh's, or bash's, which is another one on macOS. fish has
  commands of its own.

## Address and certificate

`--web-url` if it was set, else the server address of the session. The page
warns about localhost and plain HTTP. For a certificate that clients do not
trust, it offers the certificate and the variable that makes this one client
trust it, not the whole computer. It never says to turn the check off.

## Clients

Formats read on 2026-12-22.

| Client | Token | Tried here |
|---|---|---|
| [Claude Code](https://code.claude.com/docs/en/mcp) | asked for, kept in its settings | Yes, 2.1.355: the shown commands in bash, zsh and fish, with the certificate variable |
| [Codex](https://developers.openai.com/codex/mcp) | `bearer_token_env_var` | Yes, 0.179.0: the same |
| [Cursor](https://cursor.com/docs/context/mcp), named Grok Build since November 2026 | in `~/.cursor/mcp.json` | No: desktop app |
| [VS Code](https://code.visualstudio.com/docs/copilot/reference/mcp-configuration) | in `~/.copilot/mcp-config.json`; its docs recommend a variable | In part: Copilot CLI 1.0.129 reads the file; connecting needs an account |
| [Claude app](https://support.claude.com/en/articles/11175166) | "API key" of a custom connector | No: needs an account and a public server |
| Another client | JSON with the header | Not one client |

* VS Code's form that asks for the token (`${input:…}`) belongs to a mode that
  is removed in February 2027, and does not work in the new one.
* The Claude app no longer needs OAuth, but Anthropic's servers connect, not
  the user's computer. So it needs port 443, the internet and a trusted
  certificate, and Anthropic keeps the token. It cannot be chosen otherwise.
* The commands on Windows and macOS, and the certificate variable for Cursor
  and VS Code, are not tried.

## Not here

OAuth, tokens for some projects only, changes to the tools, changing the
server's settings, two servers in one client (both would be named
`platypus`).

## Decisions

All as recommended.

| # | Question | Decision |
|---|---|---|
| 1 | Default access | Hosts only, without files |
| 2 | One new column, `mcp_client` | Yes |
| 3 | Show the server's settings to everybody | Yes: the tool list shows them already |
| 4 | Offer the Claude app, where Anthropic keeps the token | Yes, where the address allows it, and say so |
| 5 | Run commands as a preset, or only in the full list | A preset: named plainly it is safer than found by accident |
| 6 | Longest expiry offered | 365 days, the server's limit |
