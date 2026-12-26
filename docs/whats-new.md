# What is new in 2.8.0

What the next release has for you, if you come from v2.7.0. Every change, with its routes and
settings, is in the [changelog](../CHANGELOG.md).

- **From an older version**: read this page of each version that you skip as well:
  [v2.7.0](https://github.com/WangYihang/Platypus/blob/v2.7.0/docs/whats-new.md#before-you-upgrade),
  [v2.6.0](https://github.com/WangYihang/Platypus/blob/v2.6.0/docs/whats-new.md#before-you-upgrade),
  [v2.5.0](https://github.com/WangYihang/Platypus/blob/v2.5.0/docs/whats-new.md#before-you-upgrade),
  [v2.4.0](https://github.com/WangYihang/Platypus/blob/v2.4.0/docs/whats-new.md#before-you-upgrade) and
  [v2.3.0](https://github.com/WangYihang/Platypus/blob/v2.3.0/docs/whats-new.md#before-you-upgrade).
- **From version 1**: version 2 is a different program, and there is no upgrade. The
  last part of this page is for you.

## Before you upgrade

[Upgrading](upgrading.md#from-v270-to-v280) has the steps, and how to go back.

- **Back up first**, as always. [One command](upgrading.md#with-one-command) backs up and upgrades the server; with PostgreSQL, make a dump yourself before.
- **The agents of v2.7.0 go on working as they are**, and nothing here needs new ones.
- **No desktop app to download yet.** Use the web UI, or
  [build the app](../desktop/README.md#build) from the source.

### What is different without your doing

- **`GET /api/v1/info` tells the numbers of hosts and sessions only to global administrators.** For others the fields are absent. If a program of yours reads
  them, give it a token of a global administrator for all projects, or let it count the hosts of its projects.

## What is new since v2.7.0

### Is the server well?

- [*Admin → Server status* answers in one sentence](observability.md#server-status-in-the-web-ui), and has a row each for the database, the file storage, the
  disks, the backup, the alert channels, the TLS certificate, security updates and the replicas.
- A row that is not well says since when, why, and what to do. What the server cannot know is *not known*, never good.
- The status bar of every page tells administrators how many problems there are, in place of the notices for the disk and the backup.

### After an upgrade

- The status bar offers to load the page again when the server was updated since. It asks first if that would close a terminal, stop a transfer or lose changes.
- The status bar shows the version of the server. For administrators it leads to *Admin → Server status*.

## What is new in 2.7.0

v2.7.0 follows v2.6.0. [Upgrading](upgrading.md#from-v260-to-v270) has the steps. Settings for plugins and direct copies need new agents,
and direct copies also a new `platypus-cli` and the port of the server, 9443 by default, open for UDP.

- **A preset or an install link cannot name a secret** in `plugin_specs`: the server refuses it. Until now the reference went to the agent as text and did nothing.
- **A stop or restart of the server ends terminals at once**, and remote desktops, SSH connections and tunnels, also with a long
  `PLATYPUS_SHUTDOWN_GRACE`. Only requests, commands and transfers [use that time](upgrading.md#what-the-server-does-on-sigterm).

### Several hosts at once

- [Open hosts in tabs](hosts.md#several-hosts-at-once). Each keeps its page, its filters and its remote desktop, and shows whether the host is offline and how many
  alerts are open.
- Put two hosts side by side to compare them. Both show the same page, and their charts have the same scale.

### Settings and secrets for plugins

- [Fill in the settings of a plugin](plugins/USERS.md#settings-and-secrets) on the page *Plugins* of a host.
- A password or a token is a secret of the project, chosen by its name. The agent keeps the value in memory only.
- The plugin gets the value, and whoever controls the host can read it. The dialog shows which addresses the plugin may reach.
- If you replace or revoke a secret, the plugins that use it hear of it at once.

### Large files

- [`platypus-cli cp` can copy a large file directly](command-line.md#large-files-directly) between your computer and a host, if that is faster than through
  the server. If the direct way breaks, the copy goes on through the server.
- An admin turns it on, for the server and then for a project. The server still decides who may copy what, and logs each copy.

### Restarts of the server

- A stop no longer waits for open terminals. The tab of a terminal [stays and says why it ended](upgrading.md#what-the-server-does-on-sigterm), and opens a new one
  once the server and the host are back.
- [A download in the browser goes on](transfers.md#downloads-that-go-on) after a restart or a broken connection. An archive of a folder starts again.

### People

- [Everybody can be deleted](permissions.md#delete-a-user), also who has made a project or sent a file. All access ends at once, and the history keeps the name, as *ada (deleted)*.

## What is new in 2.6.0

v2.6.0 follows v2.5.0. [Upgrading](upgrading.md#from-v250-to-v260) has the steps.

### Hosts that join by themselves

- With a [join key](join-key.md), a new host joins its project by itself: `platypus-agent join <key>`, or the key in a file of an image. It needs no server
  address, and nobody has to approve it. It finds a host of the project in its network and enrolls through it, or uses the server's address if the key has one.
- **It is off by default.** Turn it on in each project under *Settings → General → Join keys*. For the search in the network, also turn on
  [hosts behind other hosts](hosts-behind-hosts.md#turn-it-on), for the server and the project.
- The hosts that answer, and the new ones, need an agent of v2.6.0.
- A key ends after 30 days or 100 hosts, unless you choose otherwise. Make, list and revoke keys under *Hosts → Enrollment → Join keys*.
- **Keys stay valid when the person who made them leaves.** The dialogs that remove a member, change their role or limit their hosts show that person's
  keys, so that you can revoke them.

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
