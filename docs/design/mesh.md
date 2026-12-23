# Hosts that find their own way to the server (#595)

**Status: for the owner to decide**, see [Decisions](#decisions). Nothing here is
built.

Some hosts cannot reach the server, others can. So hosts carry each other's connection
to it, over several hops, find the way by themselves and find another when it breaks.

## How it works

Everything goes to the server, so nobody needs routes to each other: each host needs
one **next hop**. Three rules are enough.

1. **A host offers a way only while its own link to the server is up.** The link is
   encrypted and authenticated from end to end, so "up" is proof, not something heard
   from others. A host that loses its link says no from that moment, and closes what
   it carries, so those behind it know at once.
2. **A host without a way asks all the hosts it knows, at once, and takes the best
   answer.** An answer is the names on the way and the time to the server. If nobody
   has one, the questions stay open and are answered the moment somebody gets one:
   after an outage the way spreads from the server outwards, hop by hop.
3. **A host carries bytes to the server's address and nowhere else.** The request has
   the names of all who passed it on. Who finds its own name there refuses, so there
   are no circles.

Between two hosts there is TLS, checked by both with the project certificate every
agent already has. Inside is the host's own connection to the server, as today.

**Finding each other:** the list of the project's hosts, which the server sends while
connected and the host keeps on disk; an address in the install command; and, only
while a host has no way, a question to the local network (one small packet, at most
every 20 s), which says nothing about the project.

**Better ways.** Every few minutes a host with a hop between tries the server directly
and asks for ways that take at most 0.7 of its time. It moves only after two such
looks, and only while no terminal or transfer is open, as the server accepts one link
for each agent and ends the old one.

**A bad neighbour.** A way through which the link fails, ends within the hour, or
takes three times as long as promised gives that neighbour a strike: it is asked last,
for 10 s, then twice that, up to an hour, and nobody leaves a working way for it
again. A host judges only by its own link, never by what others say.

## What was tried

`scripts/relaylab heal`: 30 hosts and a server as 31 machines on one Linux. Two
gateways reach the server, 10 hosts reach the gateways, 10 only those, and 8 only two
of these: three hosts between them and the server. The prototype uses the product's
own link. Time until **every** host that could be online answered the server again,
and stayed so for 12 s. Yggdrasil's library, for comparison, had the same machines,
and only had to answer packets, not to open links (its first start took 62 s, and it
could not be tried as a program, as the machine has no IPv6):

| What happened | Prototype, 5 runs | Yggdrasil, 3 runs |
|---|---|---|
| All restarted at once; the same without any address | 1.2–1.4 s; 0.9–1.8 s | 6.4–8.3 s |
| A gateway killed; 8 hosts killed | up to 1.2 s | up to 1.7 s; 3.5–4.0 s |
| A gateway without power | 10.5–11.8 s | 2.9–3.0 s |
| A gateway loses only its cable to the server | 9.4–12.4 s | 7.0–9.9 s |
| Network cut in two for 60 s, after the join | 0.7–1.4 s | 2.8–6.6 s |
| Server away for 60 s, after its return | 2.1–6.6 s | 2.3–3.0 s, once 62 s |
| A host offers the best way and drops all; sends hosts astray | up to 1.0 s; none noticed | |
| … goes silent after 5 s; delays all by 2 s | up to 14.8 s; up to 26.6 s | |

A host with a certificate of another project got no way. Experiments 1 and 2, with one
relay, still hold: today's agent and server work through such a pipe unchanged, and it
sees the server's name and nothing else.

What it shows:
- What says goodbye (a program killed, a restart) is repaired in about a second. A
  cable pulled or a machine without power says nothing: that takes 9 to 15 s, nearly
  all of it to notice (a question every 3 s, two without answer in 4 s). Today it is
  37 s.
- **Terminals and running downloads end** at each repair, for all hosts behind the
  break. Uploads over 8 MB go on.
- Hosts do not spread evenly: after a failure most go through the gateway that was
  left, and stay there. That works, but the next failure hits all of them.

Not tried: this inside the real agent, a new host without a certificate over several
hops, hundreds of hosts, hours of running, wireless lines, Windows and BSD.

## An existing library instead?

| | For | Against |
|---|---|---|
| Yggdrasil | Finds ways by itself, proven. A connection survives a change of way, so a terminal would only stop for some seconds. Notices a silent host in 3 s | It connects every machine with every machine, not only with the server; a network device and root, or a second TCP/IP in the agent; its own keys, which know nothing of our projects and revocation. 10,000 lines |
| libp2p | Finding hosts and one relay | Its relay is one hop. The part we need would still be ours |
| WireGuard; Babel, B.A.T.M.A.N. | Proven | The first finds no ways, the others change the machine's routes and are mostly for Linux |
| Today's `internal/mesh` | Exists | Every host tells all about all, and trusts it; 4,560 lines, no agent joins it |

The self-organising part is small because there is one destination. A library would
replace about 400 lines and bring a network that then has to be locked again.
Recommended: our own. The price is that terminals end when a way breaks; if they must
not, that is the reason to take Yggdrasil.

## The hard questions

**Revocation while the server is away.** A host cut off from the server cannot know
what was revoked since. Until it is connected again it may take a revoked host as next
hop, for at most the life of that certificate (90 days). That one can slow or cut its
connection, not read it, and the server still refuses the revoked host itself. Once
connected, the list from the server decides.

**A new host** has no certificate. The install command goes through a neighbour, by
`https_proxy`, with the certificate check that cannot be turned off. The neighbour
sees only encrypted bytes and cannot tell enrolling from anything else, so "enrolling
and nowhere else" is not possible; "the server's port and nowhere else" is. Such
strangers get 8 places in all and 10 minutes ([decision 3](#decisions)).

**A taken-over host** can carry badly, and is left. It sees who talks to the server,
when and how much. It can reach the server's port and other hosts' relay port, nothing
behind them.

**Limits.** 512 connections carried, 128 for one neighbour with all behind it, 8 hops,
4 KiB and 10 s for a request. Who is full says so and the next is taken. A mark on a
host says that it never carries others.

**Return of the server.** Each host waits a random time, up to 20 s, before it tries
again. With thousands of hosts behind others the server has to send a longer one; not
tried.

**Old and new.** An old agent is not offered as next hop, and can use one by
`https_proxy`. **Upgrades** go from the outside in, a host that carries others last.
**Replicas:** nothing to do. **Windows:** a firewall rule for the port, else a host
can use others but not carry them.

**The UI** shows the way each host really has (each next hop adds its name), its time,
"12 hosts go through b1", and one alert for the host that broke, not one for each
behind it. **Measured:** changes of way, strikes, hosts carried, refusals, bytes.

## The boundary, and the steps

`internal/uplink` replaces `internal/mesh`. It knows neither database nor UI:

```go
func New(Config) *Uplink                                     // identity, server, state file, limits
func (u *Uplink) Dial(ctx context.Context) (net.Conn, error) // to the server, by the best way; for all three HTTP clients
func (u *Uplink) Up(rtt time.Duration)                       // the agent's link is up: others may be carried
func (u *Uplink) Down()                                      // it is not: what is carried ends
func (u *Uplink) Learn(List)                                 // from the server: hosts, revoked, may I carry
```

About 1,000 lines and as many of tests; the prototype has 790. Server: a switch for
the deployment, one for the project, a mark on the host, and the list as one new field
in `Welcome` and one stream type. The old mesh goes (package, `mesh.proto`, route,
four settings, `mesh_link_stats`, `zeroconf`, docs); when is still to be decided.

1. The agent notices a dead link in about 11 s, not 37. Useful for every host.
2. The agent keeps an address given at install and uses it as next hop: one hop, named
   by hand.
3. The list from the server, the choice, the repair, several hops. Off by default.
4. The search in the local network; new hosts through a neighbour.
5. UI, alerts, upgrades from the outside in.
6. A security review by somebody else, and only then a release that has it.

**Tests.** Every CI run: rules and limits in one process with a clock of its own,
hostile neighbours, fuzzed requests; and `relaylab heal` with 12 hosts and one round,
3 minutes. Each night: 30 hosts, all cases five times, the last released agent among
them. By hand before a release: 24 hours of random failures, Windows and FreeBSD.

## Decisions

**1. Which hosts carry others, once it is on for a project?** Example: a project has
40 servers and a small till computer in a shop.
- **All, except those you mark (recommended).** Any host left can become the way, so
  it repairs itself best. Every host opens a port in its network, and you have to
  remember to mark the till.
- Only those you mark. Few open ports, but if the two you marked fail, the others stay
  offline, though a third could have carried them.

**2. May a host that knows no address any more search its local network?** Example:
the router in a branch is replaced, all addresses change, and only one machine there
reaches the server.
- **Yes (recommended).** They find each other in seconds. A monitoring system in that
  network may report the unknown packets.
- No. Nothing unusual in the network, but somebody has to go to each machine and run
  the install command again.

**3. When may a new machine without a certificate connect through a host?** It gets to
the server's port only. Example: a visitor's laptop in the same network.
- **Only for an hour after you create an install command for it (recommended).**
  Otherwise the laptop is refused. Who is late creates a new command.
- Always. Nobody is ever late, but the laptop can reach the server's sign-in page at
  any time.
