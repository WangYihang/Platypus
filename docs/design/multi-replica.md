# Multiple server replicas (#425)

`platypus-server --cluster` runs the server as one replica of a
deployment. Agents and browsers may reach any replica. A request for an
agent connected to another replica is forwarded to that replica.
Revocations and live events reach every replica. One elected replica
runs the background jobs.

This page covers the design. [Kubernetes](../deploy-kubernetes.md#several-replicas)
shows how to deploy it, and [configuration](../configuration.md) lists the
flags.

* [Requirements](#requirements)
* [Replica identity and presence](#replica-identity-and-presence)
* [Wrong passwords](#wrong-passwords-505)
* [Routing requests to an agent's replica](#routing-requests-to-an-agents-replica)
* [The replica channel](#the-replica-channel)
* [Cross-replica events](#cross-replica-events)
* [Leader election and singleton work](#leader-election-and-singleton-work)
* [Bulk tasks (#533)](#bulk-tasks-533)
* [Startup cleanup and the janitor](#startup-cleanup-and-the-janitor)
* [The global write lock](#the-global-write-lock)
* [Draining and rolling upgrades (#438)](#draining-and-rolling-upgrades-438)
* [Observability](#observability)
* [Limits and caveats](#limits-and-caveats)
* [Testing](#testing)

## Requirements

Several replicas need storage they can all reach. `--cluster` refuses to
start without:

| Requirement | Why |
|---|---|
| `--database-url postgres://…` ([database](../database.md)) | All shared state lives in one database: presence, leases, tickets and every existing table. SQLite is a single-process database. |
| `--objects-backend s3` ([object storage](../object-storage.md)) | A recording written by one replica must be readable by another. The same goes for cached agent binaries and plugin artefacts. |
| `--replica-secret` (at least 32 bytes, the same on every replica; the server refuses to start with a shorter one) | It authenticates and encrypts the replica channel. It also derives the key that signs file-preview URLs, so a URL minted by one replica verifies on any other. |
| A unique `--replica-id` per replica, stable across restarts | A restarted replica reclaims the rows its previous run left behind. In Kubernetes this is the StatefulSet pod name. |
| `--replica-advertise host:port`, reachable by the other replicas | Where other replicas dial this one (in Kubernetes, the pod IP). `--replica-listen` (default `0.0.0.0:9444`, every interface) must stay off the public network: bind it to a private interface, e.g. `--replica-listen 10.0.3.7:9444`, and firewall it to the other replicas. |
| The same KEK (`--ca-kek`) on every replica | Project CA keys are sealed with it. |

Without `--cluster`, nothing changes. A single server, on SQLite or on
Postgres, keeps the in-process behaviour. The bus drops every event and
the elector always leads, so the wiring has no "if clustered" branches.
If a server without `--cluster` starts on a Postgres database that live
replicas are using, it logs `cluster_replicas_without_cluster_flag`.

## Replica identity and presence

Migration `000045_cluster_replicas` adds these tables. It is additive:
new tables, plus a nullable `replica_id` column on `terminal_recordings`
and `sessions`.

| Table | Rows |
|---|---|
| `server_replicas` | One per replica: id, boot id (random per process), advertise address, version, protocol version, draining flag, the on-disk formats it reads (`formats`, see [upgrading](../upgrading.md#new-on-disk-formats)) and `heartbeat_at`. The heartbeat runs every 2 s. A replica counts as live while its heartbeat is less than 10 s old (5 heartbeats). |
| `agent_link_presence` | One per connected agent: the replica holding the link, the link session id and `connected_at`. Written when an agent registers and removed when it disconnects. |
| `cluster_leases` | Named leases: holder (`replica-id/boot-id`), epoch and expiry. |
| `ws_tickets` | WebSocket tickets (SHA-256 of the ticket), so a ticket minted on one replica opens a socket on another. |

`core.AgentLinkService` is still the in-memory registry of the links
this replica holds. With `--cluster` it also asks the node:

* `Register` and `Unregister` write and delete the presence row.
  `Register` also publishes `agent.registered` on the bus.
* `Get`, `GetWithSessionID` and `IDs` fall back to the other replicas'
  presence. They read a snapshot of the presence rows of live replicas,
  cached for at most 2 s and dropped at once when `agent.registered`
  arrives. A miss returns a remote `link.Session`.
* `All` and `Count` stay local: the `platypus_agents_connected` gauge is
  per replica, so a sum over instances gives the fleet total.

When an agent reconnects to another replica, the `agent.registered` event
reaches the replica that held it before. That replica closes its old
link if that link was established before the new one
(`CloseIfConnectedBefore`). The time check stops a late event from
closing a newer link.

## Wrong passwords (#505)

With `--cluster` the replicas count wrong passwords together, in the
table `login_throttle`, both at sign-in and when changing the password:
the [limits](../api.md#limits) apply to the deployment, not to each
replica. A wrong password is one small transaction, before the answer; a successful sign-in
ends the count of the user name.

A sign-in answers when its session is stored. The time of the last sign-in, the end of the count
and the address that is now known are stored after the answer (`operations.Later`), so that it does not
wait for the write lock again. A server that stops waits for them. A wrong password that comes in between
still counts.

* A row's id is an HMAC with a key derived from the replica secret, so
  the table shows neither user names nor addresses. With a new secret the
  count starts again.
* Attempts whose password is still being checked, and the number of
  checks at once, count per replica.
* Each replica counts in memory too. It goes by that count while the
  database does not answer, and also by that count for a day after a
  failure was not stored.
* The table holds about 100,000 rows at most. When it is full, user names
  and addresses that have no row yet count per replica, and the log says
  `login_throttle_full`, at most once an hour.
* During a rolling upgrade, replicas of the older version still count
  for themselves.

A single server counts in memory only.

## Routing requests to an agent's replica

Almost everything the API does with an agent opens a yamux stream on its
`link.Session` (`Open`/`OpenContext`). Examples are RPCs, terminals,
file read, write, archive and scan, plugin install and calls, bulk
operations, single and fleet upgrades, and resumable job segments. A
remote session (`link.NewRemoteSession`) implements `OpenContext` by
opening an `agent.stream` on the replica channel to the replica holding
the agent. That replica opens the stream on the agent's real link,
header included, and then splices raw bytes both ways. Handlers do not
know the difference, so every stream type the server opens to an agent
is forwarded. No stream type returns a "cannot forward" error.

If the owner no longer holds the agent (`not_here`), the opener reads
presence again once and retries. If the agent is gone, the caller sees
the same "agent offline" error as on a single server.

HTTP-level forwarding is used only where state lives in the owner's
memory rather than on the agent:

| Route | Why |
|---|---|
| `GET /api/v1/projects/:pid/hosts/:hid/logs` (host log window) | The recent forwarded-log window of an agent is kept by the replica that receives its log stream. |

That request goes as-is over the channel (op `http`) and the owning
replica serves it with the same gin engine. A request that was already
forwarded is never forwarded again (`cluster.IsForwarded`).

These stay on the owning replica and need no forwarding:

* Streams the agent opens to the server, such as log forwarding.
* Things done when an agent connects: system plugin reconcile and
  waking its resumable jobs. These are partitioned by agent, so no
  singleton is needed.

## The replica channel

The channel is plain TCP on `--replica-listen`, wrapped as follows.
Its only credential is the pre-shared secret, so a replica refuses to
start with one shorter than 32 bytes, and the listener belongs on a
private interface that only the other replicas reach (the Helm chart
binds it to the pod IP, keeps it off every exposed Service and admits
only the other replicas in its NetworkPolicy).

1. Noise `NNpsk0` (`internal/link/replica.go`). The pre-shared key is
   `sha256("platypus-replica-psk/v1\0" + secret)`. A peer with a
   different secret fails the handshake, and traffic is encrypted.
   Both sides send a `hello`: replica id, protocol `min` and `max`. The
   pair uses the highest version both speak, and refuses to connect if
   there is none.
2. yamux. Each replica keeps one session per peer address.
3. Each stream starts with a request frame (u32 length + JSON:
   `op`, `agent_id`, stream type, metadata, correlation id) and a
   response frame (`ok` or an error code). After that the stream carries
   raw bytes.

Versioning, for rolling upgrades: this release speaks protocol 1, and
`MinProtoVersion` = 1. Fields are only ever added to the JSON frames.
An unknown op is answered with `unsupported_op` rather than dropping the
stream. A new op therefore never breaks a peer one release older (N-1),
as long as `MinProtoVersion` is raised only after that release is gone.
Each replica publishes its protocol version in its heartbeat row.

The channel is internal. It is never served on the public listener. The
Helm chart exposes it only through a headless Service and a
NetworkPolicy rule that admits the other replicas.

## Cross-replica events

`cluster.Bus` is PostgreSQL `LISTEN`/`NOTIFY` on channel
`platypus_cluster`. Each event is an envelope `{v, o, t, d}`: version,
origin (`replica-id/boot-id`), topic and data. A replica skips its own
events, because the publisher has already applied them. Payloads stay
under 7900 bytes (NOTIFY allows 8000), and a larger one is dropped and
counted. The listener reconnects with backoff. After every (re)connect
it runs the resync hooks, since events may have been missed while it
was down. On a single server the bus is `LocalBus` and does nothing.

| Topic | Published on | Applied with |
|---|---|---|
| `token.invalidate`, `user.invalidate`, `role.invalidate` | `TokenVerifier.Invalidate*` (#439 hooks: logout, revocation, password change, user and role changes) | `Invalidate*Local` and `NotifyHub.ForgetToken` / `ForgetUser`, which close that user's `/notify` sockets |
| `notify.publish` | `NotifyHub.Publish` | `NotifyHub.PublishRelayed`, under the same scope rules (project membership is checked on the receiving replica) |
| `setting.invalidate` | `settings.Registry.Set` / `Reset` | `Registry.InvalidateLocal` |
| `transfer.cancel` | cancelling a pending or running transfer this replica does not run | the local cancel registry |
| `resumable.wake`, `resumable.cancel` | the job runner (new or woken jobs, cancels) | `Runner.Nudge`, `Runner.AbortLocal` on the leader |
| `logfwd.level` | a project's log-forwarding level change | pushed to the agents this replica holds |
| `agent.registered` | an agent link registering | presence snapshot refresh and closing a superseded link |
| `agent.revoked` | revoking a certificate, rejecting or archiving a host (`AgentLinkService.RevokeCert` / `RevokeAgent`) | `CloseCertLocal` / `CloseAgentLocal`: the links this replica holds for that certificate or agent are closed |

On resync, every cached token and setting is dropped. They are read
again from the database on next use, so a missed revocation is never
honoured from a stale cache. The token cache TTL (30 s) is the second
line of defence if the bus is down. The ws ticket store and the
preview signer need no events: tickets live in `ws_tickets`, and
preview URLs are verified with a key derived from the shared secret.

The host-list notifier (#435) still runs on every replica. It polls the
shared database and publishes only to its own sockets (`PublishLocal`),
so events are not doubled.

## Leader election and singleton work

`cluster.Elector` holds the `leader` lease in `cluster_leases`:

* `TryAcquire` takes the lease when it is free or expired, and bumps the
  epoch.
* The leader renews every TTL/3 (TTL 10 s). Renewal succeeds only while
  the lease has not expired.
* The leader stops its tasks when a renewal fails, or when it has not
  renewed for TTL - TTL/3. That is before anyone else can acquire the
  lease, so two replicas never run the work at once while clocks agree.
* On shutdown or drain the leader releases the lease, setting its expiry
  in the past, so the next replica takes over within one retry interval
  instead of a TTL.

The elector runs these tasks:

| Task | Before |
|---|---|
| resumable job runner and schedules (#404/#432/#436) | `go resumableRunner.Run` |
| retention reaper: activity, sessions, jobs, finished bulk tasks, finished alerts | `go reaper.Run` |
| sweep of plugin builds no bulk task refers to (#533) | new |
| recording retention (#519; opt-in, off by default) | new |
| plugin index refresh | `go pluginCatalog.RefreshLoop` |
| alert rules (#467, [design](alerts.md)): evaluates new data, checks for offline hosts | new |
| hourly usage and its retention (#553, [design](host-metrics.md)) | new |
| cluster janitor | new |

On a single server the elector always leads, so these run exactly as
before.

Only the leader's runner executes segments. A job started or cancelled
on another replica is written to the database. The `resumable.wake` or
`resumable.cancel` event then makes the leader act at once instead of
on its next tick.

## Bulk tasks (#533)

A bulk command, an agent upgrade batch and a bulk plugin install or
upgrade are stored in `bulk_tasks` with a row per host in
`bulk_task_hosts` (migration 000072;
[what users see](../hosts.md#bulk-tasks)). There is no leader for them:
every replica runs hosts of any task (`operations.BulkTasks`), and the
database decides who gets a host.

* **Claim, commit, send.** A replica takes queued hosts in one write
  transaction, up to the task's `max_concurrency` over all replicas,
  marking them `running` with its `replica-id/boot-id` and a deadline.
  Only after that commit does it send. No statement moves a host back to
  `queued`, so a request reaches a host at most once per task.
* **Who runs.** The replica that took the request claims first. Every
  2 s each replica also claims queued hosts whose agent is online; hosts
  still offline a minute after a replica found them left over are
  reported `offline`.
* **Lost hosts.** Every 2 s each replica marks `unknown` the running
  hosts whose runner has no live heartbeat (10 s), is an earlier run of
  itself, or let the deadline pass (the time limit plus 40 s at most).
  An outcome stored later by a runner that was only slow replaces
  `unknown`.
* **Agent upgrades.** An agent is in one unfinished upgrade batch at a
  time: the transaction that stores a batch marks the agents queued or
  running in another one `busy`. Their progress is stored on each new
  phase and at most once a second, so any replica shows it.
* **Plugin builds.** The replica that takes the request stores the build
  in the object store under the hash of its content, then the task. The
  replica that runs a host reads it from there and checks the hash; while
  the store is away the hosts stay queued. The leader removes, hourly,
  builds older than an hour that no task refers to, which also cleans up
  after a server that stopped between the two writes.

| The server stops | The host | The request arrives |
|---|---|---|
| before the claim commits | stays queued, runs later | once |
| after the commit, before sending | `unknown` | never |
| after sending, before the reply | `unknown` | once at most |
| after the reply, before it is stored | `unknown` | once |
| after the outcome is stored | keeps its outcome | once |

* **Drain.** A draining replica claims nothing more, finishes the hosts
  it runs within the grace, and leaves the queued ones to the others. A
  synchronous caller on it keeps waiting for them. On a single server
  that call ends with the grace, which cancels the queued hosts of a
  command; those of an upgrade, a plugin install or any `async` task run
  after the restart.
* **Events.** `bulk_task_updated` goes out at most once a second per
  task and replica.
* **Rolling upgrades.** Batches still running on a replica from before
  this keep running there, and new ones do not find them since v2.2.0.
  The old replica does not find batches started on a new one, and may
  upgrade the same agent a second time.
  A replica without bulk tasks answers 404 for
  `/bulk_tasks`, and ignores `async`: it runs the command as before and
  answers 200 with the results. A replica leaves tasks of a kind it does
  not know alone. Agents need no upgrade.

Limits: a claim whose commit is in doubt on a replica that lives on
reads `running` until its deadline, then `unknown`, though nothing was
sent. A task whose last commit was in doubt may miss its
`bulk_task.end` row. Deadlines compare the replicas' clocks.

## Startup cleanup and the janitor

At startup a single server still closes every open audit row and fails
every `recording` row its previous run left. With `--cluster` it touches
only rows whose `replica_id` is its own id, or belongs to a replica with
no live heartbeat (`MarkAbandonedReclaimable`,
`StampReclaimableAuditRowsClosed`). Restarting one replica therefore
never fails a recording that another replica is still writing.

The janitor runs on the leader once every liveness period (10 s). It:

* drops the presence rows of dead replicas, so their agents stop
  resolving and reconnect elsewhere;
* fails the recordings and closes the session audit rows of dead
  replicas;
* deletes expired ws tickets and wrong passwords that no longer count,
  and the heartbeat rows of replicas dead for more than an hour.

Rows with a NULL `replica_id` are written by a single server or a build
from before this change. The janitor never touches them; the startup
sweep of a single server still does.

## The global write lock

On Postgres every write transaction takes
`pg_advisory_xact_lock(0x706c6174)` ([postgres](postgres.md)). This keeps
the SQLite guarantee that write transactions are serialised. Because
the lock is database-wide, the guarantee also holds across replicas.

`BenchmarkPGWriteLock` (`internal/storage/writelock_bench_test.go`)
measures small write transactions (BEGIN, one upsert, COMMIT) from 16
concurrent writers on a 4-CPU machine:

| | 1 pool | 3 pools (3 replicas) |
|---|---|---|
| with the lock | ≈ 3,000 tx/s (331 µs) | ≈ 2,900 tx/s (345 µs) |
| without the lock | ≈ 9,600 tx/s (104 µs) | ≈ 11,000 tx/s (91 µs) |

**Decision: keep the lock.**

* Throughput does not drop as replicas are added; the lock caps the
  whole cluster at about 3,000 write *transactions* per second.
* The hot writes of a large fleet are autocommit statements, which never
  take the lock: heartbeats, `last_seen_at`, presence rows, metrics
  samples and log lines.
* Transactions are rare: token redemption, activity coalescing, the
  resumable runner's claims, lease acquisition and migrations.
* Several of those transactions are read-modify-write and rely on the
  lock, for example single-use token redemption and the latest-scan
  pointer. Narrowing the lock means auditing each one for
  `SELECT … FOR UPDATE` or a unique index. A missed one fails silently.
* The new cluster code adds one transaction per lease attempt (every
  ~3 s per replica). Presence and heartbeat writes are autocommit.

Narrow the lock only when a measured workload is limited by it, one
transaction path at a time. Re-run the benchmark to check the gain.

**Tried for v2.9.0 and left out: a lock for each host.** The login events and the command
history took a lock for their host in place of the global one, on 2, 4 or 7 connections of their own.
New hosts enrolled while people worked, on 4 CPUs shared with the load generator. The
median of the runs, for 1,000 hosts in 90 s:

| | one lock (4 runs) | 2 for hosts (2) | 4 (2) | 7 (2) |
|---|---|---|---|---|
| global lock held | 78% of the time | 45% | 46% | 52% |
| set a tag, p95 | 158 ms | 168 ms | 510 ms | 660 ms |
| run a command, p95 | 312 ms | 585 ms | 1,325 ms | 1,500 ms |
| sign in, p95 | 513 ms | 681 ms | 926 ms | 1,100 ms |

The lock was free more often, but people waited longer, and all hosts had their plugins no sooner. With
commits that take 2 ms, as on many cloud disks, it was the same: a command took 902 to 1,295 ms in
place of 314 to 358. With 5,000 hosts in 5 minutes and 2 connections, two runs each: a command 1,518 to 1,808 ms, before 486 to 549,
and all hosts had their plugins after about 414 to 445 s, before 351 to 366.

The lines in which writes wait (`InBackground` in `internal/storage/pool.go`) let people pass the hosts. Whoever
writes beside these lines passes the people. Before there were lines, a lock for each host
did help: a tag took 123 to 255 ms, and 451 to 582 without. A server
with many more CPUs than the load needs was not measured.

Taking the global lock *shared*, together with that of the host, was slower still: PostgreSQL gives a
lock in order, so one other writer waits for the longest report, and all later reports wait behind it.

## Draining and rolling upgrades (#438)

On SIGTERM `drain.State.Shutdown` (`internal/drain`) runs, in every
mode; the operator view is in [upgrading](../upgrading.md).

1. **Not ready.** The drain state flips; `/readyz` includes it and
   answers 503 at once, and `/api/v1/agent/link` answers new agent
   links `503 Retry-After: 1`.
2. **Begin.** `Node.BeginDrain` marks the heartbeat row draining and
   resigns the leader lease, so the singleton work (resumable jobs,
   janitor, …) moves at once; the elector cancels its tasks, and an
   interrupted resumable segment is retried from its last token by the
   new leader. A single server resigns its local elector. What the
   server does for its hosts by itself ends too (`drain.State.UntilBegin`):
   the refresh and the collections after a connect, relay news and
   heartbeats. Each would hold its link until the grace ends. So would
   terminals, desktops, SSH connections and tunnels, which never finish
   by themselves: they are closed now, with WebSocket code 1012 and
   reason `connection_moved`.
3. **Hand-over** (`AgentLinkService.Handover`), alongside the HTTP
   drain. The replica announces the agents it is about to drop
   (`agents.moving` with a deadline), then, staggered over 5 s and
   250 ms after the announcement, each link: `BeginMove` (new streams
   are refused with `ErrLinkMoving`, which the replica channel reports
   as `not_here`; only the next part of a download that is already
   running is let through, marked `continuing`), the end of the streams
   that another replica opened for a terminal or the like, marked
   `endless` in its request, `WaitIdle` until its open streams end or the grace
   does, `SendDrain` (a `STREAM_TYPE_LINK_DRAIN` stream carrying
   `LinkDrain{reconnect_within_ms: 3000}`), close. The agent waits a
   random delay below that before reconnecting through the load
   balancer (full-jitter backoff otherwise). An older agent rejects the
   stream type and reconnects with its own backoff.
4. **Requests follow the agent.** A stream opened to an agent in transit
   (on any replica, the draining one included: its local lookup falls
   back to the cluster while the link is moving) waits until the agent
   registers elsewhere, up to the announced deadline (at most 30 s). A
   forward that gets `not_here` or finds the owner gone does the same.
   Opening a stream is a handshake that has not reached the agent, so
   waiting and opening it elsewhere is safe. The agent counts as landed
   on its next registration anywhere, a replacement pod of the same
   name included. A replica that starts during a rollout asks the
   others which agents are in transit (`agents.moving.query`).
5. **Grace.** HTTP requests, commands and transfers get
   `--shutdown-grace`. Then the state expires: cut transfers are marked
   failed, `/notify` sockets are closed with code 1012 (the browser
   reconnects to another replica), and 2 s later the HTTP server closes
   what is left. The browser goes on with a cut upload or download, and
   starts a cut archive again.
6. The rows of the links in `sessions` are closed together, by id, as
   other replicas have rows of their own (`Service.EndSessions`):
   with one statement for each of some hundred links, rows stayed open
   on SQLite. Links that do not end leave 7 s for it.
7. The server waits for recording summaries and calls `Close`, which
   deletes its presence and heartbeat rows, so others stop routing here
   without waiting for the janitor.

Version skew: the replica channel negotiates its protocol version per
connection and answers unknown operations `unsupported_op`; bus events
ignore unknown topics and fields (`skew_test.go` uses a fake older
peer). Migrations follow the expand/contract rule, so N-1 replicas run
on the N schema during a rollout ([database](../database.md)).

The done-when is `TestRollingUpgrade` (`internal/api`): three replicas
behind a modelled load balancer, twelve agents, continuous API requests
and resumable jobs; each replica is drained, stopped and replaced in
turn, the first successor applying an expand migration. No request
fails, every agent ends online on a new replica, every job completes
without restarting, and an open terminal closes with
`connection_moved`.

Known limits:

* A live terminal does not migrate: it is closed with the moved reason
  and its tab offers a new one. A replica that is older than the marks
  of step 3 does not send them, so its terminals hold the link of a newer
  one until the grace ends, as before.
* `/notify` sockets are not waited for; they are closed when the grace
  ends and the browser reconnects.
* A replica that starts after every peer forgot a move (all peers
  restarted within the reconnect window) treats the agent as offline
  until it reconnects, a few seconds at most.

## Observability

| Metric | Meaning |
|---|---|
| `platypus_cluster_replica_info{replica}` | 1, carrying this replica's id. |
| `platypus_cluster_leader` | 1 while this replica holds the leader lease. |
| `platypus_cluster_leader_changes_total` | Leadership gained or lost. |
| `platypus_cluster_forwarded_streams_total{direction,kind,result}` | Streams (`agent_stream`) and requests (`http`) forwarded out to, or served in for, other replicas. |
| `platypus_cluster_forward_open_seconds{kind}` | Time to open a forwarded stream. |
| `platypus_cluster_bus_events_total{direction,result}` | Bus events sent and received; `dropped` counts oversized ones. |
| `platypus_cluster_replicas_live` | Replicas with a live heartbeat. |

Log lines from `internal/cluster` carry the replica id on start. Every
log line carries `hostname`, which is the pod name (the replica id) in
Kubernetes.

## Limits and caveats

* **Rate limits are per replica**, except those for
  [wrong passwords](#wrong-passwords-505). The agent RPC rate limiter and
  the one for adding project members by name (`rpc_rate.go`) keep their
  counters in memory, so N replicas allow up to N times the configured
  rate.
* **The legacy server-secret token and the bootstrap secret are per
  process.** The desktop client's single-secret token is accepted only
  by the replica that printed it. Create the first admin through one
  replica (the bootstrap flow is one-shot anyway).
* **Clock skew** between replicas must stay well below the lease TTL
  (10 s). Lease and liveness times come from each replica's clock. Run
  NTP.
* **Traces** do not yet continue across the forwarding hop. A forwarded
  call appears as two traces, one on each replica.
* **Agent-initiated streams** (log forwarding) are served by the
  replica holding the link. Their data reaches the others through the
  database, or through HTTP forwarding for the in-memory log window.

## Testing

* `internal/cluster`: forwarding, wrong-secret refusal, HTTP forwarding,
  leader failover and version negotiation, on SQLite.
* `internal/storage/cluster_test.go`: every new repository, on SQLite and
  Postgres.
* `internal/operations/bulk_runner_test.go`: bulk tasks with fake agents
  that count executions, for commands, agent upgrades and plugin
  installs: the server stopped at every point of the table above, on
  SQLite and Postgres, and two replicas claiming from one Postgres
  database.
* `internal/api/cluster_integration_test.go`
  (`TestMultiReplicaCluster`): three in-process replicas on one Postgres
  database and one MinIO bucket, each with its own pool, token cache,
  `/notify` hub, registry, channel, bus and elector. It shows that:
  * an agent connected to replica A answers an RPC through B, and a
    terminal opened through C;
  * restarting B leaves C's live recording alone and fails a dead
    replica's recording;
  * a ws ticket minted on A opens `/notify` on B, and a project event
    published on A reaches that socket;
  * a token revoked on A is rejected by B at once, even though B has it
    cached, and B's socket is closed;
  * killing the leader without a clean shutdown moves the singleton work
    to another replica within the lease TTL, and the janitor sweeps the
    dead replica's presence.
