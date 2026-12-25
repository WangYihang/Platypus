# What a host in between can learn and do (#595)

For [hosts that find their own way](mesh.md). A review by somebody else is done, and
what it found is repaired. It is about `internal/relay`, `internal/agent/ways` and `internal/operations/relay.go`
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
| Delay all | A leaves B after three slow answers, or some seconds after the start if it was slow at once, if another way is better | The same |
| Slow down only large transfers | **Not noticed** while the small questions stay quick | Nothing |
| Choose moments: cut a link each time a terminal opens, by its size and times | Seen as a failing neighbour; asked last for up to an hour | Strikes, by the name in the certificate |
| Attract hosts by a false time, load or number of hosts between | A false time is noticed by the proof. **A false load or number is not**: if B is about as fast as the way they have, idle hosts move to B and stay, and B sees their sizes and times, not the contents. This risk is accepted | Hosts with a terminal or transfer open are not moved, nor any host to a way that is measured to be clearly slower; after a strike hosts come ever more seldom |
| Lie about the path | Only the next hop is proven, by its certificate. The other names in `Path` and `Via` are what hosts say, so the UI must not show them as proven. How many they are decides which way a host takes, see the row above | Its measured time |
| Be the only way | It can cut A off for as long as it likes | Nothing, as if somebody pulled the cable |

An attacker with certificates of several hosts has as many names, and strikes count for
each of them alone.

## What can be reached through a host

**B connects to the server's address and to relays it knows, never to an address
from a request.** The host of a `CONNECT` is not even looked at, as hosts may know the
server by different names: `pipe` dials B's own `Config.Server`, or the address of B's
own next hop. Who asked for something else notices, as in "pretend".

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
  8 for a host, only with the relay's port, 7420, and none that is loopback, link-local,
  multicast or reserved, or where a cloud answers its machines. It does not know whether
  the others are the host's; the one it saw a direct link come from it puts first. So
  whoever has taken over a host can name 8 addresses of others. What happens there: hosts
  of the project that have no way connect to port 7420 of it, each about once a second as
  long as it has none, and send the start of a TLS handshake, some 1.5 KB, with nothing of
  the sender's choice in it. A host asks 32 addresses at once at most, those first
  that answered before. With thousands of hosts cut off at the same time that is thousands
  of connections a second for a machine that has nothing to do with this. A project's
  hosts seen in the last 7 days are named, so it ends with the host's rejection, or 7 days
  after it is gone; but a host that is cut off keeps the list it has until it is there
  again. If that was by the switch, it asks 16 addresses about once a minute.
- **B itself, taken over, reaches what its network lets it reach**, with or without
  this. New is that the relay ports of other hosts must be open for it.

## A new host

It shows a ticket instead of a certificate: 130 random bits, made with an install
command, good for an hour at most and gone when the command is revoked. The server
stores and sends only the SHA-256. All connections of a ticket end with it.

| | |
|---|---|
| Who has the ticket | Reaches the server's port through the hosts of the project that carry others, as with a certificate, and nothing else: it cannot ask for ways or carry. It says nothing about who may enroll |
| The new host cannot tell who the neighbour is | So anybody at that address sees the ticket, and can use it for its hour. The ticket is not the token |
| Can the neighbour read the token? | No. The link that is fetched and the script with the token are in TLS to the server. This command never skips the check of its certificate, unlike the usual one: it has the server's CA with it, and else uses the system's. The enrolling itself is sealed to the server's key again |
| Can it take the new host's place? | No, it learns neither token nor key. It can refuse, or be slow |
| Which switch | Without a ticket that is good, a relay ends a connection without a certificate in the TLS handshake, before it reads anything |
| On the new host | The ticket and the link are in the arguments of `curl` for as long as that runs, so its other users can see them. The link works once by default |

With a [join key](join-key.md) a new host needs no ticket: its neighbour takes one sealed request and sends it to the server itself.

A host that waits for approval has a certificate, so neighbours carry it. The server
refuses its link, as it does without this.

## What it can use up

| | Limit |
|---|---|
| Without a certificate | 256 connections in all, 32 for one address, 10 s. A machine with 8 addresses, easy with IPv6, can take all places; what is carried goes on |
| With one | 128 connections and 8 questions at each host, 4 KiB for a request, 8 hops |
| With a ticket | 16 connections for a ticket and 64 for all at each host. They never take the place of a host's |
| By way of several others | A host that is full ends a connection of the branch that takes most, for one that takes less than half as many. Each names who passed it on (`Via`), the last name is checked against the certificate, and names count only within the share of the neighbour that gave them. So naming others hurts only oneself |
| By saying nothing | What is carried ends after 5 silent minutes; a link asks every 2 s |

## Changed at the server

All hosts behind G come from **G's address**. What the server decides or shows by address
then means G: the address of a host, the activity log, and the limits for wrong
passwords and for opening forwarded ports. The link and enrolling have no limit by
address, so many hosts behind G do not lock each other out. Who signs in wrongly from
behind G makes G's address wait, for sign-ins only. The agent id is proven as before.

## Revoked and rejected

The list names the hosts that the server refuses (rejected; an archived one may come
back) and the serials of revoked certificates. Neighbours refuse both, and end what
they carry for either, as it need not be a link, which the server would end itself. A host hears of it at once if it has a link, and after 13 s at
most if a server missed the word of another.

## What stays

- **A host that waits for approval, or is marked, can still offer itself.** It has a
  certificate, and the search does not ask the server who may carry. The agent does not
  do it; one that was changed can. Waiting for approval it has no link, so it can only
  pass on what it reaches by itself, and learns what any host between does. Rejecting it
  ends that.
- **The ticket lives as long as its command, an hour at most, also when that was used.**
  Who sees it reaches the server's port through the hosts until then. Revoking the
  command ends it.
- **A host that was taken over learns the ids and internal addresses of up to 256 hosts**
  of its project, more if it reports other addresses of its own.
- **Hosts of a deleted project keep their port open** until the agent is stopped: their
  links end before they are told. They have no way then, so they carry nobody.
- **"Off" ends carrying on honest hosts at once** (10 s, so that those behind hear it). A
  host that was taken over can go on, for hosts that still ask it, about once a minute, or
  that were taken over too. It reads nothing, as before. The server ends a link through
  another host 15 s after it told the agent that this is off, each time again. It knows
  such a link only by the agent's own word, so not if both hosts were taken over.
- **Not decided:**
  1. Whether the server's port should have a way to accept only the agent's requests from
     gateways. It would need a port or a name of its own.
  2. Revocation while the server is away: see [mesh.md](mesh.md#the-hard-questions).
