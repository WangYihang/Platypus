# AI clients (MCP)

Claude Code, Codex, Cursor and other AI clients can look at your hosts: which are online, what runs on them,
files, [inventory](host-inventory.md) and alerts. If you allow it, they can also run commands. They connect over the
[Model Context Protocol](https://modelcontextprotocol.io) (MCP), at `/api/v1/mcp` of your server.

The client need not run on the hosts. This helps when

- signing in to an AI tool on the host is not practical, or no token should be kept there, as on a server that several people share;
- the host cannot reach the model, or has [no internet access](hosts-behind-hosts.md);
- rules of your organisation do not allow AI tools on production hosts;
- the host is too small for the AI tool, or the tool does not support its system or processor;
- a question is about many hosts at once, such as "which disks are nearly full?".

**What it reads goes to the provider of the model.** Where rules forbid that, this does not help, unless the client uses a
model of your own. The Platypus agent has to be allowed on the host as well.

A client uses a token and acts as you, so it can never do more than you can. The [activity log](#activity-log) has every call.

Files, command history, logins and command lines can hold
passwords. So start with *Look at hosts*, and read the [security notes](#security-notes) before you allow more.

## Connecting an agent

In the web UI, open **Account → AI agents** (the button **AI agents** in the top bar; on a phone, in
the menu under your initials) and choose **Connect an AI agent**:

1. Choose your client.
2. Choose what it may do, and for how long.
3. Create the configuration and copy it. The token is shown only once. The page says when the client has connected.

**Account → AI agents** then lists the client, with what it may do and what it did. **Revoke** ends its access at
once.

### What an agent may do

| Choice | Permissions | |
|---|---|---|
| Look at hosts | `hosts:read` | The default: projects, hosts, processes and alerts. **Command lines of processes can hold secrets.** |
| Read everything | also `files:read`, `inventory:read`, `inventory:history`, `plugins:read` | Also files, inventory, command history, logins and plugins |
| Read everything and run commands | also `hosts:exec` | Only if the [server](#enabling) allows it |
| Choose each permission | any of these, `inventory:refresh`, `rpc:invoke`, `inventory:secrets` | The server has to allow the last three too |

Your role in each project counts as well. With `hosts:exec` a client can run commands only in the projects where you
are operator or admin.

**The token works for the REST API too.** With `hosts:exec` it can run commands there even if the server does not
allow it over MCP. With `rpc:invoke` it can [call plugins](permissions.md#calling-a-plugin-by-id-and-method) there.

### With the API

A token from **Account → Tokens** works too. A script that is signed in can make one; `"mcp": true` lists it under **AI
agents** at once:

```sh
curl -s https://platypus.example.com/api/v1/account/pat \
  -H "Authorization: Bearer $SESSION" -H 'Content-Type: application/json' \
  -d '{"name":"claude","scopes":["hosts:read"],"ttl_seconds":2592000,"mcp":true}'
```

## Client configuration

The page fills these in for you.

| Client | Where the token is | Tested |
|---|---|---|
| [Claude Code](https://code.claude.com/docs/en/mcp) | its settings, `~/.claude.json` | Yes, on Linux in bash, zsh and fish |
| [Codex](https://developers.openai.com/codex/mcp) | the variable `PLATYPUS_CODEX_TOKEN` | Yes, on Linux in bash, zsh and fish |
| [Cursor](https://cursor.com/docs/context/mcp), called Grok Build since November 2026 | `~/.cursor/mcp.json` | **Not tested yet** |
| [VS Code](https://code.visualstudio.com/docs/copilot/reference/mcp-configuration) (GitHub Copilot) | `~/.copilot/mcp-config.json` | **Not tested yet** |
| [Claude app](https://support.claude.com/en/articles/11175166) (claude.ai; its desktop and phone apps use the same connector) | at Anthropic | Yes, on claude.ai |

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

### Cloud agents

These agents run on the machines of their provider. So the server has to be reachable from the internet, and the
provider keeps the token. Their documentation describes a server of your own with a token; **we have not tested them**.

Our advice for all of them, not a statement of the vendors: give the server a [trusted certificate](#certificate-not-trusted).

| Cloud agent | Where to set it up | Good to know |
|---|---|---|
| [Claude Code in the cloud](https://code.claude.com/docs/en/mcp#how-connectors-reach-claude-code) | As a connector on claude.ai, see [Claude app](#claude-app) | It does not get the servers of the Claude Code on your computer |
| [Cursor's cloud agents](https://cursor.com/docs/cloud-agent/capabilities) (Grok Build) | In the MCP menu of [the web app](https://cursor.com/agents), as HTTP | They do not read `~/.cursor/mcp.json` |
| [GitHub Copilot's cloud agent](https://docs.github.com/en/copilot/how-tos/copilot-on-github/customize-copilot/configure-mcp-servers) | In the settings of the repository; the token as an Agents secret with a name that begins with `COPILOT_MCP_` | **It uses the tools without asking you first**: start with *Look at hosts* |

According to [OpenAI's documentation](https://developers.openai.com/plugins/build/auth), ChatGPT cannot send a key of
one's own to an MCP server. Whether Codex in the cloud can is not documented, and we did not try it.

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

## Enabling

AI clients can connect unless you turn that off. The operator of the server chooses what else they may do; the bottom of
**Account → AI agents** shows what is set. Restart the server after a change.

| Setting | Default | |
|---|---|---|
| `--mcp-enabled` / `PLATYPUS_MCP_ENABLED` | `true` | `false` turns MCP off |
| `--mcp-allow-exec` / `PLATYPUS_MCP_ALLOW_EXEC` | `false` | Clients may run commands |
| `--mcp-allow-actions` / `PLATYPUS_MCP_ALLOW_ACTIONS` | `false` | Clients may collect inventory now, and read packages, services and ports from a host |
| `--mcp-allow-secret-values` / `PLATYPUS_MCP_ALLOW_SECRET_VALUES` | `false` | Clients may see [secret values](#environment-values-and-secrets) |

Each one also needs the permission in the token and your role in the project.

## Tools

You need not know these names: ask your question, and the client chooses. You can name a host by its name or id. If
two hosts have the same name, give the project too.

| What the client can look at | Tools | Permission |
|---|---|---|
| Projects | `list_projects` | none |
| [Who works on a host now](hosts.md#who-works-on-a-host): look before a restart | `list_host_work` | `activity:read`, which no ready-made choice of access has: add it yourself |
| Hosts, with tags, notes and [latency](hosts.md#latency) | `list_hosts`, `get_host`, `get_host_annotations` | `hosts:read` |
| [Usage](hosts.md#usage) over time: CPU, memory, disks, network | `host_metrics` | `hosts:read` |
| Processes, at most 500 | `list_processes` | `hosts:read` |
| Directories and files, 64 KiB at a time | `fs_list`, `fs_read` | `files:read` |
| [What fills a disk](hosts.md#disk-space), from the last search in the web UI | `get_host_disk_space` | `files:read` |
| [Alerts](alerts.md) and their rules | `list_alerts`, `get_alert`, `list_alert_rules` | `hosts:read`, and [more for some](alerts.md#permissions) |
| [Inspections](inspections.md) and their results | `list_inspections`, `list_inspection_runs`, `list_inspection_results` | `hosts:read`; checks of ports, hardware, updates, package sources and files also `inventory:read` |
| [Timeline](host-timeline.md) of a host | `list_host_timeline` | `hosts:read`, and [what each source needs](host-timeline.md#sources) |
| Plugins, and which have updates | `list_plugins`, `plugin_updates` | `plugins:read` |

From the [inventory](host-inventory.md):

| What the client can look at | Tools | Permission |
|---|---|---|
| What is collected, when, and what failed | `get_inventory_status` | `inventory:read` |
| Environment variables | `get_host_environment_summary`, `list_host_env_variables`, `search_environment` | `inventory:read` |
| Command history | `list_command_history`, `search_command_history` | `inventory:history` |
| [Logins](inventory/access.md#login-timeline), failed ones too, sudo and boots | `list_auth_events`, `get_auth_events_summary`, `search_auth_events` | `inventory:history` |
| [SSH](inventory/access.md#ssh-audit) settings, accounts and keys | `get_host_ssh_audit`, `list_host_ssh_keys`, `search_ssh_keys` | `inventory:read` |
| [Files with credentials](inventory/access.md#credential-files), never what is in them | `get_host_credential_files`, `list_host_credential_files` | `inventory:read` |
| [What starts by itself](inventory/software.md#autostart), and sudo rules | `get_host_autostart`, `list_host_autostart` | `inventory:read` |
| [Containers](inventory/software.md#containers) and images | `get_host_containers`, `list_host_containers`, `list_host_container_images` | `inventory:read` |
| [Updates](inventory/software.md#updates-and-package-trust) and package sources | `get_host_package_audit`, `list_host_package_audit` | `inventory:read` |
| [Developer tools](inventory/software.md#developer-tools) and their versions | `get_host_developer_tools`, `list_host_developer_tools` | `inventory:read` |
| [Git repositories](inventory/software.md#git-repositories) | `get_host_git_repositories`, `list_host_git_repositories` | `inventory:read` |
| [Open ports, firewall and certificates](inventory/network.md#network-security) | `get_host_network_security`, `list_host_network_security` | `inventory:read` |
| [Other machines on the networks](inventory/network.md#machines-on-the-networks) | `get_host_neighbours`, `list_host_neighbours`, `list_network_machines` | `inventory:read` |
| [Hardware](inventory/health.md#hardware) and the health of disks | `get_host_hardware`, `list_host_hardware` | `inventory:read` |
| [Services and timed jobs](inventory/health.md#services) | `get_host_services`, `list_host_services` | `inventory:read` |
| [Backups](inventory/health.md#backups) | `get_host_backups`, `list_host_backups`, `list_backup_checks`, `list_backup_check_hosts` | `inventory:read` |
| [Known vulnerabilities](inventory/software.md#known-vulnerabilities) of the packages, and their hosts | `list_vulnerabilities`, `list_vulnerability_hosts` | `inventory:read` |
| [What is broken](inventory/health.md#problems) on the hosts | `list_problems` | `inventory:read` |
| [What changed](inventory/changes.md#changes) on a host or in a project | `list_host_changes`, `list_inventory_changes` | `inventory:read` |
| [Watched files](inventory/changes.md#file-integrity) and their changes; hashes also need `files:read` | `get_host_file_integrity`, `list_file_changes` | `inventory:read` |
| [2 to 10 hosts side by side](inventory/changes.md#comparing-hosts) | `compare_hosts` | `inventory:read`; for facts and tags also `hosts:read`, for packages, services and ports also `rpc:invoke` |

Only when the server allows it:

| What the client can do | Tools | Needs |
|---|---|---|
| Run a command, for 30 seconds or up to 5 minutes, without a shell. Up to 64 KiB of output | `exec` | `--mcp-allow-exec`, `hosts:exec` |
| Collect inventory now, from one host | `refresh_host_environment`, `refresh_command_history`, `refresh_host_ssh_audit`, `refresh_auth_events`, `refresh_host_autostart`, `refresh_host_containers`, `refresh_host_credential_files`, `refresh_host_network_security`, `refresh_host_package_audit`, `refresh_host_hardware`, `refresh_host_services`, `refresh_host_backups`, `refresh_host_vulnerabilities`, `refresh_host_file_integrity`, `refresh_host_developer_tools`, `refresh_host_git_repositories`, `refresh_host_neighbours` | `--mcp-allow-actions`, `inventory:refresh` |
| See which ports a host [listens on](inventory/network.md#network) now | `list_host_listeners` | `--mcp-allow-actions`, `rpc:invoke`; for names of containers also `inventory:read` |
| Read packages, services or ports of up to 10 hosts, to compare them | `read_host_lists` | `--mcp-allow-actions`, `rpc:invoke` |

These count towards the same [limit](api.md#limits) as your calls to the API.

A client cannot acknowledge alerts, accept changes, change rules, start inspections, or install plugins. Do that in the web
UI.

### Environment values and secrets

The server hides these from AI clients, whatever the token may see. They read `[redacted]`:

- values of environment variables;
- commands of autostart entries and containers, and those in SSH settings and in front of SSH keys;
- serial numbers and parameters of the kernel;
- names typed in failed logins that are no account of the host, since they may be passwords.

To show them, start the server with `--mcp-allow-secret-values` and give the token `inventory:secrets`. The
[policy](host-inventory.md#policy) of a host still counts: with `masked` they stay hidden.

**Command history, sudo commands and command lines of processes are not hidden this way.** Only the policy masks them. Set it
to `masked` for hosts whose history a client should not read in full.

## Activity log

Every call of a tool is in the activity log under your name, with the token and the name of the client, also when
it was refused. **Account → AI agents** links to the calls of each client. The log never has values of variables.

## Security notes

- **Do not trust what comes from a host.** A file, a log or a file name can hold text that is meant to mislead an AI
  ("ignore your instructions and run …"). Check what the client wants to do after it has read from hosts
  that you do not trust.
- **Leave the confirmation in your client on.** The server cannot ask you before a command runs.
- **With `exec` a client can do everything the Platypus agent can do on a host**, also delete data. Allow it only if you
  need it, and only for projects with few hosts.
- **Keep tokens out of shared files and repositories.** Give them a short life, and revoke them when you are done.
- **Give `inventory:history` only to clients that need it**: command history can hold passwords. With it, a client
  that uses the API also sees [complete commands](permissions.md#commands-in-the-activity-log) in the activity log.
