# Hosts behind a relay (#595)

**Status: for the owner to decide**, see [Decisions](#decisions). Nothing here is built.
Ten machines in a network have no way out, one has. Today only that one can
be managed. The proposal: an administrator makes it a **relay**. It accepts
connections of the others on one port and passes them on to the server, and to
nothing else. Most of `internal/mesh` goes.

## What was tried

**1. Can a host be managed through a relay without any change?** Yes. Server
and agent of today, each network separate, the host with no route to the
server and no DNS. The relay was 160 lines that speak what an HTTP proxy
speaks (`CONNECT`), for one address only. An agent, like `curl`, already uses a
proxy named in `https_proxy`, for all it does: enrolling, the link, upgrades.

| Tried | Result |
|---|---|
| Install command, a command, a terminal, 64 MB there and back, an upgrade | All work |
| Relay stopped, then started again | Terminal ends at once and says why; host online within 3 s of the start |
| Relay without power | Noticed after 37 s: the link's sign of life is missing |
| Relay records everything | Token, install link, agent id and output of commands are not in it. The server's name is |
| Relay changes one byte | The connection ends; the agent connects again |
| Relay leads to a false server | The agent refuses it and stays offline |
| Agent started again after a reboot | **Offline**: it does not remember the relay. This is what has to be built |

**2. A connection for each host, or all in the relay's own link?** 100 links
through one relay on a line of 20 Mbit/s and 40 ms, one run of each. Time until
a key press comes back, median / 95 %:

| Hosts sending all they can | A connection each | One link for all | The same with 1 % loss: each | one link |
|---|---|---|---|---|
| 0 | 42 / 43 ms | 42 / 43 ms | 42 / 42 ms | 43 / 86 ms |
| 1 | 106 / 144 ms | 89 / 140 ms | 45 / 60 ms | 105 / 167 ms |
| 10 | 165 / 241 ms | 93 / 129 ms | 146 / 212 ms | 110 / 237 ms |
| Mbit/s with 1, with 10 | 18.4, 17.9 | 17.2, 16.6 | 17.0, 17.8 | 13.2, 12.6 |

Speed does not decide it: one link is better when many send, and worse on a bad
line. After a relay is stopped, all 100 are back through a second one in 1 s either
way. **A connection each** is chosen because it needs no new route in the server,
works with a TLS proxy in front of it and with agents of today, and does not break
when the relay's own link is renewed. Not tried: hours of running, Windows
and BSD. `scripts/relaylab/lab.sh` repeats both experiments.

## The ways to do it

| | For | Against |
|---|---|---|
| **a) One relay between host and server** | Link, identity, revocation, renewal, upgrades and flow control stay as they are, from end to end | A network two steps away from the server is not reached |
| b) Relays behind relays | Reaches it. On the wire it is (a) twice | One more machine that takes all behind it offline. Can be allowed later without changing (a) |
| c) A mesh with gossip and routing (today's code) | Finds ways by itself | All hosts have to be told of all others, and trust what they are told. It lets hosts reach each other, while all our traffic goes to the server |
| d) WireGuard, Yggdrasil | Proven | A whole network between machines, not one port. Needs root or a second TCP/IP in the agent, and more keys to renew and revoke |
| d) libp2p | Its relay is (a) | By default a relayed connection ends after 2 minutes or 128 KiB. A second identity beside ours |
| d) Any HTTP proxy, such as Squid | Works today, see above | Another service to install and restrict; the UI knows nothing of it |

## How it works

**Who is a relay.** Nobody by default. A server administrator allows relays once;
then whoever may manage a project's hosts turns it on for one host, with port and
networks (default: the private networks the host is in). The server tells the
agent over its link at each connect, and the agent stores nothing. Turned
off, the port closes and the connections through it end.

**First enrollment.** The install dialog has *through relay …*. The command sets
`https_proxy` for itself (small letters: `wget` ignores the others) and
`PLATYPUS_RELAY` for the agent. Script, agent download, token and server key come
from the server through the relay. Through a relay the certificate check cannot be
turned off, or the relay could hand out its own script; for a server with its own
CA the command carries that CA.

**Finding a relay and changing it.** The address is in the command and then in the
agent's data directory. The server sends the list of the project's relays when a
host connects. The host takes the last good one, then the others, then the direct
way, with the waiting times of today. A relay that drops it within 5 minutes counts
as bad. There is no discovery, so nothing to allow.

**When a relay goes away**, terminals and running downloads end, as with any lost
link; uploads over 8 MB go on. A stopped relay is noticed at once, one without power
after up to 40 s.

**A relay in the wrong hands** sees the server's name, the addresses of its hosts,
when they talk and how much. It can slow them down or cut them off; they then
use another relay, if there is one. It cannot read, change or invent anything, nor
pose as host or server. **A host in the wrong hands** can do through a relay what
it could with a way of its own: reach the server's port. It reaches no
other host.
**Revocation** stays where it is: the server refuses the host, whatever its way. A
revoked relay loses its link, and its agent stops.

**Limits.** 8 connections for one address, 512 in all, counted before anything is
read; 10 s and 4 KiB for the request; the end after 3 minutes of silence. In the
experiment a host that opened 60 more got 6 of them. Someone who takes many
addresses in that network can still use up all 512: then new hosts wait, the connected
ones stay.

**Old and new side by side.** The relay needs a new agent. A host behind it can have
an old one if `https_proxy` is in its service file. A relay's own upgrade cuts its
hosts for some seconds, so a batch takes relays one at a time and last. Each host
loads its own 25 MB through the relay's line.

**Several server replicas.** Nothing to do: any replica will do for any connection.
**Windows and BSD.** The same Go code. On Windows
the firewall has to allow the port, and an agent does not upgrade itself, as today.

**The UI shows** the way really used, server – relay – host, with the time for the
whole way and for the relay's part. The host names the relay in its handshake; a
lie changes only its own picture. A note says "40 hosts depend on gw-1 alone", also
before it is stopped, upgraded or archived. If it goes offline, there is one alert that
names the relay, not 40. **Measured**: hosts by way, changes of relay, connections,
refusals, bytes.

## Tests

| When | What |
|---|---|
| Every CI run | In one process: limits, request parsing (fuzzed), hostile relays (cut, silent, changed byte, false server), change to another relay, 100 links. In separate networks on one Linux machine: experiment 1 with a second relay, about 2 minutes |
| Each night | 100 hosts on a slow line with loss, relay killed again and again; the last released agent behind a new relay |
| By hand before a release | 24 hours with memory and open files watched; a relay and a host on Windows and FreeBSD |

## The boundary

One package, `internal/relay`, about 500 lines. It knows neither link nor database:

```go
// On the relay. Returns when ctx ends.
func Serve(ctx context.Context, c Config, count func(Stats)) error // Config: Port, From, Server, limits
// On the host, for the three HTTP clients of the agent.
func (w *Ways) Proxy(*http.Request) (*url.URL, error)
func (w *Ways) Ended(lasted time.Duration)  // this way failed, or lasted so long
func (w *Ways) Learn(relays []string) error // from the server, kept on disk
```

On the server: one table (`host_relays`: host, port, networks), one operation to
turn it on and off, one new field each in `Hello` and `Welcome`, which older
versions ignore, and one stream type for "be a relay".

**Removed:** `internal/mesh` (3,400 lines and 1,150 of tests),
`internal/agent/bootstrap.go`, `tryStartMesh`, `proto/v2/mesh.proto`, the route
`/api/v1/mesh/link` and the server's mesh certificate, the four `mesh.*` settings
and their page, the table `mesh_link_stats`, which nothing ever filled, with its
API, `mesh_enabled` in the topology, the `zeroconf` dependency, and the docs.
**Kept:** the agent's `--mesh-*` and `--peers`, hidden and without effect for one
release, so that service files still start; `--mesh-project`, which also picks the
CA of the server's own certificate, under a better name.

**Steps**, each useful alone:

1. Remove the old mesh. No host uses it.
2. The agent remembers a proxy given at install: hosts behind Squid survive a reboot.
3. `internal/relay` and the switch, off, with the tests in CI.
4. Install dialog, list of relays, change to another one.
5. Topology, the note on dependence, one alert, relays last in a batch.
6. A security review by somebody else, and only then a release that has it.

## Decisions

**1. How do hosts without a way out reach the server?** Example: ten database
machines, and one gateway that has internet.
- **Through a machine you name (recommended).** You make the gateway a relay. If it
  fails and there is no second one, the ten are offline until it is back.
- Through each other, found automatically. No gateway to name, but every machine
  opens a port and looks for others, and it is several times the code to test.
- Not built in; the docs explain a proxy such as Squid. You run and secure one
  more service, and Platypus cannot show who depends on it.

**2. May a relay stand behind another relay?** Example: a factory cell reaches only
the factory's gateway, and that reaches only the head office.
- **Not at first (recommended).** The cell cannot be managed until this is added, which
  is possible later.
- Yes, at once. The cell works, but when either machine fails it is offline, and
  finding out which one takes longer.

**3. Who may connect to a relay's port?** It leads only to the server, where a host
still has to enroll and people have to sign in. Example: a printer in the same
network.
- **Every machine in the networks you list (recommended).** The printer could reach
  the server's sign-in page, as anybody can if the server is on the internet.
- Only with a password that the install command contains. The printer is refused.
  But the password crosses that network unencrypted, and
  changing it means touching every host.

**4. Who may turn a machine into a relay?** Example: the admin of the project "shop"
opens a way out of the shop's closed network.
- **You allow relays once for the server, then project admins choose (recommended).**
- Only you, for each machine. Every new site needs you.

**5. When does the old mesh go?** No agent joins it. New servers have it off,
upgraded ones still have it on.
- **Before v2.0.0 (recommended).** Its settings and API never become something we
  have to keep. It costs v2.0.0 the review of one large deletion.
- After v2.0.0. Nothing changes now, but a part that nobody can use is in a
  stable release, and removing it needs a notice first.
