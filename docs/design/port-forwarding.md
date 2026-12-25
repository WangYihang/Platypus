# Port forwarding and a SOCKS proxy through an agent (#491)

**Status: accepted**, for v2.0.0. The owner's decisions are
at the end. It is built: the agent's side (`internal/forward`), the
server's (`internal/operations/tunnels.go`), the CLI
(`internal/cmd/cli/forward*.go`) and the web UI
(`desktop/frontend/src/tunnels`). How to use it is in
[port forwarding](../port-forwarding.md). An operator reaches a service in a
host's network from their own machine:

```
platypus-cli forward -L 5432:db.internal:5432 --project web --host app-1
platypus-cli forward -D 1080 --project web --host app-1
```

## What is there today

- Tunnels of v1 are gone. Left is the activity category `tunnel`.
- The host functions `host_net_dial` and `host_net_relay` let a plugin
  forward a connection ([streaming-abi.md](streaming-abi.md)). No system
  plugin uses them.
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

`--vpn` takes the connections to a whole network instead: [vpn-mode.md](vpn-mode.md).

## Addresses and ports in the CLI

- `-L [bind:]port:target:port` and `-D [bind:]port`, both repeatable. The
  bind address is `127.0.0.1` by default. Port `0` takes a free one.
- The CLI prints the address it really got. A port in use is an error,
  never another port.
- An address that is not loopback, `0.0.0.0` included, also needs
  `--allow-remote`. A bind address is an IP address or `localhost`; an empty
  one (`:5432:…`), which means every address to `ssh`, is an error.
- All of `-L` and `-D` share one tunnel; with a `-D` its mode is `socks`.
- `-R` (a port on the host that leads back) is not offered: it would let a
  host reach into the operator's network.

## Opening a tunnel

1. `POST /projects/:pid/tunnels` with host and mode: operation
   `open_tunnel`. It checks permission, switches, agent version and limits,
   stores a row and returns an id and a code: single use, valid for 60 s,
   stored as a hash.
2. The CLI opens `/tunnels/:id/ws` with the code as bearer token. The server
   asks everything of point 1 again, for whoever opened the tunnel. This one WebSocket is the
   tunnel: yamux runs in it, one stream for each TCP connection. If it
   ends, everything in it ends.
3. Each stream starts with the target. The server checks it, opens
   `STREAM_TYPE_TCP_CONNECT` to the agent, passes on the answer, then copies
   bytes in the pieces of `proto/v2/connect.proto`. Each side can finish
   sending on its own, as TCP allows. It says so with a mark: a stream that
   closes without one was cut, and the other side sees an error instead of
   the end of a file.

With a personal access token (`PLATYPUS_TOKEN`) the CLI makes both calls.
Without `--host` it asks for a code: the web UI makes the first call and shows
`<tunnel id>.<code>`. It is no argument, as other users of the machine could
read that. The tunnel then belongs to the browser session.

**In the agent, not in a plugin.** A plugin runs one stream per instance
and has at most 16 instances; one browser behind SOCKS opens more
connections than that. Its targets are also fixed when it is signed, while
the list here belongs to a project. So the agent has a small handler of its
own. A host's owner turns it off with `--no-forwarding`; the agent then does
not offer the feature.

## Who may

- New permission `tunnels:open`: open tunnels. It is seeded to the project roles `operator` and `admin`, and to roles
  that hold all other permissions of `admin`. Other roles that an
  administrator made do not get it by themselves. It is not part of
  `hosts:exec`, so a role can have one without the other.
- Two switches, both **off**: `tunnels.enabled` of the server
  (`admin:settings`) and one per project (`projects:settings`).
- Every member sees the project's switch and targets, as they see its other
  settings, and may see and end their own tunnels. To end one, a token needs
  `tunnels:open` or `projects:settings`.
- `projects:settings`, which operators do not have, also edits the project's
  targets and sees and ends any tunnel. So the project's admins decide where its
  operators can forward to. That is no limit on `hosts:exec`: who has a
  shell on the host reaches from there whatever the host reaches.
- A token needs `tunnels:open` in its scopes.
- **MCP: not offered.** No tool opens, lists or ends tunnels, and a test
  keeps the operations out of the tool list.

## Which targets

The project has a list, empty at first, and an empty list allows nothing.
An entry has ports and one of: a CIDR (`10.0.3.0/24:443,8000-8100`), an
exact name or `*.name` (`db.internal:5432`), or `host` for the host itself.

The agent resolves names, as only it sees the host's DNS. It then checks
the **address** it is about to dial, so a name cannot lead past the list:

1. **Always refused, whatever the list says:** link-local
   (`169.254.0.0/16`, `fe80::/10`) except for the metadata services below,
   multicast, broadcast and reserved ranges.
2. **The host itself** (loopback, `0.0.0.0`, `::`, and every address of its
   own interfaces) only with a `host` entry. Databases and admin pages that
   trust loopback have no other protection.
3. **Cloud metadata** only with a CIDR entry that covers the address; a
   name entry is not enough. If the host itself has such an address, it
   needs both this and a `host` entry.
4. Anything else needs a CIDR entry with the address, or a name entry for
   the name that was asked for.

### Cloud metadata

`169.254.169.254` and its like (`169.254.170.2`, `169.254.170.23`,
`169.254.0.23`, `169.254.10.10`, `169.254.42.42`, `100.100.100.200`,
`100.96.0.96`, `100.80.80.80`, `168.63.129.16`, `192.0.0.192`, `fd00:ec2::/32`,
`fd00:c1::a9fe:a9fe`, `fd00:a9fe:a9fe::1`, `fd00:42::42`, `fd20:ce::254`; each
with its source in `internal/forward/address.go`) give a cloud machine its own credentials.
**Whoever can forward to them can take these and act as the machine in the
cloud account**, also after the tunnel has ended. Operators can open tunnels,
so an entry that covers such an address gives them this. A wide one such as
`0.0.0.0/0` covers them too. Nothing blocks it, but it is made visible:

- The form of the targets says it at the entry, when it is written and
  afterwards, whatever ports it has. So do the docs.
- The `tunnel.target` row of such an address has the mark `metadata`.
- A name that leads there is refused if no CIDR entry covers the address.
  Otherwise whoever answers for the name would decide, and the form could
  not warn: it does not know where `*.internal` leads.

A machine without a role in the cloud has no credentials to give out. The hop
limit of AWS does not protect here: the agent runs on the machine itself.

### How the address is judged

The agent looks a name up once and dials the address it judged, never the name.
IPv4 written as IPv6 (mapped, or NAT64 under `64:ff9b::/96`) counts as IPv4.
Other forms that carry an IPv4 address (6to4, Teredo, `64:ff9b:1::/48`,
`::a.b.c.d`) are always refused. A zone (`%eth0`) is refused in a target and
ignored in an answer of DNS. If the agent cannot read the addresses of its
own interfaces, as on newer Android, it refuses every target. A connection
whose two ends have the same address reached the host itself and is reset,
even if no interface has that address.

The server checks what it can and sends the rules with each request; the
agent decides. The server also checks the address that the agent reports for
each connection. That finds mistakes, not lies: a compromised agent can report
any address. The rules for alert webhooks (`internal/notify/webhook.go`)
have a list of their own and go on refusing metadata.

**Not covered:** ways back to the host that it cannot see. If a router or
load balancer in front of it forwards a public address to it, that address
looks like any other machine; so does a NAT64 prefix of the network's own,
and a proxy among the targets. A list with narrow entries is the protection:
an entry such as `0.0.0.0/0:443` opens these ways too. A proxy among the
targets can also lead to metadata, without a warning or a mark.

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
| Connections of one user through one host / of all | 128 / 256 |
| Connecting tunnels from one address | 60, then one a second |
| New connections per tunnel | 50 a second, which also slows a port scan |
| Streams of a tunnel that are not closed by both ends | 160, and 32 not accepted yet |
| Connecting to a target | 10 s |
| A connection without a byte either way | 30 min |
| A tunnel without a connection | 30 min |
| A tunnel in all | no limit (`0`) |

Tunnel counts and the last three times are server settings; a change also
applies to open tunnels. A refusal names the limit. Tunnels are counted over
all replicas, connections and the connecting of tunnels on each replica. A
connection counts before the server reads what it is for, at most 4 KiB.

A stream counts for its tunnel until both ends have closed it, also if it was
refused. The server keeps up to 256 KiB of data for each, in buffers of up to
twice that, so **a tunnel takes at most 96 MiB**. If the CLI does not close a
stream, the server drops it after 30 s; a tunnel that leaves more than 64 open,
and then more than one a minute, ends.

A tunnel in steady use therefore stays open for as long as its user may have
it. A program that keeps a connection busy, such as a database pool with a
health check, is steady use. What ends it is in "Ending at once"; the latest
end of all is that of the credential:

| Opened with | Ends at the latest |
|---|---|
| A code from the web UI | with the browser session: 24 h after its last use in the browser, 30 days after sign-in. The tunnel itself does not count as use |
| An access token | when the token expires, at most a year after it was made |

The form for a code says the first.

### A terminal beside busy connections

All streams of an agent share one connection, and a terminal waits behind
what the others have under way. The budget of the link keeps that short, for
forwarded connections as for all else:
[file-transfer-budget.md](file-transfer-budget.md). Forwarding adds only its
own window for each connection and a confirmation that a piece was passed on.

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
  line it is about a quarter slower.
- **All share equally.** Beside 16 busy connections one download gets a tenth
  of the line (1.1 and 0.13 MB/s at 10 Mbit/s).
- Below about 5 Mbit/s two pieces of 16 KiB, the least that is under way,
  take longer than the 50 ms.

Again: `go test -run '^$' -bench 'BesideForward|BenchmarkLine' -benchtime 100x
./internal/forward` (8 minutes).

## Ending at once

A tunnel may live while its row in `tunnels` is there; who ends one deletes
the row. Each replica keeps its open tunnels in memory and checks them when:

| Cause | What happens | Close code, reason |
|---|---|---|
| Ended in the UI or API; project or user deleted | the row is gone | 4004 `ended` |
| Sign-out, revoked or expired token, changed password, role changed, removed from the project | the user may no longer | 4004 `access_ended` |
| A switch turned off | | 4004 `turned_off` |
| Fewer tunnels allowed than are open | the latest end | 4004 `too_many_tunnels` |
| The CLI leaves streams open, see "Limits" | | 4004 `streams_left_open` |
| The times under "Limits" | only the periodic check finds them | 4004 `idle`, `time_limit` |
| Targets changed | the tunnel stays; connections end that the new list does not allow **where they lead**, whatever name was asked for | |
| Host archived, rejected, its certificate revoked | its link closes, and with it every connection | 4003 `link_lost` |
| Agent connected again | the same | 4002 `agent_reconnected` |
| The server stops, or another replica that has the link of the agent | at once, not when the grace ends | 1012 `connection_moved` |

One event, `tunnel.recheck`, has every replica check all its tunnels at once.
It has no content: what is true is in the database. The mechanism is that of
terminals and file transfers (`WatchAccess`), with shorter times.

A check asks everything that was asked at the start, from the database and
not from a cache: the row, the token or session and its user
(`TokenVerifier.Recheck`), the permission in the project, both switches, the
targets, the host and the project it is in, and the limits.

**The periodic check.** The events only make it quick. With no longest life,
this check is the only sure end of a busy tunnel whose user has lost access,
so it may not stop working on the tenth day either:

- Each replica checks each of its tunnels every 10 s.
- A yes is valid for 30 s. Each tunnel has a timer of its own for this, which
  only a yes sets again. When it runs out, the tunnel ends. So it also ends
  if the checking hangs, crashes or is late, not only if it says no.
- Each check has 5 s. One that is slow does not hold up those of the others.
- No access and no answer are different: the first ends the tunnel at once,
  the second leaves it to the timer. Otherwise one failed query would end
  every tunnel.
- The timer runs on the monotonic clock, so setting the clock of the server
  does not stretch it.

An access lost without an event ends the tunnel within 15 s, a database that
does not answer within 30 s.

Ending closes the WebSocket and every agent stream first, then waits for the
copying to stop; the agent resets its connection to the target. The CLI closes
its listeners, prints the reason and exits with 1. It opens a new tunnel by
itself only after a broken connection or the codes 1012, 4002 and 4003, never
after 4004. So both sides keep the WebSocket until the CLI has read the code,
also if a write fails before. In the tests this
takes less than 50 ms on one server and across three replicas. When the link of
the agent is gone, its connections break at once and the tunnel follows after
1 s, or 3 s if another replica had the link.

**Measured at the client**, with the real server, agent and CLI in containers
(`scripts/forward_nettest/run.py`), a download and an upload running: the time
until both of the client's connections are reset. The same on one server and
with two replicas, the client at one, the agent and the change at the other.

| What happens | Cut after | Then |
|---|---|---|
| Token revoked, role changed, removed from the project, user deleted, turned off, targets removed, ended by an admin | 7 to 22 ms | the CLI exits; after "targets removed" it goes on |
| Agent restarted or killed | 35 to 40 ms | connected again 1.5 s later |
| Server restarted | 20 s, its time to drain | connected again once the host is back |
| Host cut off from the network, or frozen; client cut off | **36 to 39 s** | connected again 0.5 to 1.5 s after the network is back |

The last row is a line that goes silent: nobody is told, and the keepalive of
yamux (every 30 s, 10 s for the answer) finds it. Access that ends in that
time still ends at the target at once (measured: 5 to 7 ms).

## Audit

- `tunnel.open`: user, token, host, mode. A refused opening is `denied`.
- `tunnel.connect`: the CLI connected it, from which address, and where it
  says that it listens. A wrong code leaves no row, as nobody knows whose it is.
- `tunnel.end` and `tunnel.policy.set`: who ended a tunnel or changed the
  switch or the targets, and to what.
- `tunnel.target`: one row per tunnel and target, written **before** the
  first connection, completed at the end with connections and bytes each
  way. If it cannot be written, the connection is refused. A tunnel has at
  most 1000 targets a day. The mark `metadata` is there from the start if the
  target is an address. For a name, only the agent's answer tells; the row
  gets it before the first byte is passed on, or the connection is closed.
  The row of a name has the first 5 addresses that it led to.
- A target that never answered has the outcome `error`, from its first failure
  on, with the number of failures and the code of the last (`timeout`,
  `connection_refused`, `unresolved`, …). What the agent says is cut to 256
  bytes, and a code the server does not know counts as `unreachable`.
- A refused target is a `denied` row, once per tunnel and target, for the
  first 20 targets of a tunnel. The rest is counted in one more row, written
  at the first of them and completed when the tunnel closes: a scan leaves
  21 rows and its size.
- **A tunnel of many days** starts afresh every 24 h: its open rows are
  completed, the counts of targets start at 0, and a target still in use gets
  a new row. So a day's log shows what was used on that day, a crash loses at
  most a day of numbers, rows are not older than the retention when they are
  completed, and neither limit is used up for good.
- `tunnel.close`: duration, bytes, and why.

No content is stored. After a crash of the server the bytes are missing,
the targets are not.

## Several replicas, older agents, restarts

- The row in `tunnels` names the replica that holds the WebSocket. Any
  replica lists and ends it. The janitor deletes the rows of dead replicas, a
  server at its start those it left itself.
- Agent streams go through the replica channel, which passes any type.
- Agents announce `tcp_connect`. An older agent, or one with
  `--no-forwarding`, is refused at `open_tunnel` with `unsupported`; the UI
  says which before anyone tries.
- When a server drains or the agent reconnects, connections break: TCP
  cannot move. With a token the CLI keeps its listeners and opens a new
  tunnel, with growing pauses (0.5 to 30 s), for as long as the server is
  unreachable or the host offline. It gives up when the server refuses for
  another reason; a limit may still count the broken tunnel, so that has 2
  minutes. A connection made meanwhile is refused at once. With a code it ends
  and says so.

## In the web UI

- Host page, **Port forwarding**: a form (target, or SOCKS), the command to
  copy, the code with its time left, the download of the CLI, and the open
  tunnels with **End**. If something is off, or the agent does not forward
  ports, it says so and who can change it.
- Project settings, **Port forwarding**: the switch, the list of targets with
  the warning about metadata, and all open tunnels of the project with their
  age.

## Steps

1. Agent handler, stream type, target rules, measurement of the link.
2. Tables, permission and settings (one migration), operations, WebSocket,
   ending, audit.
3. CLI: `-L`, `-D`, codes and tokens.
4. UI, docs (`docs/port-forwarding.md`, permissions, hardening).

Tests: the target rules with names that change their address between two
lookups; each row of the table in "Ending at once" with bytes flowing, on one
server and on two replicas; the periodic check without any event, with a check
that hangs, not only one that fails, and over days with a clock of the test; the
start afresh after 24 h with a connection open; an older agent; e2e with the
real CLI, `curl` through SOCKS, and a tunnel ended in the browser.

## The owner's decisions

Both uses, `-L` and `-D`. Points 3, 4 and 8 differ from the proposal.

| | Decision |
|---|---|
| 1. Listener | In the CLI only |
| 2. Loopback of the host | Allowed with an explicit `host` entry |
| 3. Cloud metadata | **Allowed when the project's list covers it**, also with a wide range; visible in the form, the docs and the audit log. Proposed was: never |
| 4. Who holds `tunnels:open` at first | **The project roles `operator` and `admin`.** Proposed was: `admin` |
| 5. Who edits the targets | `projects:settings`, the project's admins |
| 6. SOCKS password | On; `--no-auth` only on loopback |
| 7. Binding the CLI beyond loopback | Possible with `--allow-remote` |
| 8. Longest life of a tunnel | **None by default**; a server setting can set one. Proposed was: 12 h |
| 9. Sign-in for the CLI | Code from the UI and access tokens, both |
