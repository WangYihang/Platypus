# What is new in 2.3.0

What the next release has for you, if you come from v2.2.0. Every change, with its routes and
settings, is in the [changelog](../CHANGELOG.md).

- **From v2.1.0 or older**: read
  [what v2.2.0 brought](https://github.com/WangYihang/Platypus/blob/v2.2.0/docs/whats-new.md#before-you-upgrade)
  as well.
- **From version 1**: version 2 is a different program, and there is no upgrade. The
  last part of this page is for you.

## Before you upgrade

[Upgrading](upgrading.md#from-v220-to-v230) has the steps, and how to go back.

- **Do you use `--feishu-webhook`?** The Feishu bot of the server is gone. The server starts with the old settings and only
  warns about them, and that group gets no messages until you add a channel once, by hand, under *Admin → Server channels*.
  [The steps](notifications.md#move-to-a-channel) take a few minutes. Have the address of the bot at hand.
- **Back up first**, always: v2.2.0 cannot use the database afterwards, so the backup is the only way
  back. [One command](upgrading.md#with-one-command) backs up and upgrades the server; with PostgreSQL, make a dump yourself before.
- **With several replicas, stop them all first.** This release cannot run beside v2.2.0.
- **Scripts that set the weekly summary**: its time zone is now `time_zone` of the channel, and `weekly_summary.time_zone` is refused.
- **Tokens and roles of your own that read the log of a plugin** need `hosts:logs` in place of `plugins:read`.
- **The agents you have go on working**, with all that is on this page but one thing: to take
  [a new address of the server](agent-link.md#the-server-gets-a-new-address), they need v2.3.0.
- **No desktop app to download yet.** Use the web UI, or
  [build the app](../desktop/README.md#build) from the source.

### What is different without your doing

No setting of a project has another default, so projects that you have and new ones are alike. But:

- **Channels that tell of hosts online and offline say more**: usage, failed services, open alerts and what was done through
  Platypus before. IP addresses, names of people and notes are left out until you switch them on in the channel.
- **The project overview starts with a flat map** of the area where the hosts are, or with the topology if they are all in one place.
- **The log of a host is in the panel at the bottom** of its page, no longer on the page *Logs*.
- **`/readyz` stays `200` when the disk of the server is full**, with the status `degraded`. If you watch it,
  [watch the status too](observability.md#health-checks).

## What is new since v2.2.0

### Hosts

- [See how a new host is prepared](hosts.md#a-new-host): a bar shows which parts are ready, the current step and the time left.
  A terminal or page that you open too early waits and goes on by itself. If a plugin cannot be installed, the page says why and has *Retry*.
- [The log of the agent and of each plugin](observability.md#agent-log-forwarding) is beside the terminals, so you can read it while you work.
- [The timeline](host-timeline.md) says in words what was done, such as *Open terminal*.

### Overview and big screen

- [The big screen](big-screen.md) shows a project in large numbers: the map, the open alerts and the usage in turns.
- [A display on a wall](big-screen.md#a-display-on-a-wall) opens it with a link and does not sign in. The link reads nothing else, and shows names of
  hosts only if you choose it.
- [The project overview](hosts.md#the-project-overview) lists each place beside the map, those with a problem first.

### Messages

- [Messages about a host](alerts.md#hosts-online-and-offline) say what is known of it when it goes offline or comes back.
- [Channels for all projects](alerts.md#for-all-projects), for every kind of service, also with alerts from a chosen severity on.
- [A template of your own](alerts.md#a-template-of-your-own) for these messages, with a preview.
- [A time zone](alerts.md#channels) for each channel.

### Working together

- When somebody stops the agent, or restarts or removes the host while your terminal is open, the terminal says who it was.
- The line about what a colleague does to a host says how it ended, and then goes.

### Running the server

- [The server can get a new address](agent-link.md#the-server-gets-a-new-address), such as when the name of a Cloudflare quick tunnel changed. The web UI
  asks whether to use it, and an install command gives it to the hosts, which keep their records.
- With [a second address](agent-link.md#the-server-gets-a-new-address), hosts stay connected when one is lost.
- [The server warns before its own disk is full](database.md#when-the-disk-of-the-server-is-full), and shows what takes the space.
  When it is full, hosts stay online and every page says what to do.
- **Adding many hosts at once is faster with PostgreSQL**: while up to 1,000 enrol, others can go on working.
- A server with hundreds of hosts [stops within its grace period](upgrading.md#what-the-server-does-on-sigterm).
- Rows of the activity log are written later if the database is busy, and
  [a metric](observability.md) counts any that are lost.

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
