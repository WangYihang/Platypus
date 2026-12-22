# What is new since 2.0.0-rc.1

What the main branch has and the release v2.0.0-rc.1 does not. It is not
released yet. This page is the overview; every change, with its routes and
settings, is in the [changelog](../CHANGELOG.md).

## Before you upgrade

These change something you may rely on. [Upgrading](upgrading.md) has the
steps for each deployment.

- **Upgrade the agents soon after the server.** Agents enrolled with rc.1
  have certificates of 30 days that they cannot renew. Newer agents get 90
  days and renew them by themselves. See
  [agents enrolled by rc.1](agent-link.md#agents-enrolled-by-v200-rc1).
- **Viewers no longer read files.** Listing, previewing and downloading files
  now needs the role operator. See
  [reading files](permissions.md#reading-files).
- **Behind a reverse proxy, name it.** The server trusts no proxy unless
  `--trusted-proxy` lists it, and otherwise takes the proxy's address for the
  client's. The Helm chart does it when an Ingress is enabled. See
  [configuration](configuration.md).
- **One agent per data directory.** A second one exits. To move a host to
  another server, stop its agent before you run the install command. See
  [one agent per data directory](agent-link.md#one-agent-per-data-directory).
- **Scripts:** every list has pages, of 50 rows by default, and every error is
  JSON with a stable `code`. See [Using the REST API](api.md).
- **Plugins:** an upgrade that asks for more permissions waits for your
  approval. A new server refuses plugins of unknown publishers; one that you
  upgrade keeps accepting them until you turn that off. See
  [trusting a publisher](plugins/USERS.md#trusting-a-publisher).
- **Your own TLS certificate:** rc.1 replaced a `cert.pem` in the data
  directory that did not also name `localhost`. Check that the server uses
  yours.

## Watch the hosts

- [Usage](hosts.md#usage): CPU, memory, load, disks and network traffic of
  every host, once a minute, as charts of an hour up to 30 days.
- [Alerts](alerts.md) for a new SSH key, a login after many failed ones, a new
  serious finding and, off at first, many failed logins, a host that is
  offline and a disk, memory or CPU at its limit. [Channels](alerts.md#channels) send them to
  Slack, Feishu / Lark or a webhook.
- The [overview](hosts.md#the-project-overview) of a project starts with what
  needs attention. The [map](hosts.md#the-host-map) shows where the hosts are,
  and the list the [latency](hosts.md#latency) of each.

## Know what is on them

- [Network](host-inventory.md#network): the process, user, service and
  container behind each open port of a Linux host.
- [SSH](host-inventory.md#ssh-audit): keys, settings and what is wrong with
  them. [Logins](host-inventory.md#login-timeline): who logged in, who failed
  and who used sudo.
- [Autostart](host-inventory.md#autostart): what starts by itself.
  [Containers](host-inventory.md#containers): what runs in Docker, Podman and
  containerd, and what weakens the isolation.
- [Compare](host-inventory.md#comparing-hosts) up to 10 hosts, differences
  first. [Search](host-inventory.md#fleet-search-and-export) variables,
  commands, SSH keys and logins on all of them.
- A [report](host-report.md) puts what is known about a host in one file, to
  print or hand over.

## Work on many at once

- [Notes and tags](hosts.md#notes-and-tags), and a host list that searches,
  filters and sorts on the server.
- [Bulk actions](hosts.md#bulk-actions): run a command, upgrade the agents,
  install a plugin or set a tag on up to 500 hosts. A
  [bulk task](hosts.md#bulk-tasks) has a page with the outcome of each host,
  goes on when you close it, and retries what failed.

## Terminal and files

- [`sz` and `rz`](terminal.md#sending-files-with-rz-and-sz) in the web
  terminal send files to the browser and back.
- The terminal works on Windows hosts and on hosts without bash, and you can
  [choose the shell](terminal.md#choosing-the-shell).
- Transfers show their speed and the time left, the file browser the real
  permissions and links.

## AI agents

- [Connect an AI agent](mcp.md#connecting-an-agent) from your account page:
  choose the client (Claude Code, Codex, Cursor and others) and what it may do,
  and copy the configuration. The [MCP server](mcp.md) itself was in rc.1; it
  can now read the inventory too.

## Run the server

- [Hardening](hardening.md): what to do before the server faces an untrusted
  network.
- [Give someone one project](permissions.md#give-someone-one-project), with a
  role in it, from one dialog.
