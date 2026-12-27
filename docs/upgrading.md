# Upgrading the server

This is about version 2. From version 1 there is no upgrade: it is a different
program, and nothing from it is taken over. [Install](install.md) version 2 as a
new one.

> **Coming from v2.0.0 or one of its release candidates?** Upgrade to v2.2.0
> first, with [the guide of that version](https://github.com/WangYihang/Platypus/blob/v2.2.0/docs/upgrading.md),
> which also says how to back up by hand and what agents of v2.0.0-rc.1 need.

What an upgrade costs depends on how the server runs:

| Deployment | What an upgrade looks like |
|---|---|
| Single binary (systemd) | A restart. Expect a few seconds of downtime. |
| Docker Compose | A container restart. Expect a few seconds of downtime, plus the image pull if you did not pull first. |
| Kubernetes, one replica | A pod restart. Expect downtime while the new pod starts and passes `/readyz`, usually 10 to 30 s. |
| Kubernetes, several replicas | A rolling update with no downtime: requests are served throughout and agents move to the replicas still running. [To v2.3.0](#from-v220-to-v230) all replicas stop first. |

The first three have downtime because only one server holds the agent
links and serves the API. Agents reconnect on their own when the server
comes back (randomized backoff, at most 20 s between attempts;
an address that does not answer is given up after 20 s), and
background jobs resume where they stopped. Only the several-replica
setup needs PostgreSQL and S3 object storage
([several replicas](deploy-kubernetes.md#several-replicas)).

Whatever the deployment:

1. Read the [changelog](../CHANGELOG.md) between your version and the
   new one, or the short [what is new](whats-new.md#before-you-upgrade).
2. [Back up the server](backup.md), with one command while it runs.
3. Upgrade one release at a time when a release says so (see
   [the two-release rule](#the-two-release-rule)).
4. After the server, [upgrade the agents](#upgrading-agents).

**Going back.** Always make the backup: a migration cannot be undone. From v2.9.0 [to v2.8.0](#from-v280-to-v290) and from v2.3.0 [to v2.2.0](#from-v220-to-v230) you need it. From v2.8.0 [to v2.7.0](#from-v270-to-v280), from v2.7.0
[to v2.6.0](#from-v260-to-v270), from v2.6.0
[to v2.5.0](#from-v250-to-v260), after its join keys are revoked, from v2.5.0
[to v2.4.0](#from-v240-to-v250), from v2.4.0 [to v2.3.0](#from-v230-to-v240) and from v2.2.0 [to v2.1.0](#from-v210-to-v220) you do not need it unless the data
is damaged: start the old version on the same database, and nothing is lost. To
go back between other versions, restore the backup. The version to start is the
one in the command (`PLATYPUS_VERSION=` of the script, the image of `docker run`,
`--version` of Helm) or, with Compose, `PLATYPUS_VERSION` in `.env`.

## With one command

For Docker Compose, in the folder of the Compose file, and for the systemd
service of `platypus-server install`, as root:

```bash
curl -fsSLO https://raw.githubusercontent.com/WangYihang/Platypus/main/scripts/upgrade.sh
sh upgrade.sh --dry-run
sh upgrade.sh
```

The first run says what would happen and changes nothing: the versions, whether
going back would lose data, where the backup goes. The second one asks, and then:

1. checks the signature of the release, and gets the new version while the old
   one runs;
2. backs up into this folder, without a password as the file stays on this
   machine ([what that means](backup.md#make-a-backup)). Delete it when everything
   works;
3. starts the new version, and waits until its migrations are done. Then it checks that this is
   the same server, by the [key that agents know it by](agent-link.md), and not one with an empty database;
4. **goes back by itself if the new version does not start, or has not the data of before.** If that one has
   changed the database so that the old version cannot use it, the script restores the
   backup. What the server stored in the minutes since then is lost, and the script says so.

Without a version, as in `sh upgrade.sh v2.2.0`, it takes the newest one.
Release candidates count only if the server runs one. `--yes` does not ask.
With Compose the script writes the version and the digest of the image into
`PLATYPUS_VERSION` in `.env`, and nothing else; with systemd it keeps the old program as
`platypus-server.old`.

It needs v2.1.0 or later as the version that runs, and access to GitHub, or
`--release-url` with a mirror and the version by name. Kubernetes has
[Helm](#kubernetes), and a container of `docker run` is
[replaced by hand](install.md).

With systemd, keep the `PLATYPUS_` settings in `/etc/platypus/platypus.env`: the script stops when
one is in a drop-in, or when the data directory is another one, as it could back up the wrong server.

**PostgreSQL:** make a dump with `pg_dump` first; the script neither makes nor restores one.

### When an upgrade fails

The script says which version runs in the end. In four cases it stops and leaves the rest
to you:

- **The new version still runs but is not ready after 30 minutes.** It may be at a
  [long migration](#migrations-that-take-long), so it is not stopped. Follow its log:
  `docker compose logs -f platypus-server` or `journalctl -fu platypus-server`.
- **The script was interrupted**, by Ctrl-C or a lost SSH connection. `docker compose ps` or
  `systemctl status platypus-server` says whether a server runs. If not, put the old
  version back as below. Over SSH, start the script in `tmux` or `screen`.
- **Neither version starts.** The log says why. With PostgreSQL restore your
  dump into an empty database and start the old version.
- **The restore fails**, for example because the disk is full. The backup is still there:
  make room and [restore it](backup.md#restore) with `--replace`.

To put the old version back by hand, set `PLATYPUS_VERSION` in `.env` to it and run
`docker compose up -d --wait`, or with systemd move `platypus-server.old` over
`platypus-server` and restart the service.

## Hearing of new versions

When a new version is out, administrators see it in the status bar and in *Admin → Server
status*, with links to what is new and to this guide. It says so when the version that runs
has a known security problem that is fixed. An administrator can hide the notice of a
version, which hides it for all of them until the next version.

For this the server asks `api.github.com` once a day for the list of releases, and `github.com`
for the signed `release.json` of a newer one. It sends nothing about itself; GitHub sees
the address the request comes from. Release candidates are named only to servers that
run one, and builds of `main` do not ask.

To switch it off, turn off *Tell administrators about new versions* (`updates.notice`) in
*Admin → Server settings*. `--release-url off` switches it off too, together with all downloads.

## What the server does on SIGTERM

Every deployment stops the server with SIGTERM (systemd, `docker
compose`, the kubelet). The server then drains instead of exiting at
once:

1. `/readyz` answers 503 straight away, so load balancers stop sending
   new requests.
2. It refuses new agent links (`503 Retry-After: 1`) and, with several
   replicas, gives up the leader role, so the background jobs move to
   another replica at once. What it does for its hosts by itself
   ends, such as collecting the inventory and installing the system
   plugins, and goes on when they connect again.
3. It hands its agents over. Each link stops taking new streams, waits
   for the open ones (an RPC, a command, a file transfer) to finish,
   then tells the agent to reconnect within 3 s (a random delay, so a
   replica's agents do not all reconnect at the same moment) and
   closes. Behind a load balancer the agent lands on another replica.
   Requests for an agent in transit wait for it to land instead of
   failing.
4. What never ends by itself is ended at once, however long the grace: terminals, remote
   desktops, SSH connections and tunnels, also those that another
   replica shows for a host of this one. They close with WebSocket code
   1012 and reason `connection_moved`, and recordings are completed. The
   tab of a terminal stays, says that the server restarted, and opens a
   new terminal once the server and the host are back.
5. In-flight HTTP requests, commands and file transfers get up to
   `--shutdown-grace` (`PLATYPUS_SHUTDOWN_GRACE`, default 20 s) to
   finish. What is still open then is cut. An upload or download in the
   browser [goes on](transfers.md#downloads-that-go-on) after the
   restart, and an archive of a folder starts again.
   Hosts of a [bulk task](hosts.md#bulk-tasks) (a command, an agent
   upgrade, a plugin install) still running then read `unknown`, and a
   retry of the task repeats them; those not started run on another
   replica, or after the restart (a command only if it was started with
   `async`).
6. It closes the sessions of all its links in the database at once,
   waits for recording summaries, leaves the cluster and exits. If it
   is killed before that, or has no time for it, the next start closes
   them.

Drain and clean-up take at most `--shutdown-grace` plus about 15 s, also
when the database is slow or something hangs: each step has its share of
the time. If the server still runs 2 s later, it logs `shutdown_forced`
and exits with code 1.
Give the process manager at least that much before it kills the server:
Compose's `stop_grace_period` is 40 s, the chart's
`terminationGracePeriodSeconds` is 45 s, and systemd's default
`TimeoutStopSec` is 90 s.

## Single binary

The [script](#with-one-command) does this for the systemd service. By hand,
[back up](backup.md) first. Then install the new release over
the old one with the script of the [quickstart](quickstart.md#1-get-the-binary):

```bash
sudo systemctl stop platypus-server
curl -fsSL https://raw.githubusercontent.com/WangYihang/Platypus/main/scripts/install.sh | sudo PLATYPUS_VERSION=<new version> sh
sudo systemctl start platypus-server
```

Migrations run at start. Agents reconnect within 20 seconds after
the server answers again. The upgrade ends open terminals; their tabs
stay, with a button for a new one.

## From v2.8.0 to v2.9.0

The [usual steps](#upgrading-the-server) are enough with one server, and [one command](#with-one-command) does them. The agents go on working as they are.

**Several replicas**: stop all of v2.8.0 before the first new one starts, or replace them soon after each other. Once a new one has started, those of v2.8.0
[are not ready any more](#the-two-release-rule), and one that restarts refuses to start.

**The database**: migration 000157 drops the agent upgrades from before v2.2.0, which no version shows any more; other data stays as it is.
Migration 000159 adds four empty columns to the sessions. Migration 000158 exchanges indexes. With 1,000 hosts and a year of data the server is ready after about a minute at most: see [how long it takes](#migrations-that-take-long).

**Back to v2.8.0**: you need the backup from before the upgrade.

## From v2.7.0 to v2.8.0

The [usual steps](#upgrading-the-server) are enough, and [one command](#with-one-command) does them. The agents go on working as they are.

**Pages that are open** stay as they are during this upgrade: load them again once. From v2.8.0 on the status bar offers it.

**`GET /api/v1/info`** has the numbers of hosts and sessions over all projects only for global administrators. For others the fields are absent.

**Look at *Admin → Server status* after the upgrade.** It now checks [more than the disk and the backup](observability.md#server-status-in-the-web-ui), so it may name
problems that were there before.

**With several replicas**, update them one after the other. An older replica says nothing of itself, so its row is *not known* until it is new.

**The database**: migration 000155 adds a column to the alert channels and two to the replicas; other data stays as it is.

**Back to v2.7.0**: start the old version on the same database, SQLite or PostgreSQL. Nothing is lost.

## From v2.6.0 to v2.7.0

The [usual steps](#upgrading-the-server) are enough, and [one command](#with-one-command) does them. The agents go on working as they are, but
[upgrade them](#upgrading-agents) after the server: [settings for plugins](plugins/USERS.md#settings-and-secrets) and
[direct copies](command-line.md#large-files-directly) need new ones. For direct copies, `platypus-cli` has to be new as well.

**Presets and install links** cannot name a secret in `plugin_specs` any more. Take such references out, and fill in the settings of the plugin on the
host. If a preset still has one, the server makes no install link with it.

**Terminals that are open** can still hold up this upgrade for 20 s, and their tabs close, as v2.6.0 is what stops. From v2.7.0 on they end at once and their tabs stay.

**Direct copies are off.** To use them, turn them on under *Admin → Server settings → Direct copies*, then under *Settings → Direct copies* of the
project. They need the port of the server open for UDP, [as from v2.5.0](#from-v240-to-v250), or STUN servers in the server settings.

**With several replicas**, update them one after the other. Until all are new, save no settings of plugins: an older replica does not send them to the
hosts that are connected to it.

**The database**: migration 000152 adds a table, and 000153 and 000154 a column each; other data stays as it is.

**Back to v2.6.0**: start the old version on the same database, SQLite or PostgreSQL. Nothing is lost. Plugins get no settings and secrets while the old
version runs, and copies go through the server. An agent that is not restarted keeps the secrets it has in memory. If that is not wanted, revoke them before you go back.
People who were [deleted](permissions.md#delete-a-user) appear in the list of users of v2.6.0, as `ada (deleted 1f3a9c2b)`. They have no password and no project: leave them as they are.

## From v2.5.0 to v2.6.0

The [usual steps](#upgrading-the-server) are enough, and [one command](#with-one-command) does them. One thing changes by itself: an install command
on a host that already has an agent, also with another data directory, adds no second host.

**[Join keys](join-key.md) are off.** To use them, turn them on in the project under *Settings → General → Join keys*. For new hosts to find the others in
their network, [hosts behind other hosts](hosts-behind-hosts.md#turn-it-on) has to be on too, for the server and the project.
[Upgrade the agents](#upgrading-agents) first: only an agent of v2.6.0 answers new hosts, and only such a program can join with a key.

**Keys outlive the person who made them**, as images depend on them. *Hosts → Enrollment → Join keys* lists all of a project. The dialogs that
remove a member, change their role or limit their hosts name the keys of that person.

**With several replicas**, update them one after the other. Make no join keys until all are new.

**The database**: migration 000151 adds a column and two tables; other data stays as it is.

**Back to v2.5.0**: revoke all join keys first, then start the old version on the same database. Hosts that have joined stay. The old version takes a key that
is not revoked for an enrollment token that needs no approval: its end and number of hosts still count, but not its allowed networks, its tags or the switch of the project.

## From v2.4.0 to v2.5.0

The [usual steps](#upgrading-the-server) are enough, and [one command](#with-one-command) does them. The agents go on working as they are, but
[upgrade them](#upgrading-agents) after the server: [SSH tools](ssh-tools.md) and STUN need new ones, and with an older one the page asks for
the folder of [dropped files](transfers.md#drag-files-in). For SSH tools, `platypus-cli` has to be new as well.

**SSH tools are on in every project.** Who has `hosts:exec` can then connect with their own `ssh`, `scp` and VS Code to hosts with a new agent, as the same
user as in a terminal. A shell is recorded as terminals are; `scp`, VS Code and commands without a terminal
[are not](ssh-tools.md#what-is-recorded-and-what-is-not). To keep them out, turn them off under *Settings → SSH tools* of the project after the server is
upgraded and before its agents are. By the API it is `PUT /api/v1/projects/{pid}/ssh_policy` with `{"enabled": false}`.

**Open the port for UDP too**, 9443 by default, in the firewall and where the port is published. Agents then ask your server for their
[public address](hosts.md#the-public-address) in place of a website. If it stays closed nothing breaks.

- **Compose**: [one command](#with-one-command) does not change your Compose file. Add a line to `ports`, then run `docker compose up -d`:

  ```yaml
      ports:
        - "9443:9443"
        - "9443:9443/udp"
  ```

- **`docker run`**: add `-p 9443:9443/udp`.
- **Helm**: set `service.stun` to `true`, if your `Service` can take TCP and UDP. An Ingress carries no UDP.
- **systemd**: only the firewall.

To have no UDP port, set [`--stun-listen=off`](configuration.md). To have no agent ask a website, turn off *Ask websites* under *Admin → Server settings →
Public address of hosts*; agents from before v2.5.0 ask them all the same.

**Behind a proxy in `--trusted-proxy`**, `egress_ip` of a host is now its own address, no longer that of the proxy. Change scripts that compare it.

**With several replicas**, update them one after the other. Until all are new, drop no files and use no SSH tools: an older replica
knows neither SSH tools nor the user whom a dropped file belongs to.

**The database**: migrations 000148 to 000150 add columns; other data stays as it is.

**Back to v2.4.0**: start the old version on the same database, SQLite or PostgreSQL. Nothing is lost. Let uploads of dropped files end before, or
cancel them: the old version would go on with them as the user of the agent. SSH tools end; what `platypus-cli ssh setup` wrote is taken out with
`platypus-cli ssh setup --remove`.

## From v2.3.0 to v2.4.0

The [usual steps](#upgrading-the-server) are enough, also as a rolling update with several replicas. The hosts stay enrolled, and their agents
reconnect by themselves. **From v2.2.0** the step [to v2.3.0](#from-v220-to-v230) counts as well: stop all replicas first.

**Old access tokens.** In the REST API, a few tokens made before v2.0.0 could do more than their permissions say. Now each token can do what it
says, and one without permissions reads only what every signed-in user may. Before the upgrade, look at *Account → Tokens*: v2.3.0 calls them older tokens
there. Add the permissions that a token needs, or revoke it.

**Gone from the API**: signing in with the secret of the first start (`POST /api/v1/auth/token`), the field `scopes_enforced` of a token and the
warning `scopes_bind`. A script that signs in like this needs an [access token](api.md#tokens). The secret still makes the first administrator.

**A disk that fills up can alert at once.** The new rule [Disk filling up](alerts.md#rules) is on in all projects. No channel sends these alerts until you
choose the rule in it. *High usage* is on in new projects only; yours keep what they have.

**The network in the past** begins with the upgrade: from then on the server keeps [through whom each host was connected](hosts.md#the-network-in-the-past). When hosts
were online is known for the time before, too. Why a host took another way is known once its agent has v2.4.0.

**Old plugins**: an agent of v2.4.0 does not run a plugin whose signature does not cover `plugin.yaml`. Only agents that came from v2.0.0-rc.1 can still have
one. The server replaces those that belong to it; one of somebody else has to be signed and installed again.

**The database**: migration 000147 adds columns to the table of sessions.

**Back to v2.3.0**: start it on the same database. The old tokens can then do as much as before.

## From v2.2.0 to v2.3.0

The [usual steps](#upgrading-the-server) are enough with one server, and [one command](#with-one-command) does them. The agents go on working as they are.

**The Feishu bot of the server is gone.** If you set `--feishu-webhook`, that group gets no message about hosts after the upgrade until you
[add a channel for all projects](notifications.md#move-to-a-channel) with the same address. This is done once, by hand, in the web UI. The other old
settings of the bot do nothing either. The server starts with them, and its log and *Admin → Server channels* name them until you remove them.

**Did the address of the server change**, such as the name of a Cloudflare quick tunnel, and are all hosts offline? Upgrade the server first, then
[give the hosts the new address](agent-link.md#the-server-gets-a-new-address): one install command on each host replaces an agent of v2.2.0 or older that such a
command started on Linux. One that a service or container starts needs the new address in `PLATYPUS_SERVER` once, by hand; the command says so. With v2.3.0 agents this
is not needed again if the server has a second address.

**Several replicas: this is not a rolling upgrade.** The migrations [remove what v2.2.0 uses](#the-two-release-rule), so its replicas are not ready
any more once the first new one has started. Make a dump, stop all replicas, then upgrade as usual:

```bash
kubectl -n platypus scale statefulset/platypus --replicas=0
kubectl -n platypus get pods --watch   # until none of the server is left
```

`helm upgrade` starts them again. With Argo CD, pause the Application first. A replica of v2.2.0 that still runs answers `/readyz` with 503 and
`schema needs a server that knows version 144`, also in its log: stop it. The agents reconnect by themselves.

**Alert channels**: the time zone of the weekly summary is now that of the channel, for all times in its messages; the one you chose is kept. In the API it is
`time_zone` of the channel; `weekly_summary.time_zone` is refused. Channels that tell of hosts online and offline now [say more about them](alerts.md#hosts-online-and-offline),
without IP addresses, names of people and notes. To switch this on in a channel also needs `hosts:read` and `inventory:read`.

**The log of a plugin** needs `hosts:logs`; `plugins:read` no longer gives it. Give it to access tokens and roles of your own that read this log. The
built-in roles have both or neither.

**The database**: migrations 000141 to 000146 add tables and columns, build the table of channels anew and remove that of the bot.

**Back to v2.2.0**: it refuses to start on the database. Restore the backup; what the server stored since then is lost.

## From v2.1.0 to v2.2.0

The [usual steps](#upgrading-the-server) are enough, and [one command](#with-one-command) does
them. No setting has to change. The agents go on working as they are; only
[a file to many hosts](transfers.md#one-file-to-many-hosts) and a role that names a user of the hosts need new ones.

**The Swagger UI is gone.** `/swagger/index.html` leads to the API reference under *Help*,
which needs a sign-in. In place of *Try it out*, every route has a `curl` command to copy;
it takes an [access token](api.md#tokens). Programs still read the description at `/swagger/doc.json`,
without a sign-in.

**Alert channels** stay English until you choose Chinese in the channel. The Feishu bot of the
server stays Chinese; [`--notify-language`](configuration.md) set to `en-US` makes it English.

**Webhook (JSON)**: an alert in a message can now also have the `event` `taken` or `released`, when somebody
[takes it or gives it back](alerts.md#who-works-on-an-alert). Change a program that takes everything but
`opened` for the end of an alert.

**A command that the host could not run** is an error in the API: `POST …/exec` answers 409 with the code
[`not_run`](api.md#errors), or `plugin_not_installed`. Before it was a 200 with the field `error`, which is gone. Change a
program that reads this field. A command that ends with an exit code is a 200 as before.

**Viewers see who works on a host**, on its page, because they may read the activity log. To hide it, use a role without
[`activity:read`](permissions.md).

**With several replicas**, set no [end of access](permissions.md#access-that-ends) and send no
[link to join](permissions.md#links-to-join-and-for-a-new-password) until all of them are upgraded: an older one ignores the
end without saying so, and does not know the link. Nor does it know the limit to
[some hosts](permissions.md#only-some-hosts-of-a-project): it shows such a member all of them. A user of the hosts
[in a role](permissions.md#a-user-of-the-hosts-for-a-role) it ignores as well, so that its people work as the user of the agent,
and it does not know the link to a shared terminal. The same holds after
going back to an older release, so remove those members, and take such roles from their people, before.

**The database**: migrations 000127 to 000140 add columns, tables and indexes, and the permission
`desktops:open` to the role Admin and to roles that may do everything it may; other data stays as it is. Several replicas can be updated one after the other. Set the language of a channel
and scripts for new hosts, and turn on remote desktop, only when all of them are upgraded.

**Back to v2.1.0**: start the old version on the same database, SQLite or PostgreSQL. Nothing is
lost. Until the next upgrade the old version sends all channels English messages and runs no
scripts on new hosts; hosts that you approve meanwhile get them after that upgrade. It opens no
desktops, and lists recordings of desktops as terminals that it cannot play.
If it deletes such a recording, by hand or after its retention period, the files stay
in `recordings/<id>/` of the storage, also after you upgrade again: remove them there.

## Migrations that take long

The server answers nothing until its migrations ran, `/livez` included. They
are one transaction: a server that is stopped meanwhile changes nothing and
starts from the beginning the next time.

**Migration 000102** builds five indexes of the login events again. With 1,000
hosts and a year of data it took 3 to 8 minutes on SQLite, the longer time with a cold
disk cache as after a reboot, and about 1 minute on PostgreSQL. The time
grows with the number of login events. Our Compose file and Helm chart wait
30 minutes;
with several thousand hosts on SQLite, raise `startupProbe.failureThreshold`
or `start_period` first.

**Migration 000158** exchanges some indexes. With 1,000 hosts and a year of data the server was ready after 13 seconds on
PostgreSQL and 43 to 52 on SQLite, most of them for the check of all foreign keys. On PostgreSQL other servers went on: reads
waited at most 0.8 seconds, but new commands of the shell history were stored only when it had ended. With the history of
5,000 hosts PostgreSQL needs 45 seconds for the largest index alone.

With several replicas on PostgreSQL the others go on meanwhile: pages load,
terminals and `/readyz` work and usage is stored. Most other changes, such as
new login events, wait until the migration is done; nothing fails.

## Docker Compose

The [script](#with-one-command) is the short way; by hand see
[deploy-compose: upgrading](deploy-compose.md#upgrading), which also gets the
Compose files of the new release. Pull the image first (`docker compose pull`)
to keep the restart short, then `docker compose up -d --wait`. The healthcheck
uses `/readyz`, so `--wait` returns once migrations ran and the server is ready. It allows 30 minutes for
them. If you copied an older compose file, raise its `start_period` from `30s`
to `30m`; otherwise `--wait` gives up after about 75 seconds, while the server
goes on.

## Kubernetes

See [deploy-kubernetes: upgrading](deploy-kubernetes.md#upgrading) for
the commands. With several replicas the chart sets up a rolling update
with no downtime, except [to v2.3.0](#from-v220-to-v230):

* **One pod at a time.** The StatefulSet replaces the highest ordinal
  first and waits for each new pod to be Ready before it replaces the
  next one. The PodDisruptionBudget (`maxUnavailable: 1`) keeps node
  drains to one replica at a time as well.
* **preStop.** Before SIGTERM, the pod's preStop hook sleeps
  `server.preStopDelaySeconds` (5 s; `platypus-server pre-stop`, as the
  image has no shell). Kubernetes removes a terminating pod from the
  Service endpoints at once, but kube-proxy, the Ingress controller and
  cloud load balancers take a moment to notice; the sleep covers that,
  so no new connection reaches a pod that already stopped listening.
* **Grace.** `server.shutdownGraceSeconds` (20 s) is passed as
  `PLATYPUS_SHUTDOWN_GRACE`. `terminationGracePeriodSeconds` (45 s) must
  be at least preStop + grace + 15 s; the chart refuses to render
  otherwise.
* **Readiness.** `/readyz` is probed every 5 s and two failures take the
  pod out of the endpoints, so a replica that loses its database stops
  getting requests within about 10 s. A draining pod is already out.
* **Migrations.** The first new pod runs the new migrations at start,
  inside one transaction holding a PostgreSQL advisory lock, so they run
  exactly once even if several pods start together. The old pods keep
  running on the newer schema (expand migrations only, see below) and
  stay ready.

### Canary with a partition

`rollout.partition` (default 0) is the StatefulSet's
`rollingUpdate.partition`: only pods with an ordinal at or above it are
updated. To try a release on one replica first:

```bash
helm upgrade platypus … --set rollout.partition=2   # with 3 replicas: only platypus-2
kubectl -n platypus rollout status statefulset/platypus
# watch it, then finish the rollout
helm upgrade platypus … --set rollout.partition=0
```

While the partition holds, both versions run side by side, which the
[version-skew rules](#version-skew) allow. If the canary misbehaves and
the release added only expand migrations, setting the old image back
works: the old version runs on the newer schema. A release with a
contract migration cannot be rolled back that way; restore the backup.

### Argo CD

Argo CD applies the same StatefulSet, so a sync after changing the chart
version or `image.tag` rolls the replicas the same way. Two things to
know:

* Argo CD's health check waits for the StatefulSet rollout, so the
  Application stays Progressing until the last pod is Ready.
* For a canary, commit `rollout.partition` in the Application's values,
  sync, check, then commit `0` and sync again.

See [deploy-kubernetes: Argo CD](deploy-kubernetes.md#argo-cd).

## The two-release rule

During a rolling update two server versions share one database. A
migration must therefore keep the previous version working:

* **Expand** (any release): add tables, nullable columns or columns with
  a default, indexes, triggers. The old version ignores what it does not
  know.
* **Contract** (a later release): drop or rename what the old version
  used, rebuild a table. Only once no server older than the expand
  release runs.

So a breaking schema change takes two releases: release N adds the new
shape and writes both; release N+1 (or later) removes the old shape with
a migration marked `-- platypus:contract`. Upgrading from N-1 straight to
N+1 is then not a rolling upgrade: stop all replicas of N-1, or go
through N first. The changelog says when a release contains a contract
migration.

A server checks the schema at start and in `/readyz`:

| Schema in the database | The server |
|---|---|
| Older than the binary | Migrates it (once, under the lock) and starts. |
| Same | Starts. |
| Newer, expand migrations only | Starts and stays ready: this is N-1 during a rollout. |
| Newer, with a contract migration that needs a newer server | Refuses to start (`database schema is newer than this server supports`); `/readyz` of a running one fails. |
| Of another edition | Refuses to start (`this database belongs to another edition of Platypus`): use the program of that edition. An edition takes a database of the open one, and there is no way back but the backup from before. |

A contract migration names the oldest server that may run on it:
`-- platypus:contract requires=000052 <why>` means only servers that know
migration 52 may run on the schema once it is applied. Without
`requires=` it is the contract migration's own version. Contributor
rules are in [the design note](design/postgres.md#the-expandcontract-rule-438).

## New on-disk formats

A new on-disk format (a compressed column, a new payload encoding) is
written only after every replica can read it. Each replica advertises
the formats it reads in its heartbeat row; a writer keeps the format
every replica knows until all live replicas list the new one. With
several replicas that is once the last replica of the previous release
has stopped, a few seconds after the rollout finishes; nothing needs to
be done by hand. A single server switches at once. Readers keep
accepting both formats, so rows written before the switch stay
readable.

So a canary partition can be rolled back like any expand-only release:
while an old replica runs, nothing it cannot read is written. Once the
rollout has finished, rows in the new format exist; going back to the
older release after that means restoring the backup. Formats switched
this way so far: compressed environment snapshots
([host inventory](host-inventory.md#storage-lifecycle)), and the
[second factor](hardening.md#a-second-factor): nobody can set one up while a
replica of a release without it runs. After going back to such a release, the
password alone is enough to sign in, also for users who have one. The same holds for
[access that ends](permissions.md#access-that-ends): no end can be set while such a
replica runs, and an older release ignores the ends. Before going back to one, remove
the members whose access should end.

**While you update several replicas to v2.2.0**, reset no passwords until all of them are new. An
older replica does not end the [links](permissions.md#links-to-join-and-for-a-new-password) that the
user made, nor an open link for their password, so they would go on working after the reset.

## Version skew

During a rollout, and while a canary partition holds, replicas of two
consecutive releases run together, and agents of several releases stay
connected. What each side promises:

* **Replica to replica.** The replica channel negotiates a protocol
  version per connection; an operation an older replica does not know
  is answered `unsupported_op` and the caller falls back. Bus events
  carry a version and unknown fields and topics are ignored. Tested
  with a fake older peer (`internal/cluster/skew_test.go`).
* **Access tokens.** Limit existing tokens to
  [chosen projects or addresses](api.md#tokens-for-chosen-projects) only when all replicas are
  upgraded: a connection that is already open on an older one stays unlimited.
* **Web UI and REST API.** JSON changes are additive, new fields and new
  endpoints, except for what the changelog names under *Removed*. A page
  loaded from the new replica works against the old one and the other way
  round. The full promise is in
  [Using the REST API](api.md#what-stays-stable).
* **Agents.** A server keeps accepting agents of the previous protocol
  version: `MinSupportedProtocolVersion` may trail `ProtocolVersion` by
  at most one and never rises in the same release
  (`internal/link/version.go`, held by a test). New stream types and
  messages are optional: an older agent rejects an unknown stream type
  (the drain notice included) and the server falls back: such an
  agent simply reconnects with its own backoff when its link closes.
  Upgrade the agents after the servers.

## Upgrading agents

Agents upgrade themselves from the server, one from its host page or many
with a batch ([Bulk actions → Upgrade agents](hosts.md#upgrade-agents)),
and only to a strictly newer version. A batch survives a restart of the
server and is followed under *Activity → Tasks*
([bulk tasks](hosts.md#bulk-tasks)).

### Which agents the server offers

The first of these that exists:

1. `releases/` in the bucket, with S3 [object storage](object-storage.md);
2. `releases/` in the data directory;
3. the agents in the container image;
4. those of a full build;
5. the GitHub release of the server's version.

The image has the agents for Linux, macOS and Windows on amd64 and arm64.
Those for other platforms come from the GitHub release of the same version
the first time one is needed, checked against its signature. Without access
to it (`--release-url off`, no internet) such a host is refused as an
unsupported platform, and **Enroll agent** says why.

The first two are for agents that you publish yourself, and they outlive an
upgrade. When the agents there are of a release before the server's, the
server takes the next source and logs `agent_releases_outdated` with the place
and both versions. To end the warning, delete them; with Compose:

```bash
docker run --rm -v platypus_platypus_data:/data alpine:3.22 rm -r /data/releases
```

Agents that you built with `task release:dev`, and a manifest that the server
cannot read (`agent_releases_unreadable`), are never passed over. When a server
that ran builds of `main` gets a release, delete them the same way: they win over
the agents in the image.
