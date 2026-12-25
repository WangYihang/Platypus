# Terminals, commands and files as a chosen user of the host (#618)

**Status: accepted, for v2.2.0.** The decisions are at the end. Built: steps 1 to 4. "Tried" means: as root on Linux.

**In one sentence: a role can name a user of the host, such as `deploy`, and whatever people with this role run or open on a host happens as that
user, or not at all.**

- One name for each role. Empty means as today: the user of the agent, often root. Platypus creates no users.
- **A missing user is an error, never root.** So is an agent that cannot switch, or is too old.
- Global admins are not affected: their own role counts, not that of a project.

**What it does not do**

- It does not cover the inventory, reports, port forwarding and remote desktops.
- It is only as strong as the user: `sudo` rules or membership in the group `docker` can make that user root.
- It does not hide what the agent collects: inventory and command history keep [their permissions](../permissions.md).
  In a home they read the files of that user. A link there is followed [only to what the user has too, or everybody may read](../plugins/SECURITY.md#path-allowlist-semantics-fsread).
- It does not ask PAM, so it does not see that an account is locked or expired.

## How the agent switches

| | |
|---|---|
| **Linux** | Go starts the program with the user's uid, gid and groups. The agent [does this already](fixed-commands.md) for commands of plugins. Tried: right groups, no capabilities left |
| **macOS, BSD** | The same call. macOS and OpenBSD take 16 groups at most, the user's own group first. It builds; the switch is only read, not tried |
| **Windows** | Later. `LocalSystem` can get a token without a password (S4U, as OpenSSH for Windows does), without access to network shares. Until then refused |
| **Finding the user** | The agent is built without cgo, so Go reads only `/etc/passwd` on Linux and BSD. So the agent asks `getent passwd` and `id -G`, which know LDAP and the like. Without `getent`, as on macOS, it asks Go. Tried with LDAP. If the directory does not answer, the call is refused |
| **uid 0** | Only the name `root` may lead to it. A user `backup` that has uid 0 is an error. Numbers are not accepted as names |
| **Environment** | A new one: `HOME`, `USER`, `LOGNAME`, `SHELL`, `PATH`, `TERM`, `LANG`, and what the call adds. Nothing of the agent's, which may hold secrets |
| **Directory** | The user's home, or `/` if there is none or the user may not enter it |
| **Terminal** | The agent opens it, gives it to the user, then starts the shell. Tried: if it stays root's, the user's programs cannot open it again. The shell is chosen as today, so `nologin` in the account does not matter |
| **`sudo`** | Works as the host's rules say. Tried: it fails if the agent's service has `NoNewPrivileges=yes`; the service in our guide does not |
| **PAM** | Not used, as `runuser` is not on every host. Tried: so the limits of the agent count, not those of `limits.conf` |
| **Agent not root** | Works only if the role names the agent's own user. Otherwise an error |

## Old agents must refuse, not run as root

A new field `user` in the request would be dangerous: an old agent, and an old version of the plugin `sys-process`, drop fields they do not
know and would run the command **as root**. So the server wraps the request in a stream of a new kind, `AS_USER {user, type, request}`. An agent that does not know
it answers `unsupported_type` and starts nothing (tried with 2.0.0). The server makes "upgrade the agent" of that answer. In the agent the user belongs to the **call**, not to the plugin's request. The host functions read it there, so no plugin has to pass it on and none can change it. No plugin changed.

The agent refuses twice: only terminals, commands and files may be wrapped, and in such a call a plugin gets only the host functions that start programs or open files as the user, or touch nothing of the host.
A new host function is refused until somebody adds it to that list.

## Files

Whoever may write files as root writes a cron job and is root. So files follow.

- **Linux**: a call of a file function gets a thread of its own with the user's rights (`setfsuid`, made for file servers) and without capabilities
  (`runas.Do`). It is thrown away afterwards. Tried: new files belong to the user, root's files stay closed, calls beside it keep the agent's rights.
- **Uploads in parts** run in it too; only their journal stays the agent's. An upload goes on only as the user that began it. And the agent keeps listings of directories for paging:
  one that root read must never answer the user, so the user goes into the key.
- **The trap**: work that a call hands to another goroutine is root again (tried). So a test finds goroutines in the file functions, and others try every way to a file with files that only root may open.
- **`/proc`**: the kernel shows a thread of the agent what the agent has open, whatever rights the thread has. So the agent's own entries in `/proc` are refused.
- **A preview link** has no session, so the user is signed in it.
- **macOS, BSD, Windows**: refused, with the reason. `sz` and `rz` run in the shell, so they work on macOS and BSD.

## Every place that must follow

`authz.Authorize` returns the user together with the permission. Every stream to an agent is opened in `internal/core`, which asks as whom and wraps it; a test finds code that goes around it. An operation that
does not say how it works for such a role is refused, and a call or an open terminal ends when the role gets another user. The test
calls every route and MCP tool as somebody whose role names a user, with an agent that writes down what arrives: **a program or file request without the wrapping fails the test**.

| Place | With a user in the role |
|---|---|
| Terminal, also in the CLI; `rz` and `sz` in it | As the user. It ends when the role gets another user, like a transfer or a task |
| Command: REST, CLI, SDK, MCP, bulk, dispatch to sessions, retry | As the user of whoever starts it |
| Scripts by hand; on a schedule | The user of whoever starts it; of whoever saved it last. Tokens: the user of their owner's role |
| Containers: start, stop, restart, log, a terminal in one | As the user, so it works if that user may use Docker |
| Package updates | As the user, so an install says "needs root" |
| Files: list, read, preview, download, archive, upload, write, rename, delete, `cp`, MCP | As the user on Linux, refused elsewhere |
| Changes of watched files, space on the disk | Refused: the agent read these as root |
| Start and stop services | Refused: the agent does it itself. `sudo systemctl` in the terminal works if the host allows it |
| Calling a plugin by method, resumable jobs and their schedules | System methods for programs, files, services and the system log, and all plugins that are not system plugins: refused. Lists such as cron jobs, users, listeners and firewall rules: as today, like the inventory |
| The policy of the inventory (`inventory:policy`) | As today: whoever has it chooses paths that the agent watches with its own rights. Leave it out of such a role |
| Install and change plugins | `plugins:manage` does not count: a plugin can have the agent's rights. Installed ones keep what they were granted |
| Port forwarding, VPN mode, remote desktops | As today: a connection that any user of the host could make. A desktop asks for its own password |
| Ready scripts; scripts on new hosts | Like other scripts: the user of whoever starts it; of whoever set it for new hosts |
| SSH keys on many hosts; sending a file to many hosts | Refused: both write as root |
| Inventory, inspections, reports, also of databases and web servers, alerts, metrics; upgrade or stop the agent | As today, by the agent |
| Activity log, timeline, recordings, session list, bulk results | Show the user. A host without the user gets a code of its own, the others go on. For a schedule it counts as failed and opens the alert |
| Members and roles | Somebody whose own role names a user may give, change or take away only roles that name the same user, or that hold nothing the name changes. Only roles for projects can name one, and no built-in role: make a copy |

## Upgrade

Nothing changes until a role names a user. During a rolling update an older server does not know the name. So with a name, the permissions it changes (`hosts:exec`, `files:*`, `rpc:invoke`, `plugins:manage`)
are stored in a place of their own: the old server sees a role without them and refuses. And `host_user` is only taken in the document of a role, which an older server refuses because of the unknown field; as a plain field it would leave it out.

## Steps, with estimated lines without tests

| | Step | Lines |
|---|---|---|
| 1 | Agent: find the user, switch, environment, terminal, the wrapped request; Linux, then macOS and BSD on real machines | 700 |
| 2 | Server: the user in roles and `Authorize`, wrapping, refusals, the test over all routes, activity log | 1200 |
| 3 | Files on Linux | 500 |
| 4 | Role form (it says that desktops, port forwarding and reports are not affected), terminal, bulk results, guide | 500 |
| 5 | Windows, if wanted | 900 |

It needs nothing of #612, but both change `Authorize`: **#618 first**, as it is smaller. **Main risk:** a place that forgets
the user runs as root. Hence the wrapping, the test and refusal by default.

## Pages

| | |
|---|---|
| A role that names a user | ![](run-as-user/1-role-1440.webp) |
| The terminal as `deploy` | ![](run-as-user/2-terminal-1440.webp) |
| A bulk command: one host has no such user | ![](run-as-user/3-bulk-1440.webp) |

## Decisions of the owner

All as recommended.

1. **Is the user named in the role, or where a person is added?** Li should be `deploy` in the shop and `postgres` in the database project.
   (a) In the role: two roles, one change counts for everybody. (b) At the person: one role, a name for each person. **Recommended: a**, as #618
   says. The role says what and as whom, the membership says where (#612).
2. **What happens where the agent cannot switch: Windows at all, files on macOS and BSD?** Li is `deploy` and opens *Files* on a Mac. (a) Refused, with the
   reason; Windows (step 5) when somebody asks. (b) With the agent's rights and a warning. (c) Step 5 in v2.2.0. **Recommended: a.** With b, Li is root there.
3. **One user, or a choice?** Wang works as `deploy` and sometimes as `postgres`. (a) One for each role, and `sudo -u postgres` if the host allows it.
   (b) A list to choose from. **Recommended: a.** A list can come later.
