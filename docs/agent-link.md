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
| Agent ↔ agent mesh | Unchanged (mutual TLS with project certificates). |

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
  `denied` stop the agent for good. `server_keys` lists the keys the
  agent should pin from now on (primary first).

These checks are not only made at connect. Revoking the certificate a
link proved, rejecting its host or archiving it closes the live link at
once, on whichever replica holds it (the `agent.revoked` bus event),
and every replica re-checks the links it holds every 2 minutes
(`operations.RunLinkRecheck`): a link whose certificate is revoked or
no longer on record, or whose host is rejected or archived, is closed.
A certificate that merely expires keeps its link until the agent
reconnects.

## Host records and approval

Each enrolled agent gets its own certificate, with a fresh agent id, and
is recorded on a host row. The link gate (`pending` above) is the row's
approval: a host waits in the approval queue (Fleet, Approvals) until an
admin approves it, unless the enrollment token auto-approves or approval
is not required.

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
identity directory.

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

The install trust endpoint and install scripts report the CA to trust
only when system roots would not verify the server's certificate for the
`--external-addr` host.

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
which the Linux cron-reboot system plugin installs as an `@reboot` job:

```sh
export PLATYPUS_SERVER='host:port'; exec '/root/.platypus/agent/bin/platypus-agent' --detach
```

Nothing is downloaded at boot. Self-upgrade replaces that installed
binary only after verifying the signed release manifest and the
binary's sha256, and only with a strictly newer version (no
downgrades); a detached agent then re-executes the new binary in place.
An agent installed some other way (a systemd unit, a package) runs
from where it is installed, and an existing `reboot-command` is pointed
at that binary.

Agents installed by older releases persisted a command that
re-downloaded the latest binary with curl at every boot, with `-k` when
the install skipped TLS verification. The first start of an agent with
this release rewrites it to the local form above and removes the old
`reboot-ca.crt`; the next agent connect refreshes `/etc/cron.d`.

## Running behind a TLS-terminating proxy

1. Point the proxy at the server and let it terminate TLS with a
   publicly trusted certificate. It must pass WebSocket upgrades on
   `/api/v1/agent/link`.
2. Either keep the server's own TLS listener (the proxy re-encrypts), or
   run the server with `--listen-plain` (`PLATYPUS_LISTEN_PLAIN=1`) and
   bind `--listen` where only the proxy can reach it. In plain mode the
   Web UI and API depend on the proxy for TLS, and agent-to-agent mesh
   links to the server are unavailable.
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
