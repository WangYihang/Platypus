---
title: Platypus 2.0.0
description: What Platypus 2 is, what you can do with it, what to know before upgrading from v2.0.0-rc.1, and what has not been tested.
# The day of the release, such as 2026-12-31. The build refuses this placeholder once draft is false.
date: 2026-12-24
draft: false
---

Platypus manages your own hosts from the browser. It consists of a server and an agent that runs on each host.

Version 1 was a reverse shell manager. Version 2 is a different program, and there is no upgrade from 1 to 2. [Version 1](/v1/) gets no more fixes.

## What you can do with it

Install the server, open it in the browser and click **Enroll agent**. You get a command to run on the host. The host then waits in the list until you click **Approve**. The agent connects to the server, so a host behind NAT needs no open port.

**Open terminal** on the page of a host starts a shell, also on Windows. You can browse, upload and download files on the same page. If the connection breaks during an upload of more than 8 MiB, the upload continues later, as long as the page stays open. Terminal sessions are recorded and can be played back. A recording also contains what was typed, including passwords. The [terminal guide](../../docs/terminal.md#recordings) says who can see recordings.

![A host's page with the list of its open ports, and a terminal below it](../../docs/screenshots/host-terminal.webp)

Every host records its CPU, memory, disk and network usage once a minute. Under **Usage** you see it for the last hour, or for up to 30 days. [Alerts](../../docs/alerts.md) can tell you about a failed service, a missing backup or a new SSH key. They can be sent to Slack, Telegram, Feishu, email and some other services.

![The usage of a host over 24 hours: CPU, memory, load and what it waited for](../../docs/screenshots/host-usage.webp)

For Linux hosts there is an [inventory](../../docs/host-inventory.md) of software, containers, SSH keys, logins and more. You can search keys and logins across all hosts.

To run a command on several hosts, select them in the list and click **Run command…**. A page shows the exit code and output of each host. The task continues if you close it. **Retry…** runs it again on hosts that failed or were offline.

![A command that ran on seven hosts, with the result of each](../../docs/screenshots/bulk-task.webp)

With `platypus-cli` you can also [forward a port](../../docs/port-forwarding.md) of your computer to a service in the network of a host, for example a database. This is off until an administrator turns it on.

The [features page](/features/) has the rest.

## If you use v2.0.0-rc.1

Please upgrade even if you do not need the new features. Many security problems of rc.1 are fixed, and some of them were serious. The [changelog](/changelog/) marks them with "(security)".

Before you start:

- Back up the database and the key that encrypts the CA. Without a backup you cannot go back to rc.1.
- Upgrade the server first and let its first start finish. It changes the database. With 1,000 hosts and a year of data this took 3 to 8 minutes on SQLite and about 1 minute on PostgreSQL.
- Replace each agent within 30 days of the day it was enrolled. Their certificates last 30 days and cannot be renewed. For most of them **Upgrade…** in the web interface fails. The guide has [a command for Linux and macOS](../../docs/upgrading.md#agents-of-v200-rc1). On Windows, stop the agent and run a new install command.
- If the server is behind a reverse proxy, set `--trusted-proxy`. The Helm chart does this when an Ingress is enabled.
- Reading files on hosts now needs the role Operator. Viewer is not enough.
- Sign your own plugins again before you upgrade the server.
- There are no new agents for MIPS and 32-bit FreeBSD. Installed ones keep running.
- Scripts with an access token can no longer change the account of its owner, such as the password. New passwords need at least 8 characters.

The [upgrade guide](../../docs/upgrading.md) has the steps. If you use v2.0.0-rc.2 or v2.0.0-rc.3, less has changed for you. [What is new](https://github.com/WangYihang/Platypus/blob/v2.0.0/docs/whats-new.md#before-you-upgrade) says what to look at from each version.

## What is missing or not tested

- Most of the inventory and the security checks exist for Linux only.
- There is no recorded test on macOS. On a Mac the agent does not start again after a reboot unless you set it up as a service yourself.
- Windows was tested on Windows Server 2022 in an emulated virtual machine, not on a physical computer.
- The Linux distributions were tested in containers. Services, the system log and reboots were not part of these tests.
- The health check for disks has not been tried on a physical disk.
- We measured the server with up to 1,000 simulated hosts. 5,000 hosts have not been measured.
- There is a desktop app, but no download for it yet. Use the web interface, or [build the app](../../desktop/README.md#build) from the source.
- The [Python client](../../sdk/python/README.md) comes to PyPI with v2.1.0. Its calls will change until then.

The [compatibility page](/platforms/) lists what was tested on each system.

## Try it in containers

With Docker 28 or later you can start a server and three demo hosts on your computer. In an empty folder, run:

```sh
curl -fsSLO https://raw.githubusercontent.com/WangYihang/Platypus/main/deploy/compose/demo/compose.yaml
docker compose up -d
docker compose logs password
```

The last command shows the username and password. Open `https://localhost:9443` and log in. The browser warns you about the certificate because the server made it itself. To remove everything except the downloaded images, run `docker compose down --volumes`.

[This page](/try/) explains what to look at. To manage your own hosts, continue with the [quick start](/quickstart/). Read [the hardening guide](../../docs/hardening.md) before you open the server to a network you do not trust.

## Report a problem

Open an [issue on GitHub](https://github.com/WangYihang/Platypus/issues) with the versions of the server and the agent, the system of the host and the steps that lead to the problem. Please report security problems [privately](https://github.com/WangYihang/Platypus/security/advisories/new), not in an issue.
