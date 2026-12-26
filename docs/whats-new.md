# What is new in 2.2.0

What v2.2.0 has for you, if you come from v2.1.0. Every change, with its routes and
settings, is in the [changelog](../CHANGELOG.md).

- **From v2.0.0**: read
  [what v2.1.0 brought](https://github.com/WangYihang/Platypus/blob/v2.1.0/docs/whats-new.md#before-you-upgrade)
  as well.
- **From version 1**: version 2 is a different program, and there is no upgrade. The
  last part of this page is for you.

## Before you upgrade

[Upgrading](upgrading.md#from-v210-to-v220) has the steps, and how to go back.

- **Upgrade soon** if roles or access tokens of your own manage alert channels: this release repairs
  a security problem with them.
- **Upgrade soon too** if you add many hosts at once: from about 30 new hosts, the server could stop answering
  for up to two minutes, again and again.
- **Back up first**, always. [One command](upgrading.md#with-one-command) backs up and
  upgrades the server; with PostgreSQL, make a dump yourself before.
- **The Swagger UI is gone.** Its address leads to the API reference under *Help*, after a
  sign-in. Programs still get the description at `/swagger/doc.json`.
- **Two keys changed in the browser**: a new folder is `Alt+N`, and only `Alt` with a number
  switches servers. The desktop app takes `Ctrl` as well.
- **JSON webhooks have new values**: an alert's `event` can also be `taken` or `released`. A program
  that takes everything but `opened` for the end of an alert has to change.
- **A command that the host could not run is an error in the API**: `POST …/exec` answers 409, `not_run`, and
  no longer 200 with a field `error`. A command that ends with an exit code is still a 200. See
  [errors](api.md#errors).
- **With several replicas, upgrade all of them first**, before you share a terminal, limit a member to some hosts,
  give an access an end or name a user of the hosts in a role. [Older ones](upgrading.md#from-v210-to-v220) do not
  know these limits.
- **No desktop app to download yet.** Use the web UI, or
  [build the app](../desktop/README.md#build) from the source.
- **Most of this page works with the agents you have.** [A file to many
  hosts](transfers.md#one-file-to-many-hosts) and roles that name a user of the hosts need new ones, and so does what is marked
  **(updated agent)** below. A terminal in a container from the
  command line needs the new `platypus-cli`.

## What is new since v2.1.0

### Remote desktop

- [The desktop of a host in the browser](remote-desktop.md): over RDP on Windows, elsewhere
  over a VNC server that already runs. An administrator turns it on, for the server and for
  each project. It was tried with Windows Server 2022, and not with macOS yet.
- Every desktop is recorded with all input, unless recording is turned off for the server. The
  player shows the pointer, the clicks and the keys.

### Terminals

- The player of [terminal recordings](terminal.md#recordings) shows the keys, for those who may see
  what was typed.
- A terminal says whether it is really recorded, also when the recording cannot be written.
- An open terminal or desktop keeps you signed in, for up to 30 days after you signed in.

### Users and access

- [Invite somebody with a link](permissions.md#links-to-join-and-for-a-new-password): whoever opens
  it chooses their own name and password. A forgotten password is set the same way.
- [Access that ends by itself](permissions.md#access-that-ends), for somebody who helps for a week.
- [Access to some hosts of a project](permissions.md#only-some-hosts-of-a-project): a member sees only the hosts
  with the tags that you choose, such as `role=web`.
- [A role can name a user of the hosts](permissions.md#a-user-of-the-hosts-for-a-role), such as `deploy`: its people then
  run commands and open files as that user, or not at all.

### Working together

- [Share a terminal](terminal.md#sharing-a-terminal) or [a desktop](remote-desktop.md#sharing-a-desktop):
  up to 10 people look on with a link, and one of them types after you allow it.
- [Who works on a host](hosts.md#who-works-on-a-host): its page shows open terminals, transfers and
  tasks, and a restart or a stop asks first and names the others.
- [*Take* an alert](alerts.md#who-works-on-an-alert), so that the others need not look, and write what
  was wrong. The comment is there again when the same happens on that host.

### Many hosts at once

- [Add or remove keys on many hosts](inventory/access.md#adding-and-removing-keys) at once, for
  example when somebody leaves. A host that nobody could sign in to afterwards waits for you, and
  *Restore…* brings the old files back.
- [Send one file to many hosts](transfers.md#one-file-to-many-hosts), five at a time and none after a
  failure. The old file is kept beside it.
- [Search the logs of many hosts](hosts.md#search-logs) for a text: the journal, a file or a container.

### Help and the API

- **Help**, in the user menu, has the guides of the
  version that runs, in English and Chinese and with a search. It works without internet
  access.
- [API reference](https://platypus.overflow.host/docs/api-reference/), in Help and on the
  website: every route with its parameters, answers and the permission it needs, and an example
  with curl, the SDKs and `platypus-cli`.

### Work without a mouse

- [Keyboard shortcuts](keyboard.md) for every page: `?` shows those that work there, and
  `Ctrl+K` also finds sections of the guides.
- The first page needs less code. On SQLite, a search in a large shell history is about three
  times as fast.

### Hosts and their information

- A new host can be used in its first seconds: a terminal waits until its plugins are there, and no longer says
  that the agent is too old.
- [*Check files*](inventory/software.md#changed-programs-and-libraries) has 4 minutes instead of 80 seconds, which
  a desktop with many packages needs.
- In a network with many hosts, [hosts behind other hosts](hosts-behind-hosts.md) find the short way (updated agent).

### Containers

- [A terminal in a container](inventory/software.md#container-terminal) of Docker or Podman, in
  the web UI and with `platypus-cli`. It is recorded like a terminal on the host.
- A slow Docker no longer hides the containers of Podman and containerd.

### Scripts

- [Ready-made scripts](scripts.md#ready-made-scripts) for ten common tasks, such as cleaning old
  logs, installing Docker or adding a user. What deletes only shows it at first.
- [Scripts for new hosts](scripts.md#new-hosts): a script runs once on each host that is
  approved from then on, on all or on those with a tag.

### Alerts

- [Messages in Chinese](alerts.md#channels): each channel has a language, English or Chinese.
  The channels you have stay English.
- [A weekly summary](alerts.md#weekly-summary) to a channel: disks that are nearly full, updates that
  are missing, the alerts of the week and hosts that are gone. A mail has the whole lists as a PDF.
- The [bot for the whole server](notifications.md) no longer says "host online" after a restart of the server, and
  tells of a host that went away meanwhile.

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
