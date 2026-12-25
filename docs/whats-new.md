# What is new in 2.5.0

What the next release has for you, if you come from v2.4.0. Every change, with its routes and
settings, is in the [changelog](../CHANGELOG.md).

- **From v2.3.0 or older**: read
  [what v2.4.0 brought](https://github.com/WangYihang/Platypus/blob/v2.4.0/docs/whats-new.md#before-you-upgrade)
  as well, and for v2.2.0 or older also
  [what v2.3.0 brought](https://github.com/WangYihang/Platypus/blob/v2.3.0/docs/whats-new.md#before-you-upgrade).
- **From version 1**: version 2 is a different program, and there is no upgrade. The
  last part of this page is for you.

## Before you upgrade

[Upgrading](upgrading.md#from-v240-to-v250) has the steps, and how to go back.

- **[SSH tools](ssh-tools.md) are on in every project after the upgrade.** Who may open a terminal can then also use `ssh`, `scp` and VS Code with
  the hosts whose agent is upgraded. Not all of that [is recorded](ssh-tools.md#what-is-recorded-and-what-is-not): a shell is, but `scp`, VS Code and commands
  without a terminal are not. If every session must be recorded, turn SSH tools off in the project before you upgrade its agents.
- **Open the port of the server for UDP too**, 9443 by default, so that agents learn their public address from your server and need not ask a website.
  [The steps](upgrading.md#from-v240-to-v250) take a minute. If it stays closed, hosts work as before.
- **Back up first**, as always. [One command](upgrading.md#with-one-command) backs up and upgrades the server; with PostgreSQL, make a dump yourself before.
- **Then upgrade the agents.** The ones you have go on working, but SSH tools, STUN, and the folder and user of dropped files need new ones.
- **No desktop app to download yet.** Use the web UI, or
  [build the app](../desktop/README.md#build) from the source.

### What is different without your doing

- **SSH tools are on**, in projects that you have and in new ones.
- **The server listens on UDP 9443** and tells agents the address they come from, nothing else. `--stun-listen=off` turns it off.
- **A host can show another public address than before**, or more than one, each with how it was found.
- **Behind a proxy in `--trusted-proxy`, the egress IP** of a host is its own address, no longer that of the proxy.

## What is new since v2.4.0

### Your own SSH tools

- [Use `ssh`, `scp`, `rsync`, `git` and VS Code](ssh-tools.md) on your computer with every host of a project, Windows hosts too. `platypus-cli ssh setup`
  writes the hosts into your SSH configuration; then it is `ssh web-01`.
- The host needs no SSH server and no open port, and you need no key.
- You work as [the same user](ssh-tools.md#who-you-are-on-the-host) as in a terminal of Platypus, with the same permission.
- `ssh -L` reaches [the ports of the host itself](ssh-tools.md#ports-of-the-host).
- The page of a host has the commands, and shows who connected and what they ran.

### Files

- [Drag files and folders](transfers.md#drag-files-in) onto a terminal, a remote desktop or the page *Files*, up to 1,000 at once.
- On a terminal they go to the folder that the shell is in, on a desktop to the downloads folder. They belong to the user who works there.
- The page shows the folder and the user before you let go. Where it cannot be sure, it asks.

### Hosts

- [The public address](hosts.md#the-public-address) comes from the connection of the agent or from your server where possible. Only if both say nothing
  does an agent ask a website, and you can turn that off.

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
