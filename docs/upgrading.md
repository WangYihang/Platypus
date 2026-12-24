# Upgrading the server

This is about version 2. From version 1 there is no upgrade: it is a different
program, and nothing from it is taken over. [Install](install.md) version 2 as a
new one.

> **Coming from v2.0.0-rc.1?** Its agents have certificates of 30 days and
> cannot renew them, and **Upgrade…** fails for those that the install
> command started. After the server, and within 30 days of a host's
> enrolment, [replace its agent with one command](#agents-of-v200-rc1).

What an upgrade costs depends on how the server runs:

| Deployment | What an upgrade looks like |
|---|---|
| Single binary (systemd) | A restart. Expect a few seconds of downtime. |
| Docker Compose | A container restart. Expect a few seconds of downtime, plus the image pull if you did not pull first. |
| Kubernetes, one replica | A pod restart. Expect downtime while the new pod starts and passes `/readyz`, usually 10 to 30 s. |
| Kubernetes, several replicas | A rolling update with no downtime: requests are served throughout and agents move to the replicas still running. |

The first three have downtime because only one server holds the agent
links and serves the API. Agents reconnect on their own when the server
comes back (randomized backoff, at most 20 s between attempts, a minute for
older agents; an address that does not answer is given up after 20 s), and
background jobs resume where they stopped. Only the several-replica
setup needs PostgreSQL and S3 object storage
([several replicas](deploy-kubernetes.md#several-replicas)).

Whatever the deployment:

1. Read the [changelog](../CHANGELOG.md) between your version and the
   new one, or the short [what is new](whats-new.md#before-you-upgrade); coming
   from v2.0.0-rc.1 or v2.0.0-rc.2, also what it links for your version.
2. [Back up](#back-up-and-restore) the data and the key.
3. Upgrade one release at a time when a release says so (see
   [the two-release rule](#the-two-release-rule)).
4. After the server, [upgrade the agents](#upgrading-agents).

**Going back.** Always make the backup: a migration cannot be undone. From
v2.0.0 [to v2.0.0-rc.3](#from-v200-rc3-to-v200), and from v2.0.0-rc.3
[to v2.0.0-rc.2](#from-v200-rc2-to-v200-rc3), you do not need it unless the data
is damaged: start the old version on the same database, and nothing is lost. To
go back between other versions, restore the backup. The version to start is the
one in the command (`PLATYPUS_VERSION=` of the script, the image of `docker run`,
`--version` of Helm), in the `image:` line of the single `compose.yaml`, or in
`.env` of the full Compose setup.

## Back up and restore

A backup has two parts:

* the data: database, recordings, TLS key, link keys. It also holds password
  hashes;
* the key `ca.kek` (KEK), which decrypts the keys of the server's CA.

Keep them in **different** places: whoever has both can decrypt every CA private
key. Without the key they are lost: the server still starts, but it refuses every
enrolled agent. Stop the server first; otherwise the copy of the database may be
broken. Each check below must print a line with `platypus.db` or `ca.kek`. The data
in a PostgreSQL database or in a bucket is not in these files: back that up there.

To restore, use the key of the same backup and the version that the backup was
made with. On a new machine, [install](install.md) that version first.

### Backup: service

`/var/lib/platypus` is only a link, and a backup of it holds only that link. The
data is in `/var/lib/private/platypus`:

```bash
sudo systemctl stop platypus-server
sudo sh -c 'umask 077 && tar czf /root/platypus-data.tar.gz -C /var/lib/private platypus'
sudo tar tzf /root/platypus-data.tar.gz | grep platypus.db
sudo cp /etc/platypus/ca.kek /root/platypus-ca.kek
```

Take `/etc/platypus/platypus.env` along too if you wrote one. Then upgrade, or
start the server again with `sudo systemctl start platypus-server`. To restore:

```bash
sudo systemctl stop platypus-server
sudo mv /var/lib/private/platypus /var/lib/private/platypus.old
sudo tar xzpf /root/platypus-data.tar.gz -C /var/lib/private
sudo install -m 600 /root/platypus-ca.kek /etc/platypus/ca.kek
sudo systemctl start platypus-server
```

When all is well, delete `/var/lib/private/platypus.old`.

If you start `platypus-server` yourself, stop it and copy the folder `data`. The
key is in it, as `data/ca.kek`.

### Backup: one container

For the `docker run` command of [Install](install.md#docker). The key is in the
same volume, so this one file is the whole backup, and whoever has it has both:

```bash
docker stop platypus
docker run --rm -v platypus_data:/data:ro -v "$PWD":/backup alpine:3.22 \
  sh -c 'umask 077 && tar czf /backup/platypus-data.tar.gz -C /data . && tar tzf /backup/platypus-data.tar.gz | grep platypus.db'
```

The file belongs to root. Then upgrade, or start the server again with
`docker start platypus`. To restore:

```bash
docker rm -f platypus
docker volume rm platypus_data
docker run --rm -v platypus_data:/data -v "$PWD":/backup:ro alpine:3.22 \
  tar xzpf /backup/platypus-data.tar.gz -C /data
```

Then use the `docker run` command of Install again.

### Backup: Docker Compose

In the folder with your Compose file:

```bash
docker compose stop platypus-server
docker run --rm -v platypus_platypus_data:/data:ro -v "$PWD":/backup alpine:3.22 \
  sh -c 'umask 077 && tar czf /backup/platypus-data.tar.gz -C /data . && tar tzf /backup/platypus-data.tar.gz | grep platypus.db'
```

The files belong to root. Where the key is depends on the setup:

* **The single file `compose.yaml`** of [Install](install.md#docker-compose) keeps
  it on a volume of its own:

  ```bash
  docker run --rm -v platypus_platypus_key:/key:ro -v "$PWD":/backup alpine:3.22 \
    sh -c 'umask 077 && tar czf /backup/platypus-key.tar.gz -C /key . && tar tzf /backup/platypus-key.tar.gz | grep ca.kek'
  ```

* **The [full setup](deploy-compose.md)** has it in `secrets/ca.kek`. Copy that file.

Then upgrade, or start the server again with `docker compose up -d --wait`.

To restore the data:

```bash
docker compose down
docker volume rm platypus_platypus_data
docker compose up --no-start
docker run --rm -v platypus_platypus_data:/data -v "$PWD":/backup:ro alpine:3.22 \
  tar xzpf /backup/platypus-data.tar.gz -C /data
```

Then the key. With the single file:

```bash
docker run --rm -v platypus_platypus_key:/key -v "$PWD":/backup:ro alpine:3.22 \
  tar xzpf /backup/platypus-key.tar.gz -C /key
```

In the full setup, put it back as `secrets/ca.kek`, readable for the user 65532.
Then start the server:

```bash
docker compose up -d --wait
```

### Backup: Kubernetes

See [deploy-kubernetes: backup and restore](deploy-kubernetes.md#backup-and-restore).

## What the server does on SIGTERM

Every deployment stops the server with SIGTERM (systemd, `docker
compose`, the kubelet). The server then drains instead of exiting at
once:

1. `/readyz` answers 503 straight away, so load balancers stop sending
   new requests.
2. It refuses new agent links (`503 Retry-After: 1`) and, with several
   replicas, gives up the leader role, so the background jobs move to
   another replica at once.
3. It hands its agents over. Each link stops taking new streams, waits
   for the open ones (an RPC, a terminal, a file transfer) to finish,
   then tells the agent to reconnect within 3 s (a random delay, so a
   replica's agents do not all reconnect at the same moment) and
   closes. Behind a load balancer the agent lands on another replica.
   Requests for an agent in transit wait for it to land instead of
   failing.
4. In-flight HTTP requests and long-lived streams get up to
   `--shutdown-grace` (`PLATYPUS_SHUTDOWN_GRACE`, default 20 s) to
   finish.
5. Anything still open when the grace ends is closed with a reason. A
   terminal closes with WebSocket code 1012 and reason
   `connection_moved`, and the Web UI prints "connection moved: the
   server is restarting for an upgrade. Reopen the terminal to
   continue." Reopening it reaches the agent wherever it reconnected.
   A file transfer cut this way is marked failed with a "connection
   moved" message; start it again.
   Hosts of a [bulk task](hosts.md#bulk-tasks) (a command, an agent
   upgrade, a plugin install) still running then read `unknown`, and a
   retry of the task repeats them; those not started run on another
   replica, or after the restart (a command only if it was started with
   `async`).
6. It waits for recording summaries, leaves the cluster and exits.

Drain and clean-up take at most `--shutdown-grace` plus about 15 s.
Give the process manager at least that much before it kills the server:
Compose's `stop_grace_period` is 40 s, the chart's
`terminationGracePeriodSeconds` is 45 s, and systemd's default
`TimeoutStopSec` is 90 s.

## Single binary

[Back up](#backup-service) first. Then install the new release over the old
one with the script of the [quickstart](quickstart.md#1-get-the-binary):

```bash
sudo systemctl stop platypus-server
curl -fsSL https://raw.githubusercontent.com/WangYihang/Platypus/main/scripts/install.sh | sudo PLATYPUS_VERSION=<new version> sh
sudo systemctl start platypus-server
```

Migrations run at start. Agents reconnect within 20 seconds after
the server answers again, older ones within a minute. A terminal open during
the upgrade is closed with the "connection moved" message; reopen it.

## From v2.0.0-rc.3 to v2.0.0

The [usual steps](#upgrading-the-server) are enough: back up, replace the
server, then use **Upgrade…** on one host, and on the others when it is fine.
No setting has to change. The activity log keeps complete commands from now on:
[what is new](whats-new.md#before-you-upgrade) says who sees them.

**The database**: migration 000113 adds a column to the activity log for
complete commands, and an index to search them. It takes a moment, also with a
million activities, on SQLite and PostgreSQL. Several replicas can be updated one
after the other. Commands from before the upgrade stay short.

**Back to v2.0.0-rc.3**: start the old version on the same database, SQLite or
PostgreSQL. Nothing is lost, but the old version shows all commands shortened,
and keeps new ones only so. Agents that were upgraded stay as they are and work
with the older server. Restore the backup only if the data is damaged: what
happened since then is lost, and a host that was added since has to be installed
again.

**From v2.0.0-rc.2** you can go straight to v2.0.0. Read the next section as well.

## From v2.0.0-rc.2 to v2.0.0-rc.3

The [usual steps](#upgrading-the-server) are enough: back up, replace the
server, then use **Upgrade…** on one host, and on the others when it is fine.
No setting of Platypus has to change. If your reverse proxy sets only `X-Real-IP`,
read [hardening](hardening.md#tls) first. Look at your scripts too:
[what is new](whats-new.md#before-you-upgrade) names what they may no longer do.

**The database**: migration 000112 adds one empty column to the hosts. It
takes a moment, also with many hosts, and several replicas can be updated one
after the other.

**Back to v2.0.0-rc.2**: start the old version on the same database, SQLite or
PostgreSQL. Nothing is lost, as the new column does not disturb it. Agents
that were upgraded stay as they are and work with the older server. Restore
the backup only if the data is damaged: what happened since then is lost, and a
host that was added since has to be installed again.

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

With several replicas on PostgreSQL the others go on meanwhile: pages load,
terminals and `/readyz` work and usage is stored. Most other changes, such as
new login events, wait until the migration is done; nothing fails.

## Docker Compose

See [deploy-compose: upgrading](deploy-compose.md#upgrading). Pull the
image first (`docker compose pull`) to keep the restart short, then
`docker compose up -d --wait`. The healthcheck uses `/readyz`, so `--wait`
returns once migrations ran and the server is ready. It allows 30 minutes for
them. If you copied an older compose file, raise its `start_period` from `30s`
to `30m`; otherwise `--wait` gives up after about 75 seconds, while the server
goes on.

## Kubernetes

See [deploy-kubernetes: upgrading](deploy-kubernetes.md#upgrading) for
the commands. With several replicas the chart sets up a rolling update
with no downtime:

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
([host inventory](host-inventory.md#storage-lifecycle)).

## Version skew

During a rollout, and while a canary partition holds, replicas of two
consecutive releases run together, and agents of several releases stay
connected. What each side promises:

* **Replica to replica.** The replica channel negotiates a protocol
  version per connection; an operation an older replica does not know
  is answered `unsupported_op` and the caller falls back. Bus events
  carry a version and unknown fields and topics are ignored. Tested
  with a fake older peer (`internal/cluster/skew_test.go`).
* **Web UI and REST API.** JSON changes are additive within a major
  version: new fields and new endpoints only. A field is never removed,
  renamed or given a new meaning, so a page loaded from the new replica
  works against the old one and the other way round. A field to retire
  is deprecated first (and documented in the changelog) and removed in
  a later major version. The full promise is in
  [Using the REST API](api.md#what-stays-stable).
* **Agents.** A server keeps accepting agents of the previous protocol
  version: `MinSupportedProtocolVersion` may trail `ProtocolVersion` by
  at most one and never rises in the same release
  (`internal/link/version.go`, held by a test). New stream types and
  messages are optional: an older agent rejects an unknown stream type
  (the drain notice included) and the server falls back: such an
  agent simply reconnects with its own backoff when its link closes.
  Upgrade the agents after the servers. An agent newer than v2.0.0-rc.1
  gets no plugins from a server of v2.0.0-rc.1, as those are signed in the
  older way, and so has no terminal, files or commands there. See
  [Compatibility](https://platypus.execve.workers.dev/platforms/) for the
  versions that were tested together.

## Upgrading agents

Agents upgrade themselves from the server, one from its host page or many
with a batch ([Bulk actions → Upgrade agents](hosts.md#upgrade-agents)),
and only to a strictly newer version. A batch survives a restart of the
server and is followed under *Activity → Tasks*
([bulk tasks](hosts.md#bulk-tasks)). Do not start one while servers are
being rolled out from a release that keeps batches in memory: an old
replica does not see the batches of a new one and may upgrade the same
agent twice.

### Agents of v2.0.0-rc.1

**These need another way, and within 30 days of their enrolment.** Their
certificates last 30 days and they cannot renew them, and one that the
install command started cannot upgrade itself: it deleted its own file, so
**Upgrade…** fails with `install_failed`. On Linux and macOS, rc.1 left
a file on every host that fetches the agent of the server and starts it. End
the old agent and run that file, on the host as the user of the agent:

```bash
pkill platypus-agent; sh ~/.platypus/agent/reboot-command
```

or on many Linux hosts at once, with
[Bulk actions → Run a command](hosts.md#run-a-command). The command has to
outlive the agent that runs it:

```bash
setsid sh -c 'sleep 2; pkill platypus-agent; sleep 1; sh ~/.platypus/agent/reboot-command' >/dev/null 2>&1 &
```

Each host goes offline for some seconds and comes back as the same host, with
the new agent. From then on it renews its certificate and upgrades itself. Try
one host first. It fetches the agent the way the install command did, without
a check of the certificate if you chose that. A Linux host with cron does the
same at its next reboot. On Windows, stop the agent and run a new install
command as administrator, which makes it
[a service](agent-link.md#as-a-windows-service).

A host whose certificate has expired must be
[recovered](agent-link.md#recovering-an-agent-whose-certificate-expired).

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
and both versions. After an upgrade from v2.0.0-rc.1 with Compose that is
expected: its image put its agents into the data volume. To end the warning,
delete them:

```bash
docker run --rm -v platypus_platypus_data:/data alpine:3.22 rm -r /data/releases
```

Agents that you built with `task release:dev`, and a manifest that the server
cannot read (`agent_releases_unreadable`), are never passed over. When a server
that ran builds of `main` gets a release, delete them the same way: they win over
the agents in the image.
