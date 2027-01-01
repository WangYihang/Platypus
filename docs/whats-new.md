# What is new in 2.14.0

What the next release has for you, if you come from v2.13.0. Every change, with its routes and
settings, is in the [changelog](../CHANGELOG.md).

- **From v2.11.0**: read [what v2.13.0 brought](whats-new.md#before-you-upgrade-to-2130) as well. The version 2.12 was not released.
- **From v2.10.0**: read [what v2.11.0 brought](whats-new.md#before-you-upgrade-to-2110) too.
- **From v2.9.0**: read [what v2.10.0 brought](whats-new.md#before-you-upgrade-to-2100) too.
- **From v2.8.0**: read [what v2.9.0 brought](whats-new.md#before-you-upgrade-to-290) too.
- **From v2.2.0**: read [what v2.8.0 brought](whats-new.md#before-you-upgrade-to-280) too. The versions 2.3 to 2.7 were not released.
- **From v2.1.0 or older**: read
  [what v2.2.0 brought](https://github.com/WangYihang/Platypus/blob/v2.2.0/docs/whats-new.md#before-you-upgrade)
  too.
- **From version 1**: version 2 is a different program, and there is no upgrade. The
  last part of this page is for you.

## Before you upgrade

[Upgrading](upgrading.md#from-v2130-to-v2140) has the steps, and how to go back.

- **Back up first**, always. [One command](upgrading.md#with-one-command) backs up and upgrades the server; with PostgreSQL, make a dump yourself before.
- **Your settings stay as they are**, and the passwords that you have go on working. The stricter defaults are for new servers.
- **Scripts that set passwords** get an error for a common one. Scripts that set up new servers need a first password of 12 characters or more.
- **Who uses `ssh` with Platypus**: upgrade `platypus-cli` on your own computer too, and run it once. [The guide](upgrading.md#from-v2130-to-v2140) says more.
- **Look for old backups of `upgrade.sh`** in the folder where you ran it. They hold the whole database, not encrypted.

## What is new since v2.13.0

### Safer from the start

- [The setup of a new server](hardening.md#a-second-factor) offers a second factor, a passkey or an app, and to require one of everybody.
- New servers want passwords of 12 characters. No server takes the most common passwords, the user name or one character repeated.
- [*Admin → Protections*](hardening.md#the-page-protections) shows which protections are off, and leads to each.
- Before a shorter time for recordings is saved, the page says how many recordings it deletes.

### A busy server

- [A refresh waits when the server is busy](hosts.md#tasks), in place of being refused, and starts by itself. The page says so, and you can cancel it.
- Readings always leave places free for actions, so a service can be restarted however many hosts are read.

### Clients in other languages

- [A client in Java, C#, Rust, PHP or Ruby](other-languages.md) can be generated in a few minutes, and Ansible can read the hosts and tags of a project.

## Before you upgrade to 2.13.0

[Upgrading](upgrading.md#from-v2110-to-v2130) has the steps, and how to go back.

- **Back up first**, with the [recordings](upgrading.md#from-v2110-to-v2130). Recordings of terminals are packed, and v2.11.0 cannot play those, so go back only with this backup. Upgrade several replicas soon after each other.
- **Scripts that sign in with a password** and make a token, or give somebody access, [send one more header](upgrading.md#scripts-that-sign-in-with-a-password). Access tokens go on working.
- **System plugins signed with a key of your own** need [agents built with the same key](upgrading.md#from-v2110-to-v2130).
- **Then upgrade the agents and `platypus-cli`.** The agents you have go on working, but only new ones can be set to look only.

## What is new in 2.13.0, since v2.11.0

### Sign in

- [Sign in with a passkey](passkeys.md): a fingerprint, your face or the PIN of the device in place of the password and the code. It needs a domain name and a certificate that browsers trust.

### Look-only hosts

- [A host can be set to look only](look-only.md): its agent shows what is there, and refuses terminals, commands and changes, whoever asks. This can be turned off only on the host.
- Turn it on beside the install command, or on the host with `platypus-agent look-only on`. The host has a mark in the list and on its page.
- Tasks, scripts and log searches on several hosts leave these hosts out, and say how many before you start.

### Tokens, users and rights

- [A new access token asks who you are](hardening.md#a-second-factor), with a passkey, or the password and the code. So does [giving somebody else access](permissions.md#what-asks-who-you-are): a new user, an invitation, a password for somebody else, more rights. A stolen session is not enough for these any more.
- One answer is enough for 5 minutes. For administrators the page asks each time.
- A new password revokes your access tokens and links, unless you choose to keep them. The page lists them first.
- [Channels of the server can tell of accounts and rights](alerts.md#accounts-and-rights): a new administrator, a token with wide rights, an administrator who signs in from a new network, many failed sign-ins.
- *Admin → Activity* shows the activity log of the server.

### Add a host

- [The install command checks the server](agent-link.md#when-the-certificate-is-not-checked). It carries the CA of the server if it has one of its own, so a host that reaches the wrong server downloads and runs nothing.

### Fix a vulnerability

- **[Fix…](inventory/software.md#fix-a-vulnerability)** in the details of a known vulnerability updates its package on all hosts that have a repair, or on those you choose. First comes a check that installs nothing.
- Afterwards the page says for each host whether the vulnerability is gone, whether the host or which services need a restart, or why the host cannot be updated.
- A host that was updated with *Fix…* but not restarted stays in the list of vulnerabilities, marked, as it still runs the old version.

### Terminals

- [Come back to a terminal from the command line](command-line.md#leave-a-terminal-and-come-back). `platypus-cli terminal list` shows your open terminals, also those of the web UI, and `terminal attach` opens one with the screen as it is then.
- `platypus-cli terminal web-1 --keep` opens a shell that goes on when you close the window, lose the connection, or leave with Ctrl+] three times.
- The browser can take that terminal, and give it back. The recording is one, from start to end.

### Recordings

- [Recordings of terminals take much less space](object-storage.md#packed-recordings), about a fifth to a ninth. Old ones are packed over time. Playing and downloads stay as they were.

### Notifications

- [The test of a channel](alerts.md#channels) says that it is one, who sent it, and what the channel receives: hosts, other events, and alerts from which severity or by which rules. Its button opens the channels.

### Repairs

- The check of all updates on hosts with dnf did not show the packages that are replaced.
- The time a Linux host started stayed the one from its enrollment, and an alert never said that such a host was restarted.

## Before you upgrade to 2.11.0

[Upgrading](upgrading.md#from-v2100-to-v2110) has the steps, and how to go back.

- **Back up first**, always. [One command](upgrading.md#with-one-command) backs up and upgrades the server; with PostgreSQL, make a dump yourself before.
- **Until the upgrade, reload the page before you edit a file that you have opened before.** Older versions [can show it empty](#files), and saving it then overwrites the file.
- **Closing the browser no longer ends a shell.** The x, `exit`, signing out and 24 hours without a device do.
- **Then upgrade the agents.** The ones you have go on working.

## What is new in 2.11.0, since v2.10.0

### Terminals

- [A terminal goes on when the browser goes away](terminal.md#how-long-a-terminal-stays-open). After a lost connection, a reload or a closed page it comes back with the screen as it is then.
- On another device the panel has a tab for each of your open terminals. The one that you open moves there.
- [On a phone](terminal.md#on-a-phone) the keys that its keyboard lacks are under the terminal: Esc, Tab, Ctrl, Shift, Alt, the arrows and *Paste*.
- *Select text* shows what the terminal has printed as plain text, to select and copy by touch.
- [A remote desktop](remote-desktop.md) connects again by itself. If it wants a password, the page asks for it again.

### Files

- **Fixed: a text file that was opened a second time was shown empty**, and saving it overwrote the file on the host with only what had been typed since.
- Fixed: a saved file that was opened again within 30 seconds showed the text from before.
- On a phone an open file fills the screen, with *Save* always in view.
- Fixed: on an iPhone, *Delete* in the menu of a long press deleted the file that was ticked, not the one that was pressed.

### Unsaved text

- Files, forms, notes, comments and dialogs ask before they close with something typed. A tap beside a dialog with typed text does nothing.

### Smaller repairs

- The pages of a host show how full a disk is as `df` does. This needs the new agent.
- `ssh` to a host opens the login shell of the user also when cron started the agent. This needs the new agent.
- A log search that breaks off says so and can be repeated. Its text is no longer in the address of the page.
- The details of an alert no longer close on a phone when you tap into the field for a comment.
- The install script says how to install `platypus-cli` without root.

## Before you upgrade to 2.10.0

[Upgrading](upgrading.md#from-v290-to-v2100) has the steps, and how to go back.

- **Back up first**, always. [One command](upgrading.md#with-one-command) backs up and upgrades the server; with PostgreSQL, make a dump yourself before.
- **Failed logins older than a month are summed** after the upgrade, one row per hour. Do you need them one by one? Then export them first: afterwards only the backup has them.
- **Numbers of failed logins can differ from before**, and an alert for many of them can rise on a host for the first time. [Why](#failed-logins).
- **Then upgrade the agents.** The ones you have go on working.
- **The plugin directory is off** until an administrator turns it on. Before that, the server sends the website no request.

## What is new in 2.10.0, since v2.9.0

### The plugin directory

- [The official directory](plugins/USERS.md#the-official-directory) lists plugins that do not come with the server, also by other people. A server admin turns it on under *Marketplace* with **Use the official directory**.
- A person has looked at what each version may do, and Platypus signs the list. That is no promise that a plugin is harmless. Before the install you see every command, path and address that it asks for.
- The server then asks the website for the list once a day, and for the files of a plugin when you install it. The website sees the server's address, the time and the plugin.
- A version can be [withdrawn](plugins/USERS.md#withdrawn-versions). The hosts that have it are then marked, with the reason. Nothing is removed by itself.

The first two are plugins for Linux that only read:

| Plugin | Shows |
|---|---|
| [fail2ban](https://github.com/WangYihang/platypus-plugins/tree/main/fail2ban) | failed logins and bans of each jail, and the addresses banned now |
| [NVIDIA GPU](https://github.com/WangYihang/platypus-plugins/tree/main/nvidia-gpu) | use, memory, temperature and power of each card, and its processes. **Not tried on a real card yet** |

### Install a plugin with one command

- [`platypus-cli plugin install fail2ban --host web-1`](command-line.md#install-a-plugin) installs a plugin of the marketplace, or one that comes with the server. With `--tag role=web` it does so on every host with that tag.
- It shows what the plugin asks for and what becomes of each host, and installs only after `y`. `--yes` is for scripts.
- `platypus-cli plugin search` lists the plugins there are.

### Write a plugin

- **[Publish it in the directory](plugins/PUBLISHING.md)** by pull request. Your source, your releases and your key stay with you.
- **[Bring its texts in Chinese](plugins/AUTHORS.md#a-page-for-what-your-plugin-finds)**: the name and the description in `plugin.yaml`, and the headings and notes of its report. English is shown where a text is missing.
- `platypus-cli plugin new` makes a plugin that has a page in the web UI, and shows how to call each host function.

### Failed logins

- [One attempt counts once](inventory/access.md#login-timeline) in the timeline and in *Logins*, however many lines the logs have for it. Alerts did so before.
- Hosts that take only keys now also count a name without an account, and a connection that ends before the login.
- [Failed logins older than a month](inventory/access.md#sums-of-old-failed-logins) are kept as one row per hour, address, user and kind, with the number of attempts. The database of a public host grows less. Logins that worked stay one by one.

### Smaller repairs

- A security scan also reads the SSH settings, what starts by itself and the network settings again, if a problem comes from them.
- *Run all again* on the *Security* page no longer leaves a problem that has been solved.
- The task of a scan names as many problems as the page of the host.
- With several servers, a host whose agent has just gone is offline in a task, no longer a technical error.
- Two servers can start at once on an empty PostgreSQL database.
- A member whose tags match no host is told so.
- The topology no longer calls a slow connection a change.
- The retry of a deletion says how many items are left.
- Some texts that were in English in the Chinese web UI are in Chinese, such as titles of changes and descriptions of roles.

## Before you upgrade to 2.9.0

[Upgrading](upgrading.md#from-v280-to-v290) has the steps, and how to go back.

- **Back up first**, always: v2.8.0 cannot use the database afterwards, so the backup is the only way
  back. [One command](upgrading.md#with-one-command) backs up and upgrades the server; with PostgreSQL, make a dump yourself before.
- **With several replicas, stop them all first**, also before the dump. v2.9.0 cannot run beside v2.8.0.
- **The first start can take a minute** with the data of 1,000 hosts, as [indexes are exchanged](upgrading.md#migrations-that-take-long).
- **With PostgreSQL, look at the log once** after the upgrade. If it has `database.search_index_missing`, the user of the server may not create the extension
  `pg_trgm`. All works, but the search in the command history stays slow until you run in `psql`, one after the other, the commands that the log says.
- **Upgrade when little runs.** Open terminals end, and hosts on which a command runs at that moment end as *unknown*. A security scan started on the page of a host is broken off: start it again.
  [What becomes of running work](upgrading.md#work-that-runs-during-the-upgrade).
- **Do you use the API?** Some calls now answer before the work is done, such as a security scan, a host report and *Collect now*. [What to change](api.md#programs-from-before-v290).
- **Then upgrade the agents**, all in one task. The ones you have go on working. New ones say how much better the way is that a host changed to, and get their plugins compressed.

## What is new in 2.9.0, since v2.8.0

### Tasks

What takes long is now a [task](hosts.md#tasks) of the server. Start it, leave the page or close the browser, and look at the result later.

- **What is a task**: a security scan, a config audit, a [host report](host-report.md#while-it-is-made), [deleting several files](transfers.md#deleting-many-files) or a folder,
  and on one host the upgrade of the agent and the installation or update of a plugin. Until now that was mostly work on many hosts.
  *Collect now*, the check of installed files, and starting, stopping or restarting a service or container become a task when they take longer than two seconds or you leave the page.
- **Where it is**: the status bar shows what runs, and *Activity → Tasks* lists all tasks, with the host, how far each is and how it ended. Who may see only some
  hosts of a project sees only the tasks of those.
- **Stop**: a scan and a deletion stop at the next step and say how far they got. Of a task on many hosts those that have not started are left out. A command that runs cannot be stopped.
- **Retry**: possible for what failed or was offline, but not for an action on a service or container. A deletion that you stopped goes on where it stopped.
- **When the server restarts**: audits and the hosts that had not started go on afterwards, and a security scan begins again. A deletion ends, and a retry goes on exactly where it stopped. A command or an action that ran at that
  moment is *unknown*: it may have been done, and the server does not repeat it by itself.
- **After a crash of the server** a deletion has no retry. The task says how many files were deleted at least, and has a link to the folder.

### Topology

- [The topology shows why it changes](hosts.md#the-network-in-the-past): the connection that failed turns red before any host moves, and then the hosts go one after another to
  their new places. A line below says what happened, why, and where the hosts went.
- Each line has its latency, with a colour from green to red. A line that gets slower shows after 20 to 40 seconds.
- When a host changed to a better way, the reason has the latency before and after, or how many connections the hosts on the way carry.

### Many hosts

- [SQLite or PostgreSQL](performance.md#sqlite-or-postgresql): which one fits, by the number of hosts, with measurements up to 5,000.
- [PostgreSQL beside the server with Docker Compose](deploy-compose.md#postgresql), with the move from SQLite. The move takes less than half the time.
- Thousands of new hosts are ready about three times sooner. After a restart with thousands of hosts, pages open much sooner.
- Pages, sign-ins and commands wait less while many hosts connect or send their inventories.
- With PostgreSQL the search in the command history finds a rare text in milliseconds.
- Scheduled collections start one after another over half a minute. Many VMs on one machine no longer all work at the same moment.

### Hosts behind other hosts

- In networks with hundreds of hosts, a [host that carries others](hosts-behind-hosts.md#what-to-know-before) and comes back within an hour is used again within minutes, before mostly after 30 to 50.
- An [upgrade of many agents](hosts.md#upgrade-agents) begins with the hosts farthest from the server. A host that others go through waits for them, so their downloads are not cut.

### Pages and files

- Start, stop and restart of a service say when they failed, and why. Before, that was shown as done. On Linux, a service that takes longer than 10 seconds to start or stop is watched for up to a minute before the page says how it ended.
- In *Files*, you can select all files of a page, also with Ctrl+A, and a range with Shift.
- A host that was never scanned no longer shows numbers.
- Removing a host, deleting a project and syncing the plugin directory go on when you leave the page. If something is left to do on a removed host, a message says what, until you close it.
- A dialog that takes longer than 2 seconds offers *Continue in the background*. A message says how it ended.
- When the server does not answer, the page says so after 30 seconds and no longer waits for ever.

### Texts and logo

- The Chinese texts of the web UI, the messages, the reports and the guides have one formal style and one word for each thing. An alert that ended is 已结束, no longer 已恢复.
- The new logo is also the icon of the desktop app, and in PDF reports and mails.

## Before you upgrade to 2.8.0

[Upgrading](upgrading.md#from-v220-to-v280) has the steps, and how to go back.

- **Back up first**, always: v2.2.0 cannot use the database afterwards, so the backup is the only way
  back. [One command](upgrading.md#with-one-command) backs up and upgrades the server; with PostgreSQL, make a dump yourself before.
- **With several replicas, stop them all first**, also before the dump. v2.8.0 cannot run beside v2.2.0.
- **Do you use `--feishu-webhook`?** The Feishu bot of the server is gone. The server starts with the old settings and only
  warns about them, and that group gets no messages until you add a channel once, by hand, under *Admin → Server channels*.
  [The steps](notifications.md#move-to-a-channel) take a few minutes. Have the address of the bot at hand.
- **[SSH tools](ssh-tools.md) are on in every project after the upgrade.** Who may open a terminal can then also use `ssh`, `scp` and VS Code with
  the hosts whose agent is upgraded. Not all of that [is recorded](ssh-tools.md#what-is-recorded-and-what-is-not): a shell is, but `scp`, VS Code and commands
  without a terminal are not. If every session must be recorded, turn SSH tools off in the project before you upgrade its agents.
- **Open the port of the server for UDP too**, 9443 by default, so that agents learn their public address from your server and need not ask a website.
  [The steps](upgrading.md#from-v220-to-v280) take a minute. If it stays closed, hosts work as before.
- **Then upgrade the agents.** The ones you have go on working, but many things on this page need new ones. SSH tools and direct copies also need a new `platypus-cli`.
- **No desktop app to download yet.** Use the web UI, or
  [build the app](../desktop/README.md#build) from the source.

### If you have scripts or access tokens

- **Access tokens from before v2.0.0**: a few of them could do more than their permissions say, and now cannot. *Account → Tokens* of
  v2.2.0 calls them older tokens. Add the permissions they need, or revoke them.
- **Scripts that sign in with the secret of the first start** need an [access token](api.md#tokens) now.
- **Tokens and roles of your own that read the log of a plugin** need `hosts:logs` in place of `plugins:read`.
- **Scripts that set the weekly summary**: its time zone is now `time_zone` of the channel, and `weekly_summary.time_zone` is refused.
- **`GET /api/v1/info` tells the numbers of hosts and sessions only to global administrators.** For others the fields are absent. If a program of yours reads
  them, give it a token of a global administrator for all projects, or let it count the hosts of its projects.
- **A preset or an install link cannot name a secret** in `plugin_specs`: the server refuses it. Until now the reference went to the agent as text and did nothing.

### What is different without your doing

- **The rule *Disk filling up* is on in all projects**, so a disk can alert right after the upgrade. No channel sends it until you choose the rule there.
- **The rule *High usage* is on in new projects.** The projects that you have keep what they have.
- **Channels that tell of hosts online and offline say more**: usage, failed services, open alerts and what was done through
  Platypus before. IP addresses, names of people and notes are left out until you switch them on in the channel.
- **Hosts that go offline together are one message**, so it can come up to 90 seconds later. A host that goes alone is told as soon as before.
- **After a stop of the server the topology, the host list and the overview say *Reconnecting***, and *Offline* only for hosts that are not back a minute after the first one.
- **A stop or restart of the server ends terminals at once**, and remote desktops and tunnels, also with a long
  `PLATYPUS_SHUTDOWN_GRACE`. Only requests, commands and transfers [use that time](upgrading.md#what-the-server-does-on-sigterm).
- **Install commands check the certificate of the server** where hosts trust it. *Skip TLS verification* is on only where
  [the check would fail](agent-link.md#when-the-certificate-is-not-checked), and you can still change it.
- **The project overview starts with a flat map** of the area where the hosts are, or with the topology if they are all in one place.
- **The log of a host is in the panel at the bottom** of its page, no longer on the page *Logs*.
- **The server listens on UDP 9443** and tells agents the address they come from, nothing else. `--stun-listen=off` turns it off.
- **A host can show another public address than before**, or more than one, each with how it was found.
- **Behind a proxy in `--trusted-proxy`, the egress IP** of a host is its own address, no longer that of the proxy.
- **`/readyz` stays `200` when the disk of the server is full**, with the status `degraded`. If you watch it,
  [watch the status too](observability.md#health-checks).

## What is new in 2.8.0, since v2.2.0

### Your own SSH tools

- [Use `ssh`, `scp`, `rsync`, `git` and VS Code](ssh-tools.md) on your computer with every host of a project, Windows hosts too. `platypus-cli ssh setup`
  writes the hosts into your SSH configuration; then it is `ssh web-01`.
- The host needs no SSH server and no open port, and you need no key.
- You work as [the same user](ssh-tools.md#who-you-are-on-the-host) as in a terminal of Platypus, with the same permission.
- `ssh -L` reaches [the ports of the host itself](ssh-tools.md#ports-of-the-host).
- The page of a host has the commands, and shows who connected and what they ran.

### Files

- [Drag files and folders](transfers.md#drag-files-in) onto a terminal, a remote desktop or the page *Files*, up to 1,000 at once.
  On a terminal they go to the folder that the shell is in, on a desktop to the downloads folder. They belong to the user who works there.
  The page shows the folder and the user before you let go. Where it cannot be sure, it asks.
- [`platypus-cli cp` can copy a large file directly](command-line.md#large-files-directly) between your computer and a host, if that is faster than through
  the server. If the direct way breaks, the copy goes on through the server. An admin turns it on, for the server and then for a project. The server still
  decides who may copy what, and logs each copy.
- [A download in the browser goes on](transfers.md#downloads-that-go-on) after a restart or a broken connection. An archive of a folder starts again.

### Add hosts

- [See how a new host is prepared](hosts.md#a-new-host): a bar shows which parts are ready, the current step and the time left.
  A terminal or page that you open too early waits and goes on by itself. If a plugin cannot be installed, the page says why and has *Retry*.
- With a [join key](join-key.md), a new host joins its project by itself: `platypus-agent join <key>`, or the key in a file of an image. It needs no server
  address, and nobody has to approve it. It finds a host of the project in its network and enrolls through it, or uses the server's address if the key has one.
  **It is off by default.** Turn it on in each project under *Settings → General → Join keys*. For the search in the network, also turn on
  [hosts behind other hosts](hosts-behind-hosts.md#turn-it-on), for the server and the project. The hosts that answer, and the new ones, need an agent of v2.8.0.
- A join key ends after 30 days or 100 hosts, unless you choose otherwise. **Keys stay valid when the person who made them leaves.** The dialogs that remove a
  member, change their role or limit their hosts show that person's keys, so that you can revoke them.

### Hosts

- [Open hosts in tabs](hosts.md#several-hosts-at-once). Each keeps its page, its filters and its remote desktop, and shows whether the host is offline and how many
  alerts are open. Put two hosts side by side to compare them: both show the same page, and their charts have the same scale.
- [How the network changed](hosts.md#the-network-in-the-past): a bar under *Hosts → Topology* shows when hosts went offline, came back or took another
  way. Drag it to see the network at that time, play it, or read the changes in words with their reason. It tells you, for example, that 20 hosts went
  offline together because all were connected through the same one.
- [When a disk will be full](hosts.md#when-a-disk-will-be-full): *Usage* and *Disk space* say it for a disk that has grown steadily and will be full within
  14 days. The rule alerts 7 days before, and the [weekly summary](alerts.md#weekly-summary) lists these disks.
- [The log of the agent and of each plugin](observability.md#agent-log-forwarding) is beside the terminals, so you can read it while you work.
- [The timeline](host-timeline.md) says in words what was done, such as *Open terminal*.
- [The public address](hosts.md#the-public-address) comes from the connection of the agent or from your server where possible. Only if both say nothing
  does an agent ask a website, and you can turn that off.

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

### Settings and secrets for plugins

- [Fill in the settings of a plugin](plugins/USERS.md#settings-and-secrets) on the page *Plugins* of a host.
- A password or a token is a secret of the project, chosen by its name. The agent keeps the value in memory only.
- The plugin gets the value, and whoever controls the host can read it. The dialog shows which addresses the plugin may reach.
- If you replace or revoke a secret, the plugins that use it hear of it at once.

### People

- [Everybody can be deleted](permissions.md#delete-a-user), also who has made a project or sent a file. All access ends at once, and the history keeps the name, as *ada (deleted)*.
- When somebody stops the agent, or restarts or removes the host while your terminal is open, the terminal says who it was.
- The line about what a colleague does to a host says how it ended, and then goes.

### Running the server

- [*Admin → Server status* answers in one sentence](observability.md#server-status-in-the-web-ui) whether the server is well, and has a row each for the database,
  the file storage, the disks, the backup, the alert channels, the TLS certificate, security updates and the replicas. A row that is not well says since when, why, and
  what to do. What the server cannot know is *not known*, never good. The status bar of every page tells administrators how many problems there are.
- The status bar shows the version of the server, and offers to load the page again when the server was updated since. It asks first if that would close a
  terminal, stop a transfer or lose changes.
- [The server can get a new address](agent-link.md#the-server-gets-a-new-address), such as when the name of a Cloudflare quick tunnel changed. The web UI
  asks whether to use it, and an install command gives it to the hosts, which keep their records. With a second address, hosts stay connected when one is lost.
- [The server warns before its own disk is full](database.md#when-the-disk-of-the-server-is-full), and shows what takes the space.
  When it is full, hosts stay online and every page says what to do.
- **Adding many hosts at once is faster with PostgreSQL**: while up to 1,000 enrol, others can go on working.
- A stop no longer waits for open terminals, and [ends in time](upgrading.md#what-the-server-does-on-sigterm) with hundreds of hosts too. The tab of a terminal stays and
  says why it ended, and opens a new one once the server and the host are back.
- Rows of the activity log are written later if the database is busy, and
  [a metric](observability.md) counts any that are lost.

### What is gone

- The Feishu bot of the server, and signing in with the secret of the first start. That secret still makes the first administrator.
- Two settings for the life of a sign-in that had no effect since v2.0.0.
- Plugins whose signature does not cover `plugin.yaml`, on agents of v2.8.0. Only agents that came from v2.0.0-rc.1 can have one.
- The guides for v2.0.0 and its release candidates. From these, upgrade to v2.2.0 first.
- As long as version 2 is young, a minor version may remove parts of the API. [The changelog names each](api.md#what-stays-stable).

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
