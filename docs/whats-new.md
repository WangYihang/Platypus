# What is new in 2.1.0

What v2.1.0 has for you, if you come from v2.0.0. Every change, with its routes and
settings, is in the [changelog](../CHANGELOG.md).

- **From a release candidate** of 2.0.0: read
  [what v2.0.0 brought](https://github.com/WangYihang/Platypus/blob/v2.0.0/docs/whats-new.md#before-you-upgrade)
  as well.
- **From version 1**: version 2 is a different program, and there is no upgrade. The
  last part of this page is for you.

## Before you upgrade

[Upgrading](upgrading.md#from-v200-to-v210) has the steps, and how to go back.

- **Back up first**, always. This time you upgrade the server by hand; from v2.1.0 on,
  [one command](upgrading.md#with-one-command) does it.
- **Access tokens cannot make, change or remove administrators any more.** In a script, use
  [`platypus-server user`](hardening.md#administrators-from-a-script) on the server.
- **A change to an administrator asks for your own password again**, and for a code if you
  have a second factor. A program that uses a session gets 403, `confirmation_required`.
- **What was typed in a terminal** has a permission of its own, `recordings:read-input`.
  Only Admin has it. Others see and download what was on the screen. If a
  role of yours needs it, add it. In the API, `.../cast` is without input, and takes no
  ranges. See [what was typed](terminal.md#what-was-typed).
- **The server asks GitHub once a day for new versions**, and sends nothing about itself.
  You can [switch it off](upgrading.md#hearing-of-new-versions).
- **An alert rule is new and on**: *Scheduled script failed*.
- **The Python client** has shorter calls. Every operation of the API is now a method of
  `client.api`, and `wait_for_task` is gone: use `task.results()`.
- **Slugs of new roles** have only lowercase letters, digits and hyphens. A request for a
  new token with a field that the server does not know is refused.
- **Upgrade the desktop app and `platypus-cli` with the server.** Older ones do not know
  the second factor and the new sign-in codes.
- **No desktop app to download yet.** Use the web UI, or
  [build the app](../desktop/README.md#build) from the source.
- **Upgrade the agents after the server**, with **Upgrade…** in the web UI. What needs the
  new agent is marked below with **(updated agent)**.

## What is new since v2.0.0

### Terminals and files

- `platypus-cli` [signs in once](command-line.md#sign-in), and then opens terminals, runs
  commands and copies files, on one host or on many.
- Downloads are some eight times faster where the network allows it (updated agent). With
  `platypus-cli` and the clients for programs they
  [go on after a broken connection](transfers.md#downloads-that-go-on).

### Hosts and their information

- [Containers](inventory/software.md#containers) of Docker and Podman: read their logs, and
  start, stop and restart them.
- [Known vulnerabilities](inventory/software.md#known-vulnerabilities): which installed
  packages have one, how serious it is and which version repairs it. An administrator turns
  it on.
- [Host reports](host-report.md) as PDF, in English or Chinese, with what needs attention
  first.
- When a system was installed again, Platypus
  [recognises the machine by its hardware](agent-link.md#how-a-machine-is-recognised) and
  offers to replace the old host (updated agent).
- On RHEL 7 and 8 and their relatives, such as CentOS 7 and Rocky Linux 8, the newest SSH
  logins could be missing. Now they are there.
- On about one server in 64, the install command for Windows stopped with an error. Now it
  works there too.

### Alerts

- [Mute alerts](alerts.md#mutes) for a while, now or planned: of a host, of hosts with a
  tag or of a project.
- The same alert on three or more hosts is one line in a message.

### Work on many hosts

- [Scripts](scripts.md): save them, and run them by hand or on a schedule.
- [Install package updates](inventory/software.md#installing-updates) with apt or dnf. A
  check shows first what would change.
- [Check a connection](hosts.md#check-a-connection): do these hosts reach that address and
  port (updated agent)?

### Networks

- [Hosts behind other hosts](hosts-behind-hosts.md): a host that cannot reach the server
  connects through another one (updated agent). An administrator turns it on.
- [A whole network as with a VPN](port-forwarding.md#a-whole-network-as-with-a-vpn), with
  `platypus-cli forward --vpn`. It is for TCP, and was not tried on macOS and Windows yet.

### Plugins

- [Web servers](plugins/WEB_SERVERS.md) looks at Nginx and Caddy, and
  [Databases](plugins/DATABASES.md) at PostgreSQL, MySQL, MariaDB and Redis. Both
  come with the server, and [you choose the hosts](plugins/USERS.md#included-with-the-server).
  They are for Linux and change nothing on the host (updated agent).

### Users, roles and tokens

- [A second factor](hardening.md#a-second-factor) to sign in, with an authenticator app. An
  administrator can require it.
- Access tokens for [chosen projects](api.md#tokens-for-chosen-projects) or addresses, with
  [a new secret](api.md#a-new-secret-for-a-token) when you want one. The page of a token
  shows which of its permissions it uses.

### The server

- [Back up and restore](backup.md) with one command or in the web UI, as one encrypted
  file. This is for SQLite.
- [Upgrade with one command](upgrading.md#with-one-command), with Docker Compose or
  systemd. If the new version does not start, the old one comes back.
- The Compose files and the Helm chart are files of the release, under its signature.

### Programs of your own

- [SDKs for Python, Go and TypeScript](sdk.md) with the same short calls.

## If you know version 1

Version 1 was a reverse shell manager. Version 2 is a different program, for
administering your own hosts. There is no upgrade: nothing from version 1 is
taken over, neither its `config.yml` nor its connections. [Install](install.md)
version 2 as a new program and add each host with **Enroll agent**.

- **An agent runs on each host** and connects to the server over TLS. A new host
  waits until you approve it. The server no longer listens for reverse shells.
- **You work in the browser**, with users, roles and projects. The prompt of
  version 1, with commands such as `Jump` and `Interact`, is gone.
- **The REST API is a different one.** Scripts for version 1 and its Python SDK do
  not work with it. See [Using the REST API](api.md).

Version 1 gets no more fixes. Its last release,
[v1.5.1](https://github.com/WangYihang/Platypus/releases/tag/v1.5.1), stays on
GitHub. So do the talks about it, at
[KCon 2019](https://github.com/WangYihang/Presentations/blob/master/2019-08-24%20Introduction%20to%20Platypus%20(KCon)/Introduction%20to%20Platypus%20on%20KCon%202019.pdf) and
[GCSIS 2021](https://github.com/WangYihang/Presentations/blob/master/2021-04-24%20Introduction%20to%20Platypus%20(GCSIS)/Introduction%20to%20Platypus%20on%20GCSIS%202021.pptx).
