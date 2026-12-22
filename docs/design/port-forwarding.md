# Port forwarding and a SOCKS proxy through an agent (#491)

**Status: proposed.** Nothing is built; numbers are proposals. The owner's
decisions are at the end. An operator reaches a service in a host's network
from their own machine:

```
platypus-cli forward -L 5432:db.internal:5432 --project web --host app-1
platypus-cli forward -D 1080 --project web --host app-1
```

## What is there today

- Tunnels of v1 are gone. Left are the activity category `tunnel` and two
  calls of the desktop app (`desktop/internal/app/tunnels.go`) to routes
  that no longer exist; step 1 removes them.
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
   bytes. Each side can finish sending on its own, as TCP allows.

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
   metadata (`169.254.0.0/16`, `fe80::/10`, `fd00:ec2::254`,
   `fd20:ce::254`, `100.100.100.200`, `168.63.129.16`), multicast and
   broadcast. Metadata services hand out the machine's cloud credentials.
2. **The host itself** (loopback, `0.0.0.0`, `::`, and every address of its
   own interfaces) only with a `host` entry. Databases and admin pages that
   trust loopback have no other protection.
3. Anything else needs a CIDR entry with the address, or a name entry for
   the name that was asked for.

IPv4 written as IPv6 (mapped, NAT64) counts as IPv4. The server checks what
it can and sends the rules with each request; the agent decides. It shares
the address code with `internal/notify/webhook.go`, which has the same task.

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

Each stream has a window of 256 KiB per hop, so one connection moves at
most 256 KiB per round trip: about 5 MB/s at 50 ms. A slow reader holds up
only its own stream. A busy tunnel shares the agent's connection with its
terminals; step 1 measures that before the limits are fixed.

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
- A refused target is a `denied` row, once per tunnel and target.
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
