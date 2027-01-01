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
| Kubernetes, several replicas | A rolling update with no downtime: requests are served throughout and agents move to the replicas still running. [To v2.8.0](#several-replicas-to-v280) and [to v2.9.0](#from-v280-to-v290) all replicas stop first. |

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

**Going back.** Always make the backup: a migration cannot be undone. From v2.9.0 [to v2.8.0](#from-v280-to-v290) and from v2.8.0 [to v2.2.0](#the-data-and-back-to-v220) you need it. From v2.2.0
[to v2.1.0](#from-v210-to-v220) you do not need it unless the data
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
   machine ([what that means](backup.md#make-a-backup)). The script ends with its place and the command that deletes it:
   run that when everything works;
3. starts the new version, and waits until its migrations are done. Then it checks that this is
   the same server, by the [key that agents know it by](agent-link.md), and not one with an empty database;
4. **goes back by itself if the new version does not start, or has not the data of before.** If that one has
   changed the database so that the old version cannot use it, the script restores the
   backup. What the server stored in the minutes since then is lost, and the script says so.

Without a version, as in `sh upgrade.sh v2.2.0`, it takes the newest one.
Release candidates count only if the server runs one. `--yes` does not ask.
The backup has no recordings of terminals and desktops, as they can be large; `--with-recordings` includes them.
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
   Hosts of a [task](hosts.md#tasks) (a command, an agent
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

## From v2.13.0 to v2.14.0

The [usual steps](#upgrading-the-server) are enough. **Your settings stay as they are**: the stricter defaults are for new servers.

What changes by itself:

- **Common passwords are refused**, such as `password1234`, the user name, or one character repeated. This is for passwords that are set from now on; those that you have go on working.
- **The shortest password** stays 8 characters on a server that has a project or a host already: a migration, 000167, writes that number into the new setting `auth.min_password_length`. It takes no time.
- ***Admin → Protections*** [shows what is off](hardening.md#the-page-protections), and leads to each setting.

What you may have to do:

- **A script that makes users or sets passwords** gets a 400 `invalid_argument` for a common password. The text says why.
- **A script that sets up new servers** needs a password of 12 characters or more. With a shorter or a common one in
  `PLATYPUS_BOOTSTRAP_ADMIN_PASSWORD` the first start stops and says so. Servers that have an administrator do not read it.
- **Recordings and the output of bulk tasks** are still kept for ever. Recordings can contain typed passwords, so
  [set a time](object-storage.md#turning-recording-off-and-retention) if you do not need them that long.
- **Who uses [`ssh`](ssh-tools.md) with Platypus** should upgrade `platypus-cli`, also on their own computer, and run it once, for example `platypus-cli status`.
  `ssh setup` passes the user in another way now, and that brings `~/.ssh/platypus_config` into the new form.
  For `ssh root@web-01`, with a user in front of the host, the server and the agent have to be v2.14.0 as well. `ssh web-01` works with older ones too.
- **Look for old backups of `upgrade.sh`** in the folder where you ran it: `platypus-v2.*.tar.gz` holds the whole database, not encrypted. The script now names them.

**With several replicas**, a replica that is not upgraded yet still takes common passwords.
It leaves [refreshes that wait](hosts.md#tasks) to the upgraded ones.

**To go back** to v2.13.0, start it on the same data. It leaves the new setting alone and asks for 8 characters again.
It does not start a refresh that waits: cancel such a task, or leave it until you upgrade again.

## From v2.11.0 to v2.13.0

The [usual steps](#upgrading-the-server) are enough, also with several replicas.

**To go back you need a [backup](backup.md) from before the upgrade, made with `--recordings`**: v2.11.0 cannot play the recordings that this version packs.
[One command](#with-one-command) makes such a backup with `sh upgrade.sh --with-recordings`.
v2.11.0 says before the upgrade that going back *is possible without a loss*. That is true for the database only, not for the recordings.

What changes by itself:

- **The database**: four migrations, 000163 to 000166. They add columns to the tables of work on hosts, of links and of known vulnerabilities, and three empty tables. They take no time. The last one also forgets when Linux hosts started, as that was the time of their enrollment; each host sends the right one when it connects again.
- **Recordings of terminals are packed**, also old ones, from a minute after the start. v2.11.0 cannot play a packed one:
  the player shows an error picture, and the downloaded file is empty or unreadable. The recording itself stays as it is.
- **Plugin call arguments are now checked by the server.** Upgrade soon if any of your own roles or tokens hold `rpc:invoke` without `hosts:exec`. With several replicas, the check holds once all of them are new.
- **A new password** on the account page now revokes the access tokens and links of the user, unless they choose to keep them. The API does it only with `"revoke_tokens": true`, as before.
- **[Install commands](agent-link.md#when-the-certificate-is-not-checked) check the certificate of the server.** Those handed out before keep working.

What you may have to do:

- **System plugins signed with a key of your own** ([`--system-plugins-custom-key`](plugins/SECURITY.md)) need agents built with the same key.
  A new agent takes a system plugin only if it is signed with the key that is built into the agent, and otherwise refuses it with `reserved_id_untrusted_signer`. Upgrade
  the hosts to an agent of your own build. Without this option nothing changes.
- **A script that signs in with a password** and makes a token, or gives somebody access, sends [one more header](#scripts-that-sign-in-with-a-password). Existing access tokens go on working, and so do the
  programs and AI clients that use them and the `platypus-cli` that you have.
- **Summaries of recordings with `gpt-4o-mini`**: OpenAI turns this model off on 14 January 2027. If you have set it yourself (`--llm-model`), change it before then, to `gpt-6-luna` for example, together with this upgrade.
  If you use the default, you need do nothing, unless `--llm-base-url` is not OpenAI: then check that your provider has `gpt-6-luna`, or name a model of its own.
- **Messages about [accounts and rights](alerts.md#accounts-and-rights)**: the upgrade turns nothing on, *Admin → Server channels* asks once.
  With several replicas, answer when all are upgraded. A new channel has these messages on, also one made through the API without `events`.
  Once a channel has them, an access token can no longer turn it off, delete it, take these events away or change its address: a script that does so gets 403 `session_required`.
- **[Passkeys](passkeys.md)** can be added once all replicas are new.
- **Then upgrade the agents and `platypus-cli`.** The agents that you have go on working. Only new ones can be set to [look only](look-only.md).
  `platypus-cli` needs the new version to [come back to a terminal](command-line.md#leave-a-terminal-and-come-back).

**With several replicas**, upgrade all of them soon after each other. While both versions run:

- A packed recording does not play when a replica with v2.11.0 answers, and `platypus-cli terminal list` may ask for a code again. Terminals that you open meanwhile work with either version.
- A new token may take a second try, and a replica that is not upgraded yet still makes tokens without asking who you are.

**A page that was open during the upgrade** shows an error at a new token, an invitation or a new member until you reload it, and asks for each new user or password.

### Going back to v2.11.0

- **Restore the [backup](backup.md)** from before the upgrade; what the server stored since then is lost. v2.11.0 also starts with the new database and says nothing, but then the packed recordings do not play.
- **Recordings** are in a backup only with `--recordings`. Without it, v2.11.0 says that the file of a
  packed one was removed. It is still there: it plays again after the next upgrade, or in v2.11.0 once you unpack it. On the disk,
  `zstd -d --rm recordings/*.cast.zst` in the data directory unpacks all.
- **Passkeys** do not work in v2.11.0: sign in with the password.
- **New agents** can stay. A host that is set to look only goes on refusing, and v2.11.0 shows these refusals as errors.

### Scripts that sign in with a password

Making a token asks who you are: with a [passkey](passkeys.md), or the password and the code of a second factor. So does
[giving somebody access](permissions.md#what-asks-who-you-are): a new user or member, an invitation, a password for somebody else, more rights.
Without the header, a script that signs in with a password gets 403 `confirmation_required`. Scripts with an access token do not change.

The answer of the sign-in has what the header needs:

```bash
login=$(curl -fsS "$URL/api/v1/auth/login" -H 'Content-Type: application/json' -d @login.json)
curl -fsS "$URL/api/v1/account/pat" -H 'Content-Type: application/json' \
  -H "Authorization: Bearer $(jq -r .session_token <<<"$login")" \
  -H "X-Platypus-Confirmation: $(jq -r .confirmation <<<"$login")" \
  -d '{"name": "nightly", "scopes": ["hosts:read"], "ttl_seconds": 3600}'
```

More than 5 minutes after the sign-in, get another one with [`POST /api/v1/account/confirm`](api.md#tokens).

## From v2.10.0 to v2.11.0

The [usual steps](#upgrading-the-server) are enough, also with several replicas.

- **The database**: one migration, 000162. It adds five columns to a small table and takes no time.
- **Open terminals end** with the upgrade, as before. Those that you open afterwards [go on without the browser](terminal.md#how-long-a-terminal-stays-open): closing the page no longer ends a shell.
- **Then upgrade the agents.** Terminals go on with the ones you have too. How full a disk is, as `df` counts it, and the login shell of `ssh` on hosts where cron starts the agent need the new ones.

## From v2.9.0 to v2.10.0

The [usual steps](#upgrading-the-server) are enough, also with several replicas. **Back up first**: it is the only way to get the single failed logins back.

- **The database**: two migrations, 000160 and 000161. They add columns and an index, about a second for a million login events.
- **Old failed logins are summed.** After the upgrade the server starts by itself to replace failed logins older than a month with
  [one row per hour](inventory/access.md#sums-of-old-failed-logins). It works in small steps, which can take some hours on a large database. This cannot be undone: only
  the backup has the single rows. If you need them, export them before the upgrade.
- **Numbers of failed logins can differ from before.** They are lower where one attempt left several lines in the logs: the timeline and *Logins* now count it once, as the alerts do. They can be
  higher on hosts that take only keys: a try with a name that has no account, and a connection that ends before the login, now count as failed logins. An alert for many failed logins can rise there for the first time.
- **The plugin directory is off.** A server admin turns it on with **Use the official directory** on the *Marketplace* page: see
  [what the server then sends](plugins/USERS.md#the-official-directory).

## From v2.8.0 to v2.9.0

The [usual steps](#upgrading-the-server) are enough with one server, and [one command](#with-one-command) does them. The hosts stay enrolled, and the agents
go on working as they are. Upgrade them [after the server](#the-agents-after-the-upgrade-to-v290): only then does the topology say how much better the new way of a host is.

**With several replicas this is not a rolling upgrade.** Stop all replicas first, [as for v2.8.0](#several-replicas-to-v280), then make the dump, and then upgrade as usual. Migration
000157 [removes a table that v2.8.0 uses](#the-two-release-rule). Once the first new replica has started, those of v2.8.0 answer `/readyz` with 503 and
`schema needs a server that knows version 157`, get no more requests, cannot delete a project, and do not start again.

**From v2.2.0** you can upgrade straight to v2.9.0: do what both sections say, this one and [the one on v2.8.0](#from-v220-to-v280). The way back is the backup.

### Work that runs during the upgrade

The stop of the old server takes up to about 22 seconds while work runs: it [waits for what can still end](#what-the-server-does-on-sigterm). What becomes of the rest, measured with an upgrade in the middle of it:

| What runs in v2.8.0 | After the upgrade |
|---|---|
| A command on many hosts | The hosts on which it runs at that moment end as `unknown`. It goes on with the others. No host got the command twice. |
| A config audit | Goes on. |
| A security scan, started on the page of a host | Broken off. Start it again. |

A host with `unknown` may have run the command. [Look at it before you retry](hosts.md#tasks).

### The agents after the upgrade to v2.9.0

[Upgrade them](#upgrading-agents) in one task, at most 500 hosts in each. The new server begins with the [hosts farthest from it](hosts.md#upgrade-agents):
a host that others go through waits until those of the same task are done. If you split hosts that go through each other over several tasks, upgrade the farthest first.

### The database, and back to v2.8.0

**The database**: migration 000156 adds an index, and 000158 exchanges others. With 1,000 hosts and a year of data the server is ready after about a minute at most: see
[how long it takes](#migrations-that-take-long). On PostgreSQL 000158 also adds the extension `pg_trgm`; if the user of the server may not create it, the log says what
to run in `psql`, one command after the other. Migration 000157 drops the list of agent upgrades from before v2.2.0, which no version shows any more. Migration 000159 adds four empty
columns to the sessions.

**Back to v2.8.0**: it refuses to start on the database. Restore the backup from before the upgrade; what the server stored since then is lost.

## From v2.2.0 to v2.8.0

The versions 2.3 to 2.7 were not released. The [usual steps](#upgrading-the-server) are enough with one server, and
[one command](#with-one-command) does them. **With several replicas, stop them all first**, see [below](#several-replicas-to-v280).

The hosts stay enrolled, and the agents go on working as they are. [Upgrade them](#upgrading-agents) after the server: [SSH tools](ssh-tools.md),
[join keys](join-key.md), [direct copies](command-line.md#large-files-directly), [settings for plugins](plugins/USERS.md#settings-and-secrets), STUN and
the reasons in [the network in the past](hosts.md#the-network-in-the-past) need new ones, and with an older one the page asks for the folder of
[dropped files](transfers.md#drag-files-in). For SSH tools and direct copies, `platypus-cli` has to be new as well.

### Before the upgrade to v2.8.0

**The Feishu bot of the server is gone.** If you set `--feishu-webhook`, that group gets no message about hosts after the upgrade until you
[add a channel for all projects](notifications.md#move-to-a-channel) with the same address. This is done once, by hand, in the web UI. The other old
settings of the bot do nothing either. The server starts with them, and its log and *Admin → Server channels* name them until you remove them.

**Old access tokens.** In the REST API, a few tokens made before v2.0.0 could do more than their permissions say. Now each token can do what it
says, and one without permissions reads only what every signed-in user may. Look at *Account → Tokens*: v2.2.0 calls them older tokens
there. Add the permissions that a token needs, or revoke it.

**Presets and install links** cannot name a secret in `plugin_specs` any more. Take such references out, and fill in the settings of the plugin on the
host. If a preset still has one, the server makes no install link with it.

**Did the address of the server change**, such as the name of a Cloudflare quick tunnel, and are all hosts offline? Upgrade the server first, then
[give the hosts the new address](agent-link.md#the-server-gets-a-new-address): one install command on each host replaces an agent of v2.2.0 or older that such a
command started on Linux. One that a service or container starts needs the new address in `PLATYPUS_SERVER` once, by hand; the command says so. With v2.8.0 agents this
is not needed again if the server has a second address. A server address with non-ASCII letters (an umlaut, say) must be given in its `xn--` (punycode) form: the install command and the handshake take ASCII host names only.

### Several replicas to v2.8.0

**This is not a rolling upgrade.** The migrations [remove what v2.2.0 uses](#the-two-release-rule), so its replicas are not ready
any more once the first new one has started. Stop all replicas, then make a dump, and then upgrade as usual. A dump made before the stop would not have
what the replicas write in between:

```bash
kubectl -n platypus scale statefulset/platypus --replicas=0
kubectl -n platypus get pods --watch   # until none of the server is left
```

`helm upgrade` starts them again. With Argo CD, pause the Application first. A replica of v2.2.0 that still runs answers `/readyz` with 503 and
`schema needs a server that knows version 144`, also in its log: stop it. The agents reconnect by themselves.

### After the upgrade to v2.8.0

**SSH tools are on in every project.** Who has `hosts:exec` can then connect with their own `ssh`, `scp` and VS Code to hosts with a new agent, as the same
user as in a terminal. A shell is recorded as terminals are; `scp`, VS Code and commands without a terminal
[are not](ssh-tools.md#what-is-recorded-and-what-is-not). To keep them out, turn them off under *Settings → SSH tools* of the project after the server is
upgraded and before its agents are. By the API it is `PUT /api/v1/projects/{pid}/ssh_policy` with `{"enabled": false}`.

**Open the port for UDP too**, 9443 by default, in the firewall and where the port is published. Agents then ask your server for their
[public address](hosts.md#the-public-address) in place of a website, and direct copies need it. If it stays closed nothing breaks.

- **Compose**: [one command](#with-one-command) does not change your Compose file. Add a line to `ports`, then run `docker compose up -d`:

  ```yaml
      ports:
        - "9443:9443"
        - "9443:9443/udp"
  ```

  With `PLATYPUS_BIND` or `PLATYPUS_PORT` in `.env`, the line is `"${PLATYPUS_BIND:-0.0.0.0}:${PLATYPUS_PORT:-9443}:9443/udp"`.

- **`docker run`**: add `-p 9443:9443/udp`.
- **Helm**: set `service.stun` to `true`, if your `Service` can take TCP and UDP. An Ingress carries no UDP.
- **systemd**: only the firewall.

To have no UDP port, set [`--stun-listen=off`](configuration.md). To have no agent ask a website, turn off *Ask websites* under *Admin → Server settings →
Public address of hosts*; agents from before v2.8.0 ask them all the same.

**Pages and terminals that are open**: load the pages again once. Terminals can still hold up this upgrade for 20 s, and their tabs close, as v2.2.0 is what stops.
From v2.8.0 on terminals end at once and their tabs stay, and the status bar offers to load the page again.

**Look at *Admin → Server status*.** It now checks [more than the backup](observability.md#server-status-in-the-web-ui), so it may name
problems that were there before.

**A disk that fills up can alert at once.** The new rule [Disk filling up](alerts.md#rules) is on in all projects. No channel sends these alerts until you
choose the rule in it. *High usage* is on in new projects only; yours keep what they have.

**Alert channels**: the time zone of the weekly summary is now that of the channel, for all times in its messages; the one you chose is kept. In the API it is
`time_zone` of the channel; `weekly_summary.time_zone` is refused. Channels that tell of hosts online and offline now [say more about them](alerts.md#hosts-online-and-offline),
without IP addresses, names of people and notes. To switch this on in a channel also needs `hosts:read` and `inventory:read`.

**Off until you turn them on**: [join keys](join-key.md), which outlive the person who made them, as images depend on them, and
[direct copies](command-line.md#large-files-directly). An install command on a host that already has an agent, also with another data directory, adds no second host.

### Scripts and the API in v2.8.0

- **Signing in with the secret of the first start** (`POST /api/v1/auth/token`) is gone, as are the field `scopes_enforced` of a token and the
  warning `scopes_bind`. Such a script needs an [access token](api.md#tokens). The secret still makes the first administrator.
- **The log of a plugin** needs `hosts:logs`; `plugins:read` no longer gives it. Give it to access tokens and roles of your own that read this log. The
  built-in roles have both or neither.
- **`GET /api/v1/info`** has the numbers of hosts and sessions over all projects only for global administrators. For others the fields are absent.
- **Install commands**: `skip_tls_verification` of the enrollment presets is gone. The server [looks at the certificate](agent-link.md#when-the-certificate-is-not-checked)
  and says in `skip_tls_verify` of a new install link whether its command skips the check.
- **Behind a proxy in `--trusted-proxy`**, `egress_ip` of a host is now its own address, no longer that of the proxy.

### The data, and back to v2.2.0

**The network in the past** begins with the upgrade: from then on the server keeps [through whom each host was connected](hosts.md#the-network-in-the-past). When hosts
were online is known for the time before, too. Why a host took another way is known once its agent has v2.8.0.

**Old plugins**: an agent of v2.8.0 does not run a plugin whose signature does not cover `plugin.yaml`. Only agents that came from v2.0.0-rc.1 can still have
one. The server replaces those that belong to it; one of somebody else has to be signed and installed again.

**The database**: migrations 000141 to 000155 add tables and columns, build the table of channels anew and remove that of the bot.

**Back to v2.2.0**: it refuses to start on the database. Restore the backup; what the server stored since then is lost, also hosts that joined since. What `platypus-cli ssh setup` wrote is
taken out with `platypus-cli ssh setup --remove`.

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
PostgreSQL and 43 to 52 on SQLite, most of them for the check of all foreign keys. With the history of
5,000 hosts PostgreSQL needs 45 seconds for the largest index alone. With 1.5 million commands and 2 GB on PostgreSQL
the server was ready after 20 seconds.

If the server is killed in the middle, PostgreSQL goes on with the statement that runs, for up to about 45 seconds. A server that is started
again waits for that: it was ready after 39 seconds, and nothing was lost.

With several replicas, all of them are stopped before the upgrade to v2.8.0 or v2.9.0, so the
service is away until the migrations are done. Only in a [rolling upgrade](#the-two-release-rule), which
a release without a contract migration allows, do the other replicas go on meanwhile: pages load,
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

The script does not touch the one `compose.yaml` of [Install](install.md#docker-compose).
If the changelog says that this file has changed, download it again afterwards
and run `docker compose up -d --wait`. Each release from v2.1.0 on has its own, at
`https://github.com/WangYihang/Platypus/releases/download/<version>/compose.yaml`.

## Kubernetes

See [deploy-kubernetes: upgrading](deploy-kubernetes.md#upgrading) for
the commands. With several replicas the chart sets up a rolling update
with no downtime, except [to v2.8.0](#several-replicas-to-v280) and [to v2.9.0](#from-v280-to-v290):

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
the members whose access should end. [Passkeys](passkeys.md) too can be added only once every
replica knows them, and an older release does not offer them.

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
([tasks](hosts.md#tasks)).

### Which agents the server offers

The first of these that exists:

1. `releases/` in the bucket, with S3 [object storage](object-storage.md);
2. `releases/` in the data directory;
3. the agents in the container image;
4. those of a full build;
5. the GitHub release of the server's version.

The server chooses when it starts. After you put the first agents into `releases/`, in the bucket or in the data
directory, restart it; with several replicas, all of them. Newer agents that you put there later are offered without a restart.

The image has the agents for Linux, macOS and Windows on amd64 and arm64.
Those for other platforms come from the GitHub release of the same version
the first time one is needed, checked against its signature. Without access
to it (`--release-url off`, no internet) such a host is refused as an
unsupported platform, and **Enroll agent** says why.

The first two are for agents that you publish yourself, and they outlive an
upgrade. When the agents there are of a release before the server's, the
server takes the next source and logs `agent_releases_outdated` with the place
and both versions. To end the warning, delete them, or put newer ones there, and restart the server. To delete them with Compose:

```bash
docker run --rm -v platypus_platypus_data:/data alpine:3.22 rm -r /data/releases
```

Agents that you built with `task release:dev`, and a manifest that the server
cannot read (`agent_releases_unreadable`), are never passed over. When a server
that ran builds of `main` gets a release, delete them the same way: they win over
the agents in the image.
