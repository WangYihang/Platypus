# What is new since 2.0.0-rc.2

What the next release has and v2.0.0-rc.2 does not. This page is the overview;
every change, with its routes and settings, is in the
[changelog](../CHANGELOG.md).

**Coming from v2.0.0-rc.1?** Read
[what v2.0.0-rc.2 brought](https://github.com/WangYihang/Platypus/blob/v2.0.0-rc.2/docs/whats-new.md#before-you-upgrade)
first. All of it counts for you too, above all the part about the agents.

## Before you upgrade

These change something you may rely on. [Upgrading](upgrading.md) has the
steps for each deployment.

- **Back up first**, always. The change of the database takes a moment. To go
  back to v2.0.0-rc.2, start it on the same database, and nothing is lost; restore
  the backup only if the data is damaged. See
  [from rc.2 to rc.3](upgrading.md#from-v200-rc2-to-v200-rc3).
- **Scripts that change an account with an access token stop working.** A token
  can no longer change the password of its owner, end sessions or revoke other
  tokens, and one with `admin:users` cannot change or delete its owner. The answer
  is 403 with the code `session_required`. Do this in the web UI. Other
  calls, and other users' accounts, work as before, and a token can still end itself.
- **A new password has at least 8 characters**, also through the API and for
  the first admin. Look at scripts that make users, and at
  `PLATYPUS_BOOTSTRAP_ADMIN_PASSWORD` for new servers. Passwords that are set
  already go on working.
- **28 operations of the API are only for the web UI** and may change in any
  version. They have the mark `x-web-ui` in the API description, `swagger.yaml`:
  see whether your scripts use one. See
  [what stays stable](api.md#what-stays-stable).
- **A reverse proxy that sets only `X-Real-IP`** needs a change: it must write
  `X-Forwarded-For` itself, or remove the one that the client sent. Otherwise a
  client can claim any address in the activity log and for the sign-in
  limit. See [hardening](hardening.md#tls).
- **The last global admin** can no longer be deleted or get another role: the
  answer is 409.
- **The Python client** comes to PyPI with v2.1.0. Until then
  [build it from the source](../sdk/python/README.md). Its calls will become fewer
  and shorter by then, so scripts will need changes.
- **Upgrade the agents after the server.** Agents of v2.0.0-rc.2 do it with
  **Upgrade…** in the web UI. What needs the new agent is marked below with
  **(updated agent)**.
- **No desktop app to download yet.** Use the web UI, or
  [build the app](../README.md#build-the-desktop-app) from the source.

## What is new

- [Stop an agent, or remove a host](agent-link.md#stopping-an-agent-or-removing-a-host)
  together with its agent (updated agent), from the page of the host. A stopped agent stays
  stopped after a reboot. A removed one deletes its files, and the page names what
  is left.
- [When an agent was installed again](agent-link.md#when-an-agent-was-installed-again),
  the page of the new host offers to replace the old one, which keeps its name,
  tags and history. You can also keep both.
- [A webhook can send the details of a host](alert-webhook.md#send-a-host-to-another-system),
  such as its addresses, tags and hardware, for example when it comes online. So
  another system can take it in by itself. Off until you switch it on.

## What works now

- What you type or paste right after opening a terminal arrives. The first
  characters were lost until the connection was there, and the rest of the
  command ran.
- An enrollment token with *Restrict to machine* (updated agent). It refused every host.
- The page of a host shows the new version of its agent within seconds after an
  upgrade, and no longer calls a current agent outdated.
- *Processes* says what went wrong, where it said "No processes". Pages with the
  data of a plugin that lacks a permission name that permission.
- The [activity log](transfers.md) has every change of a file, and reads of a part of
  a file, such as a video in the browser. An open video has to be opened again
  after the upgrade. With PostgreSQL, rows with unusual text are no longer missing.
