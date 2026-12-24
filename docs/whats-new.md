# What is new since 2.0.0-rc.1

What the next release has and v2.0.0-rc.1 does not. This page is the overview;
every change, with its routes and settings, is in the
[changelog](../CHANGELOG.md).

**(updated agent)** marks what the agent of rc.1 cannot do.
[Upgrade the agents](upgrading.md#agents-of-v200-rc1) of all hosts at once.

## Before you upgrade

These change something you may rely on. [Upgrading](upgrading.md) has the
steps for each deployment.

- **Upgrade even if you need nothing below.** Many security problems of rc.1
  are fixed, some of them serious; the [changelog](../CHANGELOG.md) marks them
  with "(security)".
- **Back up first.** Migrations only go forward: to go back you need the backup.
- **The first start can take minutes**, with many hosts and logins. Do not stop
  it. If you copied an older Compose file, raise its `start_period`. See
  [migrations that take long](upgrading.md#migrations-that-take-long).
- **Upgrade the agents soon after the server.** Agents enrolled with rc.1
  have certificates of 30 days that they cannot renew, and most cannot
  upgrade themselves: **Upgrade…** fails for them. Newer agents get 90
  days, renew them and upgrade themselves. See
  [agents of rc.1](upgrading.md#agents-of-v200-rc1).
- **Viewers no longer read files.** Listing, previewing and downloading files
  now needs the role operator. See
  [reading files](permissions.md#reading-files).
- **More is collected**, by collectors that every Linux host now gets: SSH keys
  and settings, logins, the permissions of credential files, containers,
  network security, services and more. Commands and settings are stored as they
  are, with the passwords in them. Every role that sees hosts, custom ones
  too, can read this with the passwords masked. The [policy](host-inventory.md#policy) of a project
  switches kinds off. See [data and privacy](host-inventory.md#data-and-privacy).
- **Custom roles and tokens with `rpc:invoke`** need the matching permission as
  well, such as `hosts:exec` or `hosts:scan`, to call a system plugin by its id. See
  [permissions](permissions.md#calling-a-plugin-by-id-and-method).
- **Behind a reverse proxy, name it.** The server trusts no proxy unless
  `--trusted-proxy` lists it, and otherwise takes the proxy's address for the
  client's. The Helm chart does it when an Ingress is enabled. See
  [configuration](configuration.md).
- **One agent per data directory.** A second one exits. To move a host to
  another server, stop its agent before you run the install command. See
  [one agent per data directory](agent-link.md#one-agent-per-data-directory).
- **An agent that is installed again waits for approval**, as a new host. When
  you approve it, you choose whether it takes the place of the old one. See
  [host records and approval](agent-link.md#host-records-and-approval).
- **Agents never go back to an older version by themselves.** To go back,
  install the old one again.
- **No agent for MIPS and 32-bit FreeBSD any more.** One that is there keeps
  running and gets no new version.
- **Scripts:** every list has pages, of 50 rows by default, and every error is
  JSON with a stable `code`. See [Using the REST API](api.md).
  `/api/v1/auth/token` answers 410 once there is an admin: use an access token.
  When an admin resets a password, the access tokens of that user end.
- **Plugins:** an upgrade that asks for more permissions waits for your
  approval. A new server refuses plugins of unknown publishers; one that you
  upgrade keeps accepting them until you turn that off. See
  [trusting a publisher](plugins/USERS.md#trusting-a-publisher).
- **Plugins of your own:** a signature now covers `plugin.yaml` too, and
  `platypus-cli plugin sign` needs `--manifest`. Plugins signed the old way
  keep running where they are, but no longer install: sign them again before
  you upgrade, also those in `<data-dir>/system-plugins/`. If these are signed
  with a key of your own, the server starts only with
  `--system-plugins-custom-key`. Ids that start with `com.platypus.` are
  reserved, and `platypus-cli plugin install --server` needs `https`. See
  [signatures](plugins/SECURITY.md).
- **A plugin index of your own:** add `wasm_sha256_hex` to every version that
  has none. Without it a version is listed, but no longer installs. Builds on
  another internal host than the index need `--allow-internal-address`. See
  [setting up a marketplace](plugins/USERS.md#setting-up-a-marketplace).
- **Stored results of the configuration audit:** the upgrade masks the
  passwords in command lines in them, which cannot be undone. Backups made
  before it still contain them. With several servers, do
  not run the configuration audit while old and new ones run side by side: a
  result that an old server receives then stays as it is.
- **PostgreSQL:** the server opens at most 30 connections. Raise
  `--database-max-connections` if you need more. See
  [configuration](configuration.md).
- **Several servers:** `PLATYPUS_REPLICA_SECRET` needs at least 32 bytes; with a
  shorter one the server does not start.
- **The mesh** is gone. No host used it. If you set `--mesh-project`, it is now
  `--server-cert-project`; the old name works for one more release.
- **Helm:** Grafana dashboards from other namespaces need
  `grafana.rbac.create: true`.
- **No desktop app to download yet.** Use the web UI, or
  [build the app](../README.md#build-the-desktop-app) from the source.
- **Your own TLS certificate:** rc.1 replaced a `cert.pem` in the data
  directory that did not also name `localhost`. Check that the server uses
  yours.

## Watch the hosts

- [Usage](hosts.md#usage) (updated agent): CPU, memory, load, disks and
  network traffic of every host, once a minute, as charts of an hour up to 30
  days. On Linux also what the host waited for, which services were busy, and
  which processes the kernel ended for lack of memory.
- [Alerts](alerts.md) for a new SSH key, a login after many failed ones, a new
  serious finding, failing hardware, a failed service, a problem with a backup
  and memory that ran out (updated agent). Off at first: many failed logins, a
  host that is offline, and a disk, memory or CPU at its limit (updated agent).
- [Problems](inventory/health.md#problems): what is broken on all hosts, in one
  list. [Services](inventory/health.md#services) that failed or keep restarting,
  [backups](inventory/health.md#backups) that are missing, too old or much smaller
  than before, and the hardware below. What you know of can be marked as expected.
- [Disk space](hosts.md#disk-space) (updated agent): what uses the space of a
  file system, when you ask for it.
- [Inspections](inspections.md): a set of checks for some hosts, run by hand or
  on a schedule, with what is new or fixed since the run before.
- The [timeline](host-timeline.md) of a host: logins, commands, changes and alerts
  in one list, to see what happened around one moment.
- [Channels](alerts.md#channels) send them to Slack, Feishu / Lark, Telegram,
  WeCom, DingTalk, Discord, email, phones (ntfy, Gotify, Bark) or a webhook. A
  channel can also be told [when a host goes online or
  offline](alerts.md#hosts-online-and-offline) and of
  [other events](alerts.md#other-events), such as a host that waits for
  approval, a terminal that is opened or a bulk task that ends.
- [Stop an agent, or remove a host](agent-link.md#stopping-an-agent-or-removing-a-host)
  with everything that its agent put there, from the page of the host (updated
  agent).
- The [overview](hosts.md#the-project-overview) of a project starts with what
  needs attention. The [map](hosts.md#the-host-map) shows where the hosts are,
  and the list the [latency](hosts.md#latency) of each.

## Know what is on them

These are for Linux hosts; Windows has its own part below.

- [SSH](inventory/access.md#ssh-audit): keys, settings and what is wrong with
  them. [Logins](inventory/access.md#login-timeline): who logged in, who failed
  and who used sudo.
- [Autostart](inventory/software.md#autostart): what starts by itself. Who owns a
  file, and the checks for that, need an updated agent.
  [Containers](inventory/software.md#containers): what runs in Docker, Podman and
  containerd, and what weakens the isolation.
- [Network](inventory/network.md#network): the process, user, service and
  container behind each open port.
- [Network security](inventory/network.md#network-security):
  what other hosts can reach, what the firewall closes, who answers DNS
  questions, and which certificates expire. Nothing is scanned.
- [Credential files](inventory/access.md#credential-files): who
  can read or change the files that tools keep keys and tokens in. None of
  them is opened.
- [Hardware](inventory/health.md#hardware): processor, memory,
  disks and what they say about themselves, arrays, devices and kernel modules,
  and checks for a failing disk, a RAID without a disk, failing memory or a
  pending reboot. The health of disks needs `smartctl` and an agent that runs as
  root, and was not verified on a physical disk.
- [Updates & trust](inventory/software.md#updates-and-package-trust): missing
  updates, whether they are installed by themselves, which repositories are
  trusted, and programs that differ from their package.
- [Developer tools](inventory/software.md#developer-tools): every
  version of Python, Node.js, Go, Java and others, and which one is used.
  [Repositories](inventory/software.md#git-repositories): where
  Git repositories are, their branch and remote, and which have a credential
  in their configuration. No tool is started and git is not run.
- [File integrity](inventory/changes.md#file-integrity): which important files
  changed, line by line, until somebody accepts it. Package updates are told
  apart, and an alert opens for the serious ones. The content of password files
  and private keys stays on the host.
- [Machines on the networks](inventory/network.md#machines-on-the-networks) of your
  hosts, and which have no agent. Off until you switch it on. Nothing is sent
  into the network.
- The security scan notices processes and kernel modules that are missing from
  one of the kernel's lists, and mounts that cover a process.

And for every host:

- [Compare](inventory/changes.md#comparing-hosts) up to 10 hosts, differences
  first. [Search](host-inventory.md#fleet-search-and-export) variables,
  commands, SSH keys and logins on all of them.
- A [report](host-report.md) puts what is known about a host in one file, to
  print or hand over.

## Windows

- The agent runs as a [service](agent-link.md#as-a-windows-service) when an
  administrator installs it, and starts with the host.
- [Security checks](hosts.md#security-checks-on-windows) of Windows' own settings,
  and the [updates](inventory/software.md#updates-of-windows) that are missing.

## Work on many at once

- [Notes and tags](hosts.md#notes-and-tags), and a host list that searches,
  filters and sorts on the server.
- [Bulk actions](hosts.md#bulk-actions): run a command, upgrade the agents,
  install a plugin or set a tag on up to 500 hosts. A
  [bulk task](hosts.md#bulk-tasks) has a page with the outcome of each host,
  goes on when you close it, and retries what failed.

## Reach services behind a host

- [Port forwarding](port-forwarding.md) (updated agent): connect a port of your
  computer to a database or an admin page in a host's network, with
  `platypus-cli`. Off until an administrator turns it on for the server, and a
  project turns it on and lists the targets.

## Terminal and files

- [`sz` and `rz`](terminal.md#sending-files-with-rz-and-sz) in the web
  terminal send files to the browser and back.
- The terminal works on hosts without bash and on Windows hosts (updated
  agent), and you can [choose the shell](terminal.md#choosing-the-shell).
- **Uploads of more than 8 MiB go on by themselves** (updated agent) after a
  lost connection, while the host is away and after a restart of the server,
  as long as the page stays open. After a reload you choose the file again,
  and only the rest is sent. You can pause an upload too. See
  [Transfers](transfers.md).
- Files arrive whole or fail. rc.1 could keep only the end of an uploaded or
  edited file of more than 256 KiB, and show a download that was cut as done.
  To upload more than 10 MiB, or download an archive of more than about 70
  MiB, a host needs an updated agent.
- Transfers show their speed and the time left. The file browser shows the
  real permissions and links (updated agent).

## AI agents

- [Connect an AI agent](mcp.md#connecting-an-agent) from your account page:
  choose the client (Claude Code, Codex, Cursor and others) and what it may do,
  and copy the configuration. The [MCP server](mcp.md) itself was in rc.1; it
  can now read the inventory and the usage too.

## Run the server

- The web UI is in Chinese as well as English.
- The marketplace shows every command, path and address that a
  [plugin](plugins/USERS.md) may use before you install it.
- A [Python client](../sdk/python/README.md) for the REST API, from the source.
- [Hardening](hardening.md): what to do before the server faces an untrusted
  network.
- [Give someone one project](permissions.md#give-someone-one-project), with a
  role in it, from one dialog.
- [Performance](performance.md): what a server needs for 100 and 1,000 hosts,
  and how to measure it yourself.
