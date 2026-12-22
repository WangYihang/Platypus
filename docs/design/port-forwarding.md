# Port forwarding and a SOCKS proxy through an agent (#491)

**Status: proposed.** Only step 1 is built, the agent's side
(`internal/forward`); nothing in the server uses it yet. Numbers are
proposals. The owner's decisions are at the end. An operator reaches a service in a host's network
from their own machine:

```
platypus-cli forward -L 5432:db.internal:5432 --project web --host app-1
platypus-cli forward -D 1080 --project web --host app-1
```

## What is there today

- Tunnels of v1 are gone. Left is the activity category `tunnel`.
- `docs/plugins/STREAMING_ABI.md` describes a plugin `sys-tunnel-pull` and
  its stream type. Neither is in the tree; the host functions
  `host_net_dial` and `host_net_relay` are, and no system plugin uses them.
- The link carries many streams at once, also across replicas.
- In v1 a deleted tunnel kept working (#108). Here a test ends one with
  traffic flowing.

## Where the listener is

| | On the operator's machine (`platypus-cli`) | On the server |
|---|---|---|
| New open port | One on the operator's loopback | One per tunnel on the server, which the firewall, container or Kubernetes Service must also expose |
| Who can connect | Programs on that machine | Whoever reaches the server's port |
| Who is behind a connection | The user of the tunnel, by its socket | Unknown: TCP has no user |
| Encryption to the server | The server's TLS | None, unless the program has its own |
| Several replicas | The CLI reaches any replica | The port exists on one replica; a load balancer misses it |
| Needs | A download, and TCP out to the server's normal port | Nothing on the client |

**Choice: the CLI only**, as `ssh -L` and `-D` do it. A browser cannot open
a port. For use from other machines, as #108 asked, the CLI can bind to
another address. Server listeners, if wanted later, get a switch of their
own: `127.0.0.1` unless set, a wildcard only if written out, ports from a
configured range (`20000-20099`), SOCKS only with a password, `-L` only with
a list of client addresses.

## Addresses and ports in the CLI

- `-L [bind:]port:target:port` and `-D [bind:]port`, both repeatable. The
  bind address is `127.0.0.1` by default. Port `0` takes a free one.
- The CLI prints the address it really got. A port in use is an error,
  never another port.
- An address that is not loopback, `0.0.0.0` included, also needs
  `--allow-remote`.
- `-R` (a port on the host that leads back) is not offered: it would let a
  host reach into the operator's network.

## Opening a tunnel

1. `POST /projects/:pid/tunnels` with host and mode: operation
   `open_tunnel`. It checks permission, switches, agent version and limits,
   stores a row and returns an id and a code: single use, valid for 60 s,
   stored as a hash.
2. The CLI opens `/tunnels/:id/ws` with the code. This one WebSocket is the
   tunnel: yamux runs in it, one stream for each TCP connection. If it
   ends, everything in it ends.
3. Each stream starts with the target. The server checks it, opens
   `STREAM_TYPE_TCP_CONNECT` to the agent, passes on the answer, then copies
   bytes in the pieces of `proto/v2/connect.proto`. Each side can finish
   sending on its own, as TCP allows. It says so with a mark: a stream that
   closes without one was cut, and the other side sees an error instead of
   the end of a file.

With a personal access token (`PLATYPUS_TOKEN`) the CLI makes both calls.
Without one, the web UI makes the first and shows the code; the CLI asks
for it, as other users of the machine could read an argument. The tunnel
then belongs to the browser session.

**In the agent, not in a plugin.** A plugin runs one stream per instance
and has at most 16 instances; one browser behind SOCKS opens more
connections than that. Its targets are also fixed when it is signed, while
the list here belongs to a project. So the agent has a small handler of its
own. A host's owner turns it off with `--no-forwarding`; the agent then does
not offer the feature.

## Who may

- New permission `tunnels:open`: open tunnels, end one's own, see targets.
  It is seeded to the project role `admin` only. It is not part of
  `hosts:exec`, though a shell with `ssh` or `nc` can do much the same.
- Two switches, both **off**: `tunnels.enabled` of the server
  (`admin:settings`) and one per project (`projects:settings`).
- `projects:settings` also edits the project's targets and ends any tunnel.
- A token needs `tunnels:open` written in its scopes. Older tokens whose
  scopes are empty or bind only over MCP are refused.
- **MCP: not offered.** No tool opens, lists or ends tunnels, and a test
  keeps the operations out of the tool list.

## Which targets

The project has a list, empty at first, and an empty list allows nothing.
An entry has ports and one of: a CIDR (`10.0.3.0/24:443,8000-8100`), an
exact name or `*.name` (`db.internal:5432`), or `host` for the host itself.

The agent resolves names, as only it sees the host's DNS. It then checks
the **address** it is about to dial, so a name cannot lead past the list:

1. **Always refused, whatever the list says:** link-local and cloud
   metadata (`169.254.0.0/16`, `fe80::/10`, `fd00:ec2::/32`,
   `fd20:ce::254`, `100.100.100.200`, `168.63.129.16`, `192.0.0.192`),
   multicast, broadcast and reserved ranges. Metadata services hand out the
   machine's cloud credentials.
2. **The host itself** (loopback, `0.0.0.0`, `::`, and every address of its
   own interfaces) only with a `host` entry. Databases and admin pages that
   trust loopback have no other protection.
3. Anything else needs a CIDR entry with the address, or a name entry for
   the name that was asked for.

It looks a name up once and dials the address it judged, never the name.
IPv4 written as IPv6 (mapped, or NAT64 under `64:ff9b::/96`) counts as IPv4.
Other forms that carry an IPv4 address (6to4, Teredo, `64:ff9b:1::/48`,
`::a.b.c.d`) are always refused. A zone (`%eth0`) is refused in a target and
ignored in an answer of DNS. If the agent cannot read the addresses of its
own interfaces, as on newer Android, it refuses every target. A connection
whose two ends have the same address reached the host itself and is reset,
even if no interface has that address.

The server checks what it can and sends the rules with each request; the
agent decides. The ranges are in `internal/ipranges`, together with those of
`internal/notify/webhook.go`.

**Not covered:** ways back to the host that it cannot see. If a router or
load balancer in front of it forwards a public address to it, that address
looks like any other machine; so does a NAT64 prefix of the network's own,
and a proxy among the targets. A list with narrow entries is the protection:
an entry such as `0.0.0.0/0:443` opens these ways too.

## SOCKS

SOCKS5 with CONNECT only; no BIND, no UDP. It ends in the CLI, which sends
names on unresolved. The listener asks for a user name and a password that
the CLI makes up at each start and prints as a `socks5h://` URL. Chrome
cannot send one, so `--no-auth` exists, only for a loopback address: then
every user of that machine can use the tunnel. `-L` cannot ask for a
password; on a shared machine the same holds for it, and the docs say so.

## Limits

| | Default |
|---|---|
| Open tunnels per user / per host / per server | 5 / 10 / 100 |
| Connections per tunnel / per host | 128 / 256 |
| New connections per tunnel | 50 a second, which also slows a port scan |
| Connecting to a target | 10 s |
| A connection without a byte either way | 30 min |
| A tunnel without a connection | 30 min |
| A tunnel in all | 12 h |

Tunnel counts and the last three times are server settings. A refusal names
the limit. Tunnels are counted over all replicas, connections per host on
each replica.

### A terminal beside busy connections

All streams of an agent share one connection, and a terminal waits behind
what the others have under way. Without a limit that is up to 256 KiB for
each. So the forwarded connections of a link share a budget of bytes under
way, one for each direction (`internal/forward/budget.go`).

Its constant is a time, not a size: these connections may add **50 ms** to
the round trip. A size fits one line only: at 10 Mbit/s 512 KiB are 420 ms
of waiting, while 128 KiB would hold a line of 40 ms to 3 MB/s, however fast
it is. The receiver confirms each piece when it arrives; the sender compares
the round trip with the shortest one of the last 30 s and lets the budget
grow or shrink. A second confirmation says that a piece was passed on, so a
connection with a slow reader holds its own window, never the budget.

Measured over a real link (Noise, WebSocket, yamux) on a simulated line: the
time a key press takes to come back (median), and what the connections move
together.

| Line, round trip | Busy connections | Without budget | With budget |
|---|---|---|---|
| 10 Mbit/s, 40 ms | none | 41 ms | 40 ms |
| | 1 | 85 ms, 1.2 MB/s | 61 ms, 1.2 MB/s |
| | 4 | 470 ms, 1.25 MB/s | 108 ms, 1.24 MB/s |
| | 16 | **1.9 s**, 1.25 MB/s | **97 ms**, 1.24 MB/s |
| | 128 | not measured | 108 ms, 1.24 MB/s |
| 100 Mbit/s, 40 ms | 1 | 41 ms, 2.8 MB/s | 41 ms, 2.1 MB/s |
| | 4 | 48 ms, 11 MB/s | 41 ms, 8.6 MB/s |
| | 16 | 170 ms, 12.5 MB/s | 91 ms, 12.5 MB/s |
| 100 Mbit/s, 200 ms | 1 | not measured | 201 ms, 0.5 MB/s |
| | 16 | not measured | 202 ms, 7.5 MB/s |
| | 64 | not measured | 251 ms, 12.4 MB/s |

- **The price:** one connection has a window of 112 KiB instead of 256, so
  that confirmations always fit into the window of yamux. Alone on a fast
  line it is about a quarter slower. A fixed budget of 512 KiB would hold
  all connections together to 2.6 MB/s at 200 ms.
- **File transfers have no budget.** Beside one download a key press takes
  230 ms at 10 Mbit/s, beside four 820 ms, with or without forwarding. With 16
  connections and a download it takes 215 ms, and the connections give way
  to the download (0.14 against 1.1 MB/s). See
  [file-transfer-budget.md](file-transfer-budget.md).
- Below about 5 Mbit/s two pieces of 16 KiB, the least that is under way,
  take longer than the 50 ms.

Again: `go test -run '^$' -bench 'BesideForward|BenchmarkLine' -benchtime 100x
./internal/forward` (8 minutes).

## Ending at once

Each replica keeps its open tunnels in memory and ends one when:

| Cause | How the replica learns of it |
|---|---|
| Ended in the UI or API | `tunnel.end` on the bus |
| Sign-out, revoked token, changed password, deleted user | the existing `token.invalidate` and `user.invalidate` |
| Role changed | the existing `role.invalidate`, then check again |
| Removed from the project, or another role there | new `member.invalidate`, then check again |
| A switch turned off, targets changed | new `tunnel.policy`, then check again; connections whose target is no longer allowed end, the tunnel stays |
| Host archived, rejected, its certificate revoked | its link closes |

"Check again" is the same authorizer call as at the start, with the token
read afresh (`TokenVerifier.Refresh`). Every 10 s each replica also checks
all of its tunnels, for a missed event, an expired token and an idle
session. If the check itself fails for 30 s, the tunnel ends.

Ending closes the WebSocket and every agent stream first, then waits for
the copying to stop; the agent resets its connection to the target. The CLI
closes its listeners and prints the reason. Goal: within 1 s on one server,
2 s across replicas.

## Audit

- `tunnel.open`: user, token, host, mode, and the bind address the CLI
  claims. A refused opening is `denied`.
- `tunnel.target`: one row per tunnel and target, written **before** the
  first connection, completed at the end with connections and bytes each
  way. If it cannot be written, the connection is refused. A tunnel has at
  most 1000 targets.
- A refused target is a `denied` row, once per tunnel and target, for the
  first 20 targets of a tunnel. The rest is counted in one more row, written
  at the first of them and completed when the tunnel closes: a scan leaves
  21 rows and its size.
- `tunnel.close`: duration, bytes, and why.

No content is stored. After a crash of the server the bytes are missing,
the targets are not.

## Several replicas, older agents, restarts

- The row in `tunnels` names the replica that holds the WebSocket. Any
  replica lists and ends it. The janitor closes rows of dead replicas.
- Agent streams go through the replica channel, which passes any type.
- Agents announce `tcp_connect`. An older agent, or one with
  `--no-forwarding`, is refused at `open_tunnel` with `unsupported`; the UI
  says which before anyone tries.
- When a server drains or the agent reconnects, connections break: TCP
  cannot move. With a token the CLI keeps its listeners and opens a new
  tunnel, with growing pauses. With a code it ends and says so.

## In the web UI

- Host page, **Port forwarding**: a form (target, or SOCKS), the command to
  copy, the code with its time left, the download of the CLI, and the open
  tunnels with **End**. If something is off, it says what and who can
  change it.
- Project settings, **Port forwarding**: the switch, the list of targets and
  all open tunnels of the project.

## Steps

1. Agent handler, stream type, target rules, measurement of the link.
2. Tables, permission and settings (one migration), operations, WebSocket,
   ending, audit.
3. CLI: `-L`, `-D`, codes and tokens.
4. UI, docs (`docs/port-forwarding.md`, permissions, hardening).

Tests: the target rules with names that change their address between two
lookups; each row of the table in "Ending at once" with bytes flowing, on
one server and on two replicas; an older agent; e2e with the real CLI,
`curl` through SOCKS, and a tunnel ended in the browser.

## Decisions for the owner

| | Recommendation |
|---|---|
| 1. Listener in the CLI, on the server, or both | CLI only |
| 2. Loopback of the host | Allowed with an explicit `host` entry |
| 3. Cloud metadata | Never, with no setting for it |
| 4. Who holds `tunnels:open` at first | The project role `admin` |
| 5. Who edits the targets | `projects:settings`. If project admins should not decide this alone, `admin:settings` instead |
| 6. SOCKS password | On; `--no-auth` only on loopback |
| 7. Binding the CLI beyond loopback | Possible with `--allow-remote` |
| 8. Longest life of a tunnel | 12 h |
| 9. Sign-in for the CLI | Code from the UI and access tokens, both |
