<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/brand/wordmark-on-dark.svg">
    <img src="docs/brand/wordmark.svg" height="48" alt="Platypus">
  </picture>
</h1>

Every host within reach.

[![GitHub stars](https://img.shields.io/github/stars/WangYihang/Platypus.svg)](https://github.com/WangYihang/Platypus/stargazers)
[![GitHub license](https://img.shields.io/github/license/WangYihang/Platypus.svg)](./LICENSE)
[![GitHub Release Downloads](https://img.shields.io/github/downloads/wangyihang/platypus/total)](https://github.com/WangYihang/Platypus/releases)
[![Sponsors](https://opencollective.com/platypus/tiers/badge.svg)](https://opencollective.com/platypus)

**Open-source host management.** Platypus is a server and an agent for each host.
Once they are installed, you can open terminals, transfer files, look up host
information and receive alerts in the browser.

[Website](https://platypus.overflow.host/) ·
[Docs](https://platypus.overflow.host/docs/install/) ·
[Download](https://platypus.overflow.host/download/) ·
[Changelog](./CHANGELOG.md)

<p align="center">
  <img src="docs/screenshots/website-hero.webp" width="634" alt="A globe with hosts on it. One of them, web-01 in Frankfurt, is picked, and its terminal is open below with the output of a few commands">
</p>

| [Overview](./docs/hosts.md#the-project-overview) | [Map](./docs/hosts.md#the-host-map) |
|:---:|:---:|
| <img src="docs/screenshots/project-overview.webp" width="480" alt="The overview of a project: security findings, a host waiting for approval and offline hosts first, then the fleet's figures and recent activity"> | <img src="docs/screenshots/hosts-globe.webp" width="480" alt="A globe with groups of hosts, and a list of the places beside it"> |
| **[Terminal](./docs/terminal.md)** | **[SSH audit](./docs/inventory/access.md#ssh-audit)** |
| <img src="docs/screenshots/host-terminal.webp" width="480" alt="A terminal on a host with a few commands, open below the list of ports the host listens on"> | <img src="docs/screenshots/host-ssh.webp" width="480" alt="The SSH audit of a host: two findings above the effective settings of sshd"> |
| **[Resource usage](./docs/hosts.md#usage)** | **[Tasks](./docs/hosts.md#tasks)** |
| <img src="docs/screenshots/host-usage.webp" width="480" alt="The usage of a host over 24 hours: CPU, memory, load and what it waited for"> | <img src="docs/screenshots/bulk-task.webp" width="480" alt="A task: one command on seven hosts, with the outcome and exit code of each"> |

The hosts, users and findings in the pictures are examples.

## What it does

- [Terminals](./docs/terminal.md) in the browser, with recordings, and [file transfers](./docs/transfers.md)
- An [overview](./docs/hosts.md#the-project-overview) of the hosts, with a [map](./docs/hosts.md#the-host-map), a topology and a [big screen](./docs/big-screen.md) for a wall
- [Host information](./docs/host-inventory.md): services, open ports, hardware, environment variables, command history, logins, and [containers](./docs/inventory/software.md#containers) with their logs, start and stop
- A [timeline](./docs/host-timeline.md) of what happened on a host, and a [report](./docs/host-report.md) of what is stored about it
- Security checks: [SSH settings and keys](./docs/inventory/access.md), [ports that other hosts can reach](./docs/inventory/network.md#network-security), [changes and watched files](./docs/inventory/changes.md), [packages with known vulnerabilities](./docs/inventory/software.md#known-vulnerabilities)
- [Inspections](./docs/inspections.md): a set of checks for many hosts, with the results of each run kept
- [Alerts](./docs/alerts.md) by Slack, Telegram, email, phone push or webhook
- [Bulk actions](./docs/hosts.md#bulk-actions) on many hosts: commands, [saved scripts](./docs/scripts.md) by hand or on a schedule, [updates](./docs/inventory/software.md#installing-updates), agent upgrades and plugins
- [Tasks](./docs/hosts.md#tasks): what takes long, such as a scan, a report or a command on many hosts, goes on when you close the page
- [Your own SSH tools](./docs/ssh-tools.md): `ssh`, `scp`, `rsync` and VS Code, without an SSH server on the host
- [Port forwarding](./docs/port-forwarding.md) to a service in a host's network, or to [all of that network as with a VPN](./docs/port-forwarding.md#a-whole-network-as-with-a-vpn), and [hosts that reach the server only through another host](./docs/hosts-behind-hosts.md)
- The [remote desktop](./docs/remote-desktop.md) of a host in the browser, over RDP or VNC
- [Plugins](./docs/plugins/USERS.md), signed and run in a WebAssembly sandbox
- [Roles](./docs/permissions.md) for each project, and a [second factor](./docs/hardening.md#a-second-factor) to sign in
- A [REST API](./docs/api.md) with [SDKs](./docs/sdk.md) for Python, Go and TypeScript, and an [MCP server](./docs/mcp.md) for AI clients

[Measured](./docs/performance.md#5000-hosts): one server with PostgreSQL carried 5,000 simulated hosts; the server, the database and the hosts shared one machine with 4 cores.

## Quick start

Just have a look: this starts the server and three demo hosts in containers, on
your own computer only. It needs Docker 28 or later. In an empty folder:

```sh
curl -fsSLO https://raw.githubusercontent.com/WangYihang/Platypus/main/deploy/compose/demo/compose.yaml
docker compose up -d
```

Open `https://localhost:9443` and log in with the username and the password that
`docker compose logs password` prints. `docker compose down --volumes` removes it all.

Or install the server, one file for Linux and macOS:

```bash
curl -fsSL https://raw.githubusercontent.com/WangYihang/Platypus/main/scripts/install.sh | sh
platypus-server
```

Open the address and paste the secret that it prints to create the first admin. To add a host, choose
**Enroll agent**, run the command it gives you on the host, and **Approve** the host.

[Install](./docs/install.md) has the rest: as a service, with
[Docker](./docs/install.md#docker), [Docker Compose](./docs/install.md#docker-compose) or
[Helm](./docs/install.md#helm). Read [hardening](./docs/hardening.md) before the
server faces a network that you do not trust.

## How it is built up

- `platypus-server`: one port with TLS for the web UI, the API and the agents.
- `platypus-agent`: runs on each host and [connects to the server](./docs/agent-link.md).
- `platypus-cli`: the [command line](./docs/command-line.md), to run commands, copy files, open terminals and forward ports.

## Documentation

- Set up: [install](./docs/install.md), [configuration](./docs/configuration.md), [Docker Compose](./docs/deploy-compose.md), [Kubernetes](./docs/deploy-kubernetes.md), [hardening](./docs/hardening.md)
- Run: [upgrading](./docs/upgrading.md), [backups](./docs/backup.md), [permissions](./docs/permissions.md), [metrics and health checks](./docs/observability.md)
- [Which feature works on which system](https://platypus.overflow.host/platforms/)
- [What is new in 2.13.0](./docs/whats-new.md), also for those who know version 1
- [All guides](https://platypus.overflow.host/docs/install/), also [in Chinese](https://platypus.overflow.host/zh/docs/install/)

## Contributing

[CONTRIBUTING.md](./CONTRIBUTING.md) has how to build from source, the checks and the layout.
Report vulnerabilities as [SECURITY.md](./SECURITY.md) says, not in a public issue.

<a href="https://github.com/WangYihang/Platypus/graphs/contributors"><img src="https://platypus.overflow.host/people/contributors.png" alt="The contributors on GitHub"></a>

Sponsors: [Open Collective](https://opencollective.com/platypus) takes donations, with public
income and spending. The [sponsor page](https://platypus.overflow.host/sponsor/) has the sponsors and other ways to help.

Licence: [LGPL-3.0](./LICENSE); the Go module [`pkg/ssh`](./pkg/ssh/README.md) and the clients in `sdk` are [Apache-2.0](./pkg/ssh/LICENSE). [Third-party notices](./THIRD_PARTY_NOTICES.md) has the artwork and data of others.
