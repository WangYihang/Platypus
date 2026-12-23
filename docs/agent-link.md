# Agent link security

Agents reach the server over one HTTPS hostname. Their identity, and the
server's, no longer comes from TLS: both run a
[Noise](https://noiseprotocol.org/noise.html) handshake inside the HTTPS
connection, and everything after it is encrypted and authenticated end to
end. Any TLS-terminating reverse proxy, Kubernetes Ingress or CDN can sit
between agent and server; it sees only Noise ciphertext.

Agents installed before this change (mutual TLS) cannot connect and must
be reinstalled with a fresh install command.

## Layers

| Hop | What protects it |
| --- | --- |
| Agent ↔ proxy / server | Ordinary HTTPS. The agent trusts the system roots, plus an optional extra CA (`--tls-ca`, `--tls-ca-file`, `PLATYPUS_TLS_CA`). |
| Agent link (`GET /api/v1/agent/link`, WebSocket subprotocol `ptps-link-v3`) | `Noise_XK_25519_ChaChaPoly_SHA256`, then yamux over the Noise transport. |
| Enrollment (`POST /api/v1/agents/enroll`, `Content-Type: application/x-platypus-noise-enroll`) | `Noise_NK_25519_ChaChaPoly_SHA256` in a single request/response. |
| Upgrade downloads | Ordinary HTTPS plus the existing manifest and artifact signatures. |
| [Mesh](#the-mesh) | Unchanged (mutual TLS with project certificates). Off by default. |

### Why XK for the link

The agent knows the server's static key in advance (pinned at install), so
`XK` and `IK` both fit. `XK` was chosen because:

* the agent sends its static key and certificate in the third message,
  after the server's fresh ephemeral key has been mixed in. A recorded
  handshake therefore cannot be replayed: the replayed third message no
  longer decrypts. With `IK` the first message alone authenticates the
  agent and can be replayed to the server, which would register (and
  displace) the real agent's session before any key confirmation;
* the agent's identity gets forward secrecy against later compromise of
  the server's static key.

The extra half round trip happens once per connection.

### Why NK for enrollment

Enrollment must fit one HTTP request. `NK` encrypts the request (install
token and CSR) to the pinned server key and authenticates the response to
the agent. The agent has no static key yet; it proves nothing beyond
holding the install token. A replayed request costs one use of the token
and the replayer cannot read the response.

## Wire format

Every first handshake message is preceded by a cleartext preamble:

```
version (1 byte, currently 1)
key id  (8 bytes: SHA-256(server public key)[:8])
hostlen (1 byte)
host    (hostlen bytes: the hostname the agent dialled, lower case, no port)
```

The server picks its static key by key id and refuses hostnames it does
not answer for. The Noise prologue is
`"platypus-link/1\x00" + purpose + "\x00" + host` (purpose `link` or
`enroll`), so changing the preamble in flight, or using an enrollment
message as a link handshake, breaks the handshake.

Every Noise message on the link is framed as a 2-byte big-endian length
followed by the message. Transport messages carry at most
65535 − 16 bytes of plaintext. Nonces are implicit, so a dropped, replayed,
reordered or modified frame fails decryption and closes the link.

Link handshake payloads:

* message 3 (agent → server): JSON `{"cert": "<base64 DER>"}`, the
  agent's project certificate. The server checks that it chains to the
  project CA, has the ClientAuth EKU, is in `issued_certs` and not
  revoked, belongs to the project of the host record, and that its
  Ed25519 public key, converted to X25519, equals the agent's Noise
  static key.
* first transport message (server → agent): JSON
  `{"status": "ok|pending|rejected|denied|error", "message": "...", "server_keys": ["..."]}`.
  `pending` means the host waits for admin approval; `rejected` and
  `denied` stop the agent for good, except a refusal of the agent's own
  expired certificate, which it retries hourly (see
  [Certificate lifetime and renewal](#certificate-lifetime-and-renewal)).
  `server_keys` lists the keys the agent should pin from now on
  (primary first).

These checks are not only made at connect. Revoking the certificate a
link proved, rejecting its host or archiving it closes the live link at
once, on whichever replica holds it (the `agent.revoked` bus event),
and every replica re-checks the links it holds every 2 minutes
(`operations.RunLinkRecheck`): a link whose certificate is revoked or
no longer on record, or whose host is rejected or archived, is closed.

The same pass closes a link once the certificate it was let in with
has expired (judged by the server's clock against the `NotAfter`
recorded at handshake, logged as `link.revoked` with reason
`certificate expired`), so a link may outlive its certificate by up to
2 minutes. Only the links that proved that certificate are closed,
never the agent's others, and each replica closes its own (nothing
goes over the bus). This is routine for a long-lived link: renewal
(next section) saves a new certificate but the link keeps running on
the one of its handshake, so at that certificate's expiry the agent
loses the link, takes it as an ordinary disconnect and reconnects at
once with the renewed certificate from disk. Only an agent that failed
to renew is then refused, as an expired certificate.

## Certificate lifetime and renewal

Agent certificates last `--agent-cert-ttl` (`PLATYPUS_AGENT_CERT_TTL`,
90 days by default, at least 1 hour), counted from enrollment or
renewal; changing it affects certificates issued from then on.

Two thirds into the lifetime (plus or minus 5% at random), an agent
with a live link opens a `STREAM_TYPE_CERT_RENEW` stream. The stream
header is the whole request; the server answers with one
`CertRenewResponse` and closes the stream. The server (operation
`renew_agent_cert`, audited as `cert.renew`):

* re-checks the link's admission against the database: the serial is
  on record, issued to this agent and not revoked, and the host is not
  rejected, pending or archived (`refused` otherwise);
* takes the newest unrevoked certificate of the same agent and key as
  the one to renew (a long-lived link may still present an older one,
  even an expired one: it proves the agent and its key, nothing more);
* refuses when that certificate has expired (`refused`: strict mode, an
  expired certificate never renews) or has more than half its lifetime
  left (`too_early`, not audited), so each certificate renews once;
* issues a new certificate (reason `rotation`) for the same public key,
  in a transaction that locks the current certificate's row and checks
  it is still the newest of its key, so a concurrent revocation either
  refuses the renewal or also revokes the new certificate, and of two
  concurrent renewals one is `too_early`;
* answers `unavailable` when the PKI or the database fails.

The agent accepts the new certificate only if it is for its own key,
names the same agent and project, chains to the project CA it already
holds (which must not have changed) and expires later (checked at its
start time at the earliest, so an agent clock behind the server's does
not reject it); then it replaces `client.crt` with one atomic rename,
unless the key on disk has changed meanwhile (the host was enrolled
again), in which case it drops the certificate and stops renewing on
that link. The key never changes. The live link keeps running on the
old certificate and the next connect presents the new one (at the
latest when the server closes the link as the old certificate
expires, see above); the agent keeps renewing on that link as each new
certificate comes due. The old
certificate is not revoked; it expires on its own.

A refusal is retried 6 hours after `too_early` and an hour after
anything else, each delay capped at a quarter of the time the
certificate has left (at least a minute), logged as an error once less
than 3 days are left. A renewal stream that cannot be opened or read is
retried with a growing delay (from a minute up to an hour, capped the
same way) for as long as the link is up. An older server answers the
unknown stream with `unsupported_type`; the agent then tries again on
its next link.

The server's own certificate for the [mesh](#the-mesh) lasts 30 days whatever
`--agent-cert-ttl` says and is minted afresh at every server start.

Revocation covers the key: revoking any certificate revokes every
unrevoked certificate of the same agent and public key in the project
and closes the links proved by any of them.

### Agents enrolled by v2.0.0-rc.1

Agents enrolled with v2.0.0-rc.1 hold 30-day certificates and have no
renewal, and those that the install command started cannot upgrade
themselves. Replace them before the certificates expire, as in
[upgrading](upgrading.md#agents-of-v200-rc1). The new agent renews its
current certificate over its link like any other, and gets one of
`--agent-cert-ttl`. One that expired first must be recovered as below.

### As a systemd service

After the install command has enrolled the host, stop its agent and let
systemd start the installed binary. For an agent of root, in
`/etc/systemd/system/platypus-agent.service`:

```ini
[Unit]
Description=Platypus agent
Wants=network-online.target
After=network-online.target

[Service]
Environment=HOME=/root
ExecStart=/root/.platypus/agent/bin/platypus-agent
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
```

```bash
pkill platypus-agent
rm -f /root/.platypus/agent/reboot-command /etc/cron.d/platypus-agent
systemctl daemon-reload
systemctl enable --now platypus-agent
```

The two files are the reboot job. With it cron would start the agent too,
and of two agents with one data directory only the first runs. The agent
knows its server and identity from its data directory. For the
agent of a normal user, set `User=` and use that user's home directory in
both lines.

### As a Windows service

Run the install command in a PowerShell that was started with *Run as
administrator*. The agent enrolls, becomes the service `platypus-agent`
("Platypus agent" in `services.msc`) and starts with Windows. Without
administrator rights it runs in the window it was started in, does not come
back after a reboot, and the command says so: run a new install command as
administrator.

| | |
|---|---|
| Program | `C:\Program Files\Platypus\platypus-agent.exe` |
| Data: identity, plugins | `C:\ProgramData\Platypus\agent` |
| Log | `logs\agent.log` in the data, 10 MB and two older files; crashes in `logs\stderr.log` |
| Account | `LocalSystem` |
| When it fails | Windows starts it again after 5 seconds, twice, then after a minute each time |

Only SYSTEM and the administrators can read or change these directories, and
only they can start, stop or change the service. If
`C:\ProgramData\Platypus` exists and somebody else owns it or can write to it,
or it is a link, the installation stops.

The service runs as `LocalSystem`, as the agent on Linux runs as root: whoever
may use a terminal or run commands on the host in Platypus acts as SYSTEM
there. With a lesser account the agent could not control services, read the
security event log and the files of all users, see all processes, or replace
its own program for an upgrade.

An agent upgrades itself as on Linux. Windows cannot replace a running
program, so the old one is renamed to `platypus-agent.exe.bak` first. In the
unlikely case that the computer loses power between the two steps the program
is missing, and the service cannot start until an administrator puts it back:

```powershell
Move-Item "$env:ProgramFiles\Platypus\platypus-agent.exe.bak" "$env:ProgramFiles\Platypus\platypus-agent.exe"; Start-Service platypus-agent
```

As on Linux, the agent does not go back to the old version by itself when the
new one starts but cannot connect. The old program is the `.bak`.

To remove the service, its data and its program, as administrator:

```powershell
& "$env:ProgramFiles\Platypus\platypus-agent.exe" --service remove; Remove-Item -Recurse -Force "$env:ProgramFiles\Platypus"
```

**An agent that was started by hand** or by a scheduled task becomes a service
in the same way: stop it, and its task, then run a new install command as
administrator. The host stays the same one. The service copies its identity
from `.platypus\agent` in the profile of the user who runs the command;
plugins come from the server again. If the data is elsewhere, run the agent's
program with `--service install --data-dir <directory>`. The old directory is
not changed. Delete it once the host is online: it still has the key of the
host. An agent by hand that is not stopped first is noticed, except one from
before v2.0.0-rc.2.

### Recovering an agent whose certificate expired

An agent offline for longer than the lifetime, or enrolled by a version
without renewal (v2.0.0-rc.1, 30-day certificates), is refused at
connect. It does not exit; it logs

```
certificate expired at <time> (offline longer than its lifetime, or installed by a version without renewal); it cannot renew itself; re-run the install command from the web UI to re-enroll this host
```

and retries hourly. The agent enrolls again on its own only when it was
started by an install command (one carrying a token) and only on that
process's first connect (repeated while that enrollment cannot reach
the server); it never re-enrolls from a token it kept in memory on a
later retry. To recover:

1. Issue an install command in the web UI (Enrollment) and run it
   on the host. The agent enrolls again with a new agent id and key,
   replacing the expired identity; the old agent process notices and
   exits.
2. The new agent's host is pending and marked as conflicting with the
   old host (same machine id). Approve it with **Replace host** to keep
   the old host's id, name, tags and history (see
   [Host records and approval](#host-records-and-approval)).

## Host records and approval

Each enrolled agent gets its own certificate, with a fresh agent id, and
is recorded on a host row. The link gate (`pending` above) is the row's
approval: a host waits in the approval queue (Fleet, Approvals) until an
admin approves it, unless the enrollment token auto-approves or approval
is not required.
A waiting host is never shown or counted as online:
its agent has enrolled but may not connect.

### Online or offline

The server decides whether a host is online, and the web UI, REST and
MCP all show that answer. A host is online while it is approved, a link
of its agent is open on any replica, and the agent was heard from within
the last minute. So it is offline as soon as its last link closes, and
within a minute when the agent goes silent or the server that held the
link was killed. Open pages follow within about 3 seconds.

[Notifications](notifications.md) and the offline [alert](alerts.md) go
by the last minute alone: an agent that reconnects at once, after an
upgrade or a restart of the server, is offline for a moment on the pages
and announced nowhere.

The machine id and fingerprint an agent sends are its own claim, and any
holder of an enrollment token for the project can enroll an agent, so
they never move a host from one agent to another:

* The same agent (same agent id) reconnecting refreshes its own row,
  identity fields included, and un-archives it.
* A different agent reporting the machine id or fingerprint of a host
  bound to another agent (approved, pending, rejected or archived) gets
  a new row of its own, always `pending` (even with an auto-approving
  token), marked as conflicting with that host. The existing host, its
  agent and its approval are untouched; the conflict is logged as
  `hosts.identity_conflict`.

The approval queue and the host card show the conflict ("machine id
matches host X"). The admin decides, with `hosts:manage`:

* **Approve as a new host** (`POST /api/v1/projects/:pid/hosts/:hid/approve`):
  both hosts stay, each with its own agent; the conflict mark is cleared.
* **Replace host X** (`POST /api/v1/projects/:pid/hosts/:hid/replace`,
  body `{"replace_host_id": "<X>", "reason": "..."}`), for a machine
  that reinstalled its agent: the new agent takes over X's row, so X's
  id, name, tags, history and recordings stay with it; X is approved
  (and un-archived); the pending row is removed; every certificate of
  X's old agent is revoked and its live link closed, on whichever
  replica holds it (it cannot reconnect). The decision is
  audited as `host.replace`.
* **Reject** as for any pending host.

An agent whose link was let in before it had a host row is closed as
soon as the link's first refresh records it on a row that is not
approved.

An enrollment token's binding machine id is checked against the machine
id the agent reports, so it is no security boundary either: it keeps a
token meant for one machine from being used on another by mistake.

## Keys

The server's static key is an X25519 key generated on first start and
stored in the `server_link_keys` table, its private half sealed with the
server KEK (the same mechanism as other secrets). The server logs the
public key on start:

```
platypus-server link-key          # list keys: id, state, public key
```

Keys are written as unpadded URL-safe base64 (43 characters). The agent's
static key is its existing Ed25519 identity key, converted to X25519.

The agent stores the pinned server keys in `server_keys` and the extra TLS
CA, if any, in `tls_ca.crt`, next to its key and certificate in the active
identity directory. The address of the server is in `server` in the data
directory: an enrolled agent that is started without one uses it.

Only the agent's user can read these files. On Windows the agent gives its
data directory to SYSTEM, the administrators and its user at every start; in
a directory that holds other files too, it does so for its own files only.

## Install commands

Install commands and bundles carry the server key, so the agent can
verify the server even if a proxy in between is compromised:

* `curl -fsSL https://<server>/api/v1/install/<token> | sh` returns a
  script that sets `AGENT_SERVER_KEY` and runs
  `platypus-agent --server-key "$AGENT_SERVER_KEY"`. It uses system trust
  for the download; when the server serves a certificate that system roots
  do not trust (its default project-CA-issued certificate), the script
  also exports `PLATYPUS_TLS_CA` with that CA.
* bundle commands (`platypus-agent --server-key KEY pinst_...`) carry the
  key on the command line, so a swapped bundle cannot change it.
* hand-run agents: `GET /api/v1/install/trust` (authenticated) returns
  `{"server_key": "...", "tls_ca_pem": "..."}`; pass them as
  `--server-key` / `PLATYPUS_SERVER_KEY` and `--tls-ca` (base64 PEM) /
  `--tls-ca-file`.

Both kinds pass the install token to the agent on its command line. While that
process runs, an administrator of the host can see it there, and so can other
users on Linux; Windows writes it to the security log if it is set to log
command lines. The token works once. The service or the job that starts the
agent later does not contain it.

The install trust endpoint and install scripts report the CA to trust
only when system roots would not verify the server's certificate for the
`--external-addr` host.

### One agent per data directory

An agent locks `agent.lock` in its data directory for as long as it runs. A
second one started with the same directory, in whatever way, waits up to
five seconds for the first to exit, then says which process runs and exits
with code 1. It uses no install token and changes nothing.

So running an install command again on a host with a running agent changes
nothing. To move the host to another server, or to replace the agent by
hand, stop the running one first (`kill <pid>`, or stop its service) and run
the command again. Upgrades from the web UI need none of this. An agent
whose certificate has expired gives the lock up, so the
[recovery](#recovering-an-agent-whose-certificate-expired) works beside it.

A second agent on purpose, for another server say, needs its own
`--data-dir`.

Agents up to v2.0.0-rc.1 do not take the lock. On Linux a starting agent
looks for one in `/proc` (same user, same data directory) and refuses in the
same way. Elsewhere, and where the file system cannot lock, a second agent
starts; the server then
[notices](terminal.md#when-a-terminal-closes-by-itself).

### Binary integrity

The install script carries the sha256 of every agent binary the live
release manifest lists. It checks the downloaded binary against the one
for the host's platform (with `sha256sum`, `shasum`, `sha256` or
`openssl`; `Get-FileHash` on Windows) and deletes it without running it
on a mismatch, or when the server listed none. The digest arrives in the
script, over the same connection as the script itself. The release
signature over the manifest is not checked by the script (there is no
portable Ed25519 verifier in POSIX sh or Windows PowerShell 5.1); a
server that fetches agent binaries from the official release checks the
signed checksums before serving them.

The "skip TLS verification" install commands (`download_tls=insecure`)
turn off certificate checks for the script and the one bootstrap
download only. Anyone on the network path can then serve a script, and
with it a binary and a matching digest, of their choosing: use them only
on a network you trust, to get past a certificate the host cannot
verify. Nothing about the insecure mode is persisted.

### Reboot persistence and self-upgrade

An agent started by the install script copies its (verified) binary to
`~/.platypus/agent/bin/platypus-agent` (mode 0700) before removing the
temporary download, and writes `~/.platypus/agent/reboot-command`,
which the Linux cron-reboot system plugin installs as an `@reboot` job.
This needs Linux, an agent that runs as root, and a cron that reads
`/etc/cron.d`. On Windows the agent is [a service](#as-a-windows-service)
instead. Elsewhere the host stays offline after a reboot, and the
install command says so: install cron, or run the agent as a service, for
example from a [systemd unit](#as-a-systemd-service). The job:

```sh
export PLATYPUS_SERVER='host:port'; exec '/root/.platypus/agent/bin/platypus-agent' --detach
```

Nothing is downloaded at boot. Self-upgrade replaces that installed
binary only after verifying the signed release manifest and the
binary's sha256, and only with a strictly newer version (no
downgrades). Before it changes anything the agent starts the new binary
once, to see that it runs on this host. Then it replaces the file in one
step, keeping the old one as `.bak`, and goes on as the new binary with
the same process id. So the host comes back by itself however its agent
was started: in the background, in a terminal, by systemd or as a
container. If any step fails, the old agent stays.

Two kinds of agents are not upgraded this way, and say so without changing
anything:

* one that may not write where its binary is, such as the
  `ghcr.io/wangyihang/platypus-agent` image, which runs as a normal user.
  Start a container of the new image instead, and keep its data directory
  on a volume. A container of your own whose agent may write its binary is
  upgraded, but has the old agent again when it is created anew;
* one on Windows that is not [a service](#as-a-windows-service), as nothing
  would start the new agent. Make it a service.

An agent installed some other way (a systemd unit, a package) runs
from where it is installed, and an existing `reboot-command` is pointed
at that binary.

Agents installed by older releases persisted a command that
re-downloaded the latest binary with curl at every boot, with `-k` when
the install skipped TLS verification. The first start of an agent with
this release rewrites it to the local form above and removes the old
`reboot-ca.crt`; the next agent connect refreshes `/etc/cron.d`.

## The mesh

The mesh is a network between the server and the agents beside the links
described here. No host needs it: every agent has a link of its own to the
server, and nothing of that link goes through the mesh, so it does not reach
a host that cannot reach the server. For now only the server has a node in
it; agents do not join, whatever their `--mesh-*` options and `--peers` say.

It is off in a new deployment. While it is on, the server accepts mesh links
at `/api/v1/mesh/link` on its main port and announces itself in its local
network (mDNS, unless *LAN discovery* is off). While it is off there is
neither.

A deployment that existed before this setting keeps the mesh on after the
upgrade. To change it, set *Admin → Settings → Mesh overlay → Run the mesh*
and restart the server, with several replicas each of them. Agents need no
restart.

## Running behind a TLS-terminating proxy

1. Point the proxy at the server and let it terminate TLS with a
   publicly trusted certificate. It must pass WebSocket upgrades on
   `/api/v1/agent/link`.
2. Either keep the server's own TLS listener (the proxy re-encrypts), or
   run the server with `--listen-plain` (`PLATYPUS_LISTEN_PLAIN=1`) and
   bind `--listen` where only the proxy can reach it. In plain mode the
   Web UI and API depend on the proxy for TLS, and the
   [mesh](#the-mesh) is unavailable.
3. Set `--external-addr` to the public `host:port` agents dial. Add any
   other names agents may use with `--agent-hostname` (repeatable,
   comma-separated in `PLATYPUS_AGENT_HOSTNAMES`). The server refuses
   handshakes, and install tokens, for hostnames outside this list.
4. Generate install commands from the UI and reinstall agents.

## Rotating the server key

```
platypus-server link-key rotate   # new primary; the old key stays accepted
# wait until every agent has connected at least once
platypus-server link-key retire   # stop accepting non-primary keys
```

`rotate` and `retire` act on the database directly and take effect on the
next handshake; the running server does not need a restart. After
`rotate`, connecting agents receive the new key list in the welcome
message and pin it, and new install commands carry the new key. Agents
that do not connect between `rotate` and `retire` keep only the retired
key and must be reinstalled.

If the server key may be compromised, rotate and retire at once and
reinstall every agent.
