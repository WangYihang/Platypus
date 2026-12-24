# What is new in 2.0.0

What v2.0.0 has for you depends on the version that you have now:

- **v2.0.0-rc.3**: some repairs and a few changes. This page has them.
- **v2.0.0-rc.1 or v2.0.0-rc.2**: also what the versions in between brought. The
  links are below.
- **Version 1**: version 2 is a different program, and there is no upgrade. The
  last part of this page is for you.

Every change, with its routes and settings, is in the
[changelog](../CHANGELOG.md).

## Before you upgrade

[Upgrading](upgrading.md) has the steps for each deployment.

### From v2.0.0-rc.3

- **Back up first**, always. The change of the database takes a moment. To go
  back to v2.0.0-rc.3, start it on the same database; restore the backup only if
  the data is damaged. See
  [from rc.3 to v2.0.0](upgrading.md#from-v200-rc3-to-v200).
- **The activity log now keeps complete commands**, up to 64 KiB each. A
  command can hold a password. Whoever has the permission
  `inventory:history` sees all of it, by default operators and admins; everyone
  else sees it shortened, as before. If you have roles of your own, look which
  of them have this permission. See
  [commands in the activity log](permissions.md#commands-in-the-activity-log).
- **Resumable jobs and schedules that run a command** show it shortened, and
  without the values of its environment variables, to those who lack
  `inventory:history`. A script that reads them needs a token with this
  permission to see all of it.
- **New names** of users, projects, roles and access tokens have 255 characters
  at most. Longer ones that are there stay usable.
- **Upgrade the agents after the server**, with **Upgrade…** in the web UI. What
  needs the new agent is marked below with **(updated agent)**.

### From v2.0.0-rc.2 or v2.0.0-rc.1

Everything above counts for you too, except the way back: to go back to your
version you need the backup. Read this first:

- From v2.0.0-rc.2:
  [what v2.0.0-rc.3 brought](https://github.com/WangYihang/Platypus/blob/v2.0.0-rc.3/docs/whats-new.md#before-you-upgrade).
  Look above all at your scripts with access tokens, at the length of new
  passwords, and at a reverse proxy that sets only `X-Real-IP`.
- From v2.0.0-rc.1: the same, and before it
  [what v2.0.0-rc.2 brought](https://github.com/WangYihang/Platypus/blob/v2.0.0-rc.2/docs/whats-new.md#before-you-upgrade).
  The first start can take minutes. **Replace the agents within 30 days of
  their enrollment**, [with one command on each host](upgrading.md#agents-of-v200-rc1):
  **Upgrade…** fails for most of them.

### Not there yet

- **No desktop app to download yet.** Use the web UI, or
  [build the app](../desktop/README.md#build) from the source.
- **The Python client** comes to PyPI with v2.1.0. Until then
  [build it from the source](../sdk/python/README.md). Its calls will become fewer
  and shorter by then, so scripts will need changes.

## What is new since v2.0.0-rc.3

- The search of the activity log finds every word of a complete command, for
  those who may see it. Commands from before the upgrade stay short.
- The projects page has **New project**, and shows how many hosts each project
  has and how many are online.
- Some things moved. The list of all servers opens with **Manage all…** in the
  server switcher. **AI agents** is a button in the top bar. **Admin** is in the
  menu behind your initials, with links to the documentation and to the form to
  report a problem. On a phone, all three are in that menu.

## What works now

- A server that was restored from an older backup takes its hosts back. It
  refused every host whose agent had renewed its certificate since the backup.
  Hosts that were added after the backup still have to be installed again.
- **Windows**: *Files* opens junctions and folders with a volume in them (updated
  agent). *File integrity* is no longer collected there: it gave only warnings, as its
  paths are those of Linux.
- The mark "Weak identity" on a host is now called "No machine ID", and says what
  that means.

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
