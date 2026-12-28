# Hosts that find their own way to the server (#595)

**Status: decided on 2026-12-23**, see [Decisions](#decisions). It comes after v2.0.0,
off by default, and only after a security review by somebody else.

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
connected and the host keeps on disk; the host it enrolled through; and, only
while a host has no way, a question to the local network (one small packet a second, after
ten of them at most every 20 s), which says nothing about the project.

**Noticing a break.** A host asks the server every 2 s. Without an answer in 1 to 4 s
(by how slow the line was of late, and twice that with a terminal open) it offers its
way to nobody and tries the server by the other ways. Only if one of these works while
the link stays silent does it end the link; else it waits up to 10 s. So a server that
is away, or a cable that is out for a moment, ends no terminal.

**Better ways.** About every 2 minutes a host with a hop between tries the server
directly and asks for other ways. Each way, also the present one, costs its time and 5 ms
for each host between. A host wants one that costs at most 0.7 as much, or one with fewer
hosts between that takes about as long, whatever that carries. So among lines of like speed all
have the shortest way in the end, and no host is offline because another keeps a long one.
A shorter way that is much slower is left alone: its time is measured first. A host moves only after two such looks, and only while no terminal or transfer is open, as the server accepts one
link for each agent and ends the old one.

**Whom it asks.** 16 hosts at a time, of up to 256 known: 8 that had the shortest ways when
they last answered, and 8 in turn, so that all are asked within 32 looks whatever some
claim. An answer names the hosts on its way. Those are nearer to the server and are
asked early too, so a gateway that one host has found is soon known to its neighbours.
Up to 2 of the first 8 places are for hosts that had a way within a day and then none,
in turn, if it was no longer than the present one. In a simulation with 232 addresses a
gateway that was off for 10 minutes has a host again within a minute, and 10 of 30 within
3 minutes; before, that took 35 to 41 and 41 to 45. After 3 hours it is as quick; when that way was
forgotten after an hour it took 15 to 25. With 12 gateways that never come back, ten hosts are
through it within 3 minutes, or 7 after 3 hours. Who was away for longer waits its turn.
A host whose way is too long for one that waits looks again after 15 s.

**Spreading.** An answer also has the number of connections on the busiest host of the
way. If a way as good and as short carries clearly fewer, a host moves by chance, so
that about half the difference does. One that carries many moves only if it is worth
that, as those behind it follow. Before it goes, it asks on both ways how many they
carry now, and each host on them asks the next one first (`GET /way?now=7`; the number
falls with each). What an answer says without this is as old as the last looks of
all on the way: hosts went on leaving a gateway when enough had left, and then came back.

**A bad neighbour.** A way through which the link fails, ends within the hour, or
takes three times as long as promised gives that neighbour a strike: it is asked last,
for 10 s, then twice that, up to an hour, and for ten times as long nobody leaves a
working way for it. A gateway that was restarted may be used again after two minutes. A
host judges only by its own link, never by what others say.

## What was tried

`scripts/relaylab heal`: 30 hosts and a server as 31 machines on one Linux. Two
gateways reach the server, 10 hosts reach the gateways, 10 only those, and 8 only two
of these: three hosts between them and the server. They run `internal/relay` with the
product's own link; the prototype before it is there to compare. Time until **every**
host that could be online answered the server again, and stayed so for 12 s.
Yggdrasil's library had the same machines, and only had to answer packets, not to open
links (its first start took 62 s, and it could not be tried as a program, as the
machine has no IPv6):

| What happened | internal/relay, 6 runs | Prototype, 5 runs | Yggdrasil, 3 runs |
|---|---|---|---|
| All restarted at once; the same without any address | 1.1–1.5 s; 2.5–2.8 s | 1.2–1.4 s; 0.9–1.8 s | 6.4–8.3 s |
| A gateway killed; 8 hosts killed | up to 1.3 s; 1.4 s | up to 1.2 s | up to 1.7 s; 3.5–4.0 s |
| A gateway without power | 3.7–5.0 s | 10.5–11.8 s | 2.9–3.0 s |
| A gateway loses only its cable to the server | 4.6–6.0 s | 9.4–12.4 s | 7.0–9.9 s |
| Network cut in two for 60 s, after the join | 0.6–1.0 s | 0.7–1.4 s | 2.8–6.6 s |
| Server away for 60 s, after its return | 1.5–13.4 s | 2.1–6.6 s | 2.3–3.0 s, once 62 s |
| A host offers the best way and drops all; sends hosts astray | up to 0.7 s; none noticed | up to 1.0 s; none noticed | |
| … goes silent after 5 s; delays all by 2 s | up to 8.5 s; 1.3 s | up to 14.8 s; 26.6 s | |

A host with a certificate of another project got no way. Experiments 1 and 2, with one
relay, still hold: today's agent and server work through such a pipe unchanged, and it
sees the server's name and nothing else.

What it shows:
- What says goodbye (a program killed, a restart) is repaired in about a second. A
  cable pulled or a machine without power says nothing: that takes 4 to 6 s, some
  seconds more with a terminal open. Today it is 37 s.
- The price of noticing it early is one small question every 2 s: by calculation about
  11 MB a day for each host, and as much again on each host it passes.
- **Terminals and running downloads end** at each repair, for all hosts behind the
  break. Uploads over 8 MB go on.
- After a failure all are on the gateway that was left. In a simulation with 17 hosts
  a third had moved back after 7 minutes in half of the runs and after 24 in the worst
  of 60, and none with a terminal open was moved. After that it was quiet.
- A server silent for 6 s, a line that swings between 0 and 0.6 s, and a cable out for
  1.5 s ended no link with a terminal open, in the same simulation.

`scripts/relay_nettest` does it with the real server and agents, five in containers: a
host without its network is back in 2 to 5 s, 0.2 to 1 s after its gateway was killed. A
new host enrolls, is upgraded and rejected behind another one. The same goes with two
servers, and with the release before on the other side.

With `--rare --old` it does what is seldom: the old server is put back while a host is cut
off by the switch or has lost the server, hosts move to another project, and that is
deleted. All were there again, and no host carried one of another project.

`relaylab heal -hosts 100`, one round, as many programs on 4 processors: all were back in
every case, 3 to 7 s after a restart of all or a gateway killed, 11 to 14 s after a
gateway lost its power or its cable, 6 s after the server returned, 18 s with a host that
delays all.

**Before the release**, still to be tried:

- Windows, macOS and BSD: only built so far. The Windows firewall, and the service with
  `--no-relay`.
- IPv6: the machines of the tests have none. The search is IPv4 only.
- Wireless lines, and laptops that sleep.
- More than 100 hosts. With 200 on 4 processors the machine was too busy to
  measure, and 132 of them were behind one host, more than the limit.
- A day of running with random failures; memory and open files at its end.
- Deleting a project in the UI, once projects with hosts can be deleted: tried by
  removing its rows. Moving a host is tried: a new enrollment with an empty data
  directory.
- A new host without a certificate over several hops, outside of memory.
- The UI in a browser on the release's code: the switch, the mark, a host that refuses,
  the topology, the commands in both install dialogs, both languages.

## An existing library instead?

| | For | Against |
|---|---|---|
| Yggdrasil | Finds ways by itself, proven. A connection survives a change of way, so a terminal would only stop for some seconds. Notices a silent host in 3 s | It connects every machine with every machine, not only with the server; a network device and root, or a second TCP/IP in the agent; its own keys, which know nothing of our projects and revocation. 10,000 lines |
| libp2p | Finding hosts and one relay | Its relay is one hop. The part we need would still be ours |
| WireGuard; Babel, B.A.T.M.A.N. | Proven | The first finds no ways, the others change the machine's routes and are mostly for Linux |
| The mesh Platypus had until v2.0.0 | Existed | Every host told all about all; 4,560 lines, and no agent joined it |

The self-organising part is small because there is one destination. A library would
replace part of it and bring a network that then has to be locked again. So it is
our own. The price: terminals and downloads end when a way breaks.

## The hard questions

**Revocation while the server is away.** A host cut off from the server cannot know
what was revoked since. Until it is connected again it may take a revoked host as next
hop, for at most the life of that certificate (90 days). That one can slow or cut its
connection, not read it, and the server still refuses the revoked host itself. Once
connected, the list from the server decides.

**A new host** has no certificate. Making an install command also makes a **ticket**,
if the switches are on. It is good for an hour, or until the command is revoked. The
hosts that carry others hear its SHA-256 from the server, at once or after 13 s at most,
and take it instead of a certificate. The answer has one more command for each address of
such a host. It names that host as a proxy, which is what a relay is to `curl`, and
always checks the server's certificate. Then all is as usual: the script with the token,
the download checked by its SHA-256, enrolling sealed to the server's key, approval. The
agent keeps the host it came through as the first next hop. Not for Windows yet, whose
own tools cannot use such a proxy, and the new host needs `curl`.

**A taken-over host** can carry badly, and is left; [more](mesh-security.md). It sees who talks to the server,
when and how much. It can reach the server's port and other hosts' relay port, nothing
behind them.

**Limits.** 512 connections carried, 128 for one neighbour with all behind it, 8 hops,
4 KiB and 10 s for a request. Who is full says so and the next is taken, unless somebody
else takes much more: then one of those connections ends. So at most 128 hosts can be
behind one host that is itself behind another. With more, some stay offline, or take turns.
A site like that needs a second host at each step, with room for all if one fails. A mark on a host says that it
never carries others. The host itself can refuse too (`--no-relay`): then its agent does
not open the port, whatever the server sends.

**Return of the server.** Each host waits a random time, up to 20 s, before it tries
again. With thousands of hosts behind others the server has to send a longer one; not
tried.

**Switched off.** The list from the server says so. A host goes on for 10 s, as those
behind it hear it by way of it, then closes its port and forgets all hosts. One that got
there through another is cut off now. It closes its port too, but keeps the hosts it knows
so that it is back when this is switched on again. It asks 16 of them about once a
minute, also after a restart, and searches as seldom: it must not look like a port scan by
something that is off. The server itself it tries as often as any agent. So it is back a
minute after the switch, and a host behind it another minute later. A failure while this is
on is repaired as fast as before. Should a host go on carrying, the server ends the links
through it 15 s after it said that this is off.

**Behind a proxy.** A host with a proxy in its environment has a way, and takes no part.

**Old and new.** An agent or server without this goes on as before, beside others that
have it; the old agent is not offered as next hop. A server that is put back to the
release before does not know the switch: hosts that were on stay on, with the list they
have, until a newer one says otherwise. **Upgrades** go from the outside in, a host that
carries others last. **Replicas** tell each other of a switch, a ticket or a rejection
at once; if that fails, the others find it in the database after 13 s. **Windows:** a
firewall rule for the port, else a host can use others but not carry them.

**The UI** has the switch under *Settings → General*, the mark in the menu of a host, and
the commands for a new host below the usual one. The topology shows the way each host
really has, and how many are behind a host; what went offline with a host stays behind
it. **Alerts:** a host that is offline is one alert that counts those behind it, not one
for each; `host_indirect`, off by default, is about a host that has not reached the server
directly for 10 minutes. **Measured:** changes of way, strikes, hosts carried, refusals, bytes.

## The boundary, and the steps

`internal/relay` knows neither database nor UI:

```go
func New(Config) *Relay                                     // identity, server, state file, limits
func (r *Relay) Dial(ctx) (net.Conn, Way, error)            // to the server, by the best way; for all three HTTP clients
func (r *Relay) Watch(ctx, Way, Link) error                 // the link is up: carry others, and return when it should end
func (r *Relay) Learn(List)                                 // from the server: hosts, revoked, may I carry
func (r *Relay) Wait(ctx)                                   // until a neighbour has a way
func (r *Relay) Serve(net.Listener) error                   // for the others
func (r *Relay) Search(ctx, port) error                     // in the local networks
```

1,600 lines and 1,100 of tests. Server: a switch for
the deployment, one for the project, a mark on the host, and the list as a stream
type of its own, sent when a link begins, and at once when a person changes something (at
most 13 s after any other change). An agent hears
of 256 hosts at most: those of its own networks first, then those that others go through.
The mesh Platypus had goes before v2.0.0, all but
the table `mesh_link_stats`, which a later release drops.

0. `internal/relay`, without an agent that uses it. Done.
   Then the agent (`internal/agent/ways`) and the server, with the switches in the API
   only: steps 1, 3 and 4. Done.
1. The agent notices a dead link in about 10 s, not 37. Useful for every host.
2. The agent keeps an address given at install and uses it as next hop: one hop, named
   by hand.
3. The list from the server, the choice, the repair, several hops. Off by default.
4. The search in the local network; new hosts through a neighbour.
5. UI, alerts, upgrades from the outside in.
6. A security review by somebody else: done, and what it found is repaired. Then the list
   [before the release](#what-was-tried).

**Tests.** Every CI run: rules and limits in one process with a clock of its own and
hostile neighbours, some seconds. Each night, and when the relay, the link or the lab
change: `relaylab heal -small`, 13 hosts in networks of their own and one round, 2.5
minutes. At the same times `scripts/relay_nettest`: the real server and agents in
containers, with hosts taken off its network. Still to come, each night: 30 hosts, all cases five times, the last released
agent among them. By hand before a release: 24 hours of
random failures, Windows and FreeBSD.

## Decisions

| Question | Decided |
|---|---|
| Our own code or Yggdrasil | Our own. A change of way may end terminals and downloads |
| Which hosts carry others, once it is on for a project | All, except those that are marked. Any host left can become the way; every host opens a port in its network |
| May a host that knows no address any more search its local network | Yes. A monitoring system there may report the unknown packets |
| When may a new machine without a certificate connect through a host | Within an hour after an install command was made in the project. Who is late makes a new one |
| Who switches it on | An administrator of the server once, then each project for itself |
| When the old mesh goes | Before v2.0.0 |
