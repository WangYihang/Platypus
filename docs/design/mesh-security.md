# What a host in between can learn and do (#595)

For the security review of [hosts that find their own way](mesh.md), which starts
here. It is about `internal/relay`, `internal/agent/ways` and `internal/operations/relay.go`
as they are now. All of it is off by default.

Terms: **A** has no way of its own, **B** carries it, **G** is the last host before the
server. B and G may be the same. The attacker has root on B, so B's certificate and
key (A4 in the [threat model](threat-model.md)), or is only in the same network (A7).

## What it carries

B passes on the bytes of A's own connection to the server and has no key for them:

1. between A and B: TLS 1.3, both ends with a certificate of the project;
2. in it, from A to the server or to the proxy before it: HTTPS;
3. in that, for the agent's link: Noise, to the server's pinned key.

B can open the first layer only. With B taken over, the second and third remain. For
enrolling it is the same. A download of an upgrade has the second layer, and the
signature of the release.

## What B learns

| | |
|---|---|
| Who | The name (agent id) and project id of A, from its certificate. The names of all hosts behind B on that way (`Via`), and before it (`Path`) |
| Where | Addresses of the hosts it asks or carries; from the server, those of the project's hosts that carry others |
| Which server | Its name and port. All hosts of the project have that |
| When | Each connection's start, end and every packet: when a host is on, when somebody works in a terminal |
| How much | Sizes in both directions. Nothing is padded. So a file transfer, a terminal and an idle link look different, and typing can be seen as such, not what is typed |

It does not learn users, commands, output or file names.

Somebody in the network without a certificate learns that a relay is there: the port,
the search on UDP 7420, and the certificate of the host, which a TLS server shows
before it asks for one: agent id and project id.

## What B can do

| | What happens | What stops it |
|---|---|---|
| Change bytes | The connection breaks | Layers 2 and 3 |
| Pretend to be the server | A refuses it, and gives B a strike | A proves each way with a TLS handshake with the server before it uses it (`Probe`, which the agent has to supply) |
| Drop all, or go silent | A looks for another way after 1 to 4 s, and ends the link after 10 s at the latest | The question every 2 s |
| Delay all | A leaves B after three slow answers, if another way is better | The same |
| Slow down only large transfers | **Not noticed** while the small questions stay quick | Nothing |
| Choose moments: cut a link each time a terminal opens, by its size and times | Seen as a failing neighbour; asked last for up to an hour | Strikes, by the name in the certificate |
| Attract hosts by a false time or load | A false time is noticed by the proof. **A false load is not**: idle hosts move to B, and B sees their sizes and times | Hosts that work are not moved; after a strike hosts come ever more seldom |
| Lie about the path | Only the next hop is proven, by its certificate. The other names in `Path` and `Via` are what hosts say, so the UI must not show them as proven | |
| Be the only way | It can cut A off for as long as it likes | Nothing, as if somebody pulled the cable |

An attacker with certificates of several hosts has as many names, and strikes count for
each of them alone.

## What can be reached through a host

**B connects to the server's address and to relays it knows, never to an address
from a request.** `serve` compares the host of `CONNECT` with B's own `Config.Server`
and answers 403 to all else; `pipe` dials `Config.Server`, or the address of B's own next
hop. The request has no part in it. `TestRefusals` tries
another host and another port.

Four things that this does not say:

- **It is the server's port, not only the agent link.** With the certificate and key of
  a host, somebody in a closed network also reaches the sign-in page and the API
  there. If a proxy or CDN before the server has other sites on the same address, they
  are reached too: B cannot see which one is asked for.
- **The name of the server is looked up by G.** Who can change G's DNS answers can lead
  the connection to another machine, on the same port. A notices, as in "pretend".
- **The next hops come from the server's list, the install command and the search.** An
  answer to the search is not proven: a machine in the local network can make a host
  *that has no way* open a TCP connection to any port of a sender in the same network
  and send the start of a TLS handshake. Nothing more, as no certificate follows.
- **The addresses in the server's list come from the hosts themselves.** The server takes
  only the relay's port, 7420, and no loopback or link-local address. So a host that was
  taken over can make others of its project open a TCP connection to that port of any
  machine they reach, and start a TLS handshake that fails there.
- **B itself, taken over, reaches what its network lets it reach**, with or without
  this. New is that the relay ports of other hosts must be open for it.

## What it can use up

| | Limit |
|---|---|
| Without a certificate | 256 connections in all, 32 for one address, 10 s. A machine with 8 addresses, easy with IPv6, can take all places; what is carried goes on |
| With one | 128 connections and 8 questions at each host, 4 KiB for a request, 8 hops |
| By way of several others | A host that is full ends a connection of the branch that takes most, for one that takes less than half as many. Each names who passed it on (`Via`), the last name is checked against the certificate, and names count only within the share of the neighbour that gave them. So naming others hurts only oneself |
| By saying nothing | What is carried ends after 5 silent minutes; a link asks every 2 s |

## Changed at the server

All hosts behind G come from **G's address**. What the server decides or shows by address
then means G: limits for wrong tokens, the address of a host, the activity log. The
agent id is proven as before.

## Revoked and rejected

The list names the hosts that the server refuses (archived, rejected) and the serials of
revoked certificates. Neighbours refuse both, and end what they carry for such a host. For
a revoked certificate of a host that has a newer one, they end nothing: the server ends
that link itself. A host hears of a change after 13 s at most, if it has a link.

## Open before the review

1. Whether the server's port should have a way to accept only the agent's requests from
   gateways. It would need a port or a name of its own.
2. Limits by address at the server, with many hosts behind one gateway.
3. Revocation while the server is away: see [mesh.md](mesh.md#the-hard-questions).
