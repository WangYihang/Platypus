# New hosts join by themselves, with a join key (#680)

**Status: built, off by default. Reviewed twice by somebody else on 2026-12-25** (at c8b903b9 and 38602da4; the repairs were looked at in 3d1acf36). It rests on
[hosts that find their own way](mesh.md) and what is said there about
[a host in between](mesh-security.md).

**In one sentence: `platypus-agent join <key>` finds a host of the project in its network, proves to it that it has a
key, and enrolls through it; that host learns neither the key nor what is said to the server.**

Terms: the **new host** has the key and no identity. A **host** is enrolled, has a link and carries others. A
**stranger** is any other machine in the network. **S** is the server's Noise key that every agent pins.

## The key

`pjoin_` and base64url of a small JSON:

| | |
|---|---|
| `k` | The public key S, 32 bytes. Not its hash: that is as long, and the request to enroll is sealed to the key itself |
| `t` | An enrollment token, `plt_<id>.<secret>`: 100 random bits |
| `s` | Optional: `host:port` of the server |
| `a` | Optional: up to 8 addresses of hosts, for networks where the search finds nobody |

It names no project. Where the server is, and the CA of its certificate, the new host learns from the sealed answer.

**One mechanism.** A join key *is* an enrollment token, a row of `enrollment_tokens` with its count, end, revocation
and history, and one more row in `join_keys` with what only a join key has. It is redeemed by the same request at the same
place. The list of enrollment tokens leaves them out, as they have a list of their own.

From the secret comes the **door**, `HMAC-SHA256(secret, "platypus join door 1")`. The secret does not follow from the
door. The server gives the doors of a project's good keys to those of its hosts that carry others, and to nobody else.

## The way in

Rounds, until one succeeds. In each: the server's address if the key has one, then the search, then the fixed addresses.

```text
new host                                   host of the project                    server
   |-- UDP to 239.255.74.20:7420 ------------>|                                      |
   |   "platypus+" N  MAC(door, ask, N)       |  knows a door that fits? else silent |
   |<-- "platypus=" port MAC(door, say, N, port)                                     |
   |== TLS 1.3, ALPN platypus-join/1, certificate without a name =====               |
   |-- GET  Proof: MAC(door, new host, exporter) ->|                                 |
   |<- 200  Proof: MAC(door, host, exporter), Server: host:port                      |
   |-- POST the sealed request --------------->|-- POST /api/v1/agents/enroll ------>|
   |<- the sealed answer ----------------------|<------------------------------------|
```

N is 16 random bytes, new for each question. The exporter is that of the TLS connection (RFC 5705).

- **It asks for the right server** by a MAC with the door. To a stranger the question is random: neither key, server nor
  project, and two questions of one key cannot be told to belong together. A stranger learns that a machine looks for Platypus.
- **It recognises a real answer** by the MAC over its own N. A made-up answer, or one recorded earlier, is dropped before
  any connection is made.
- **Nothing is said before the other side has proven itself.** Both proofs are bound to the TLS connection, so passing them
  on to somebody else is worth nothing. Who passes on the whole connection is a cable.
- **The server is proven once more**, by S. The request is sealed to S, and only S can answer it. So a host of the project
  that was taken over, and knows the door, can refuse, delay or lie about a refusal, but not enroll the new host elsewhere. That is
  why a refusal never ends the attempts.

**Directly**, to the address in the key, the certificate of the HTTPS outside is not checked: the key has no CA, as it would
be ten times as long. What protects is the same seal as behind a proxy that ends TLS. The link after it checks
the certificate, with the CA from the sealed answer.

## What a host does for a new one

Not a pipe: **it takes one sealed request and sends it itself, to its own server, to the path for enrolling.** So with a
join key nobody reaches the sign-in page or the API through a host. This is less than the
[ticket of an install command](mesh-security.md#a-new-host) gives, as that has to load a program.

| | Limit at each host |
|---|---|
| Size | 64 KiB there, 128 KiB back |
| Time | 10 s to prove, 30 s in all |
| At once | 16 of them; they never take the place of a host that is carried |
| Rate | 120 requests to the server in a minute. Questions: 4 a second from one address, 500 a second checked and 50 answered in all, and nothing is answered before the MAC fits. The answer is shorter than the question |
| Who | Only while its own link is up, only for doors that the server told it, only in its own networks (UDP) |
| Without a door | 256 connections, 32 of one address, 10 s, as before |

**What it learns:** the address of the new host, when, and that it has a key of *this* project. The issue says "neither the
key nor the project"; **that sentence is corrected here, and the owner accepted it:** not the key, but that it is one of its own project. Every host of the server could answer instead, and would then not
know the project. But then a host of one project would work for another, and whoever knows S could use every host. Hosts of
other projects, and strangers, learn nothing.

## What a key allows

| | | Why |
|---|---|---|
| End | 30 days if nothing is said. Longer, or none if that is chosen explicitly | A key in an image is copied, and one without an end is forgotten. But an image can also be in use for years: so it is a choice, with a warning |
| Hosts | 100 if nothing is said. More, or any number if that is chosen explicitly | The same |
| Networks | Optional, up to 16. Compared with the address that the **server** sees: that of the new host, or of the host it came through | What a new host says of its own address is only its word. Behind a proxy the server must [know it](../configuration.md), else it sees that one |
| Tags | Up to 16, set at once | A tag can decide [which hosts a member sees](access-by-tag.md). A key with such a tag needs `projects:settings`. If a tag gets this meaning later, a key made without that permission does not set it any more |
| Approval | None: the key is the approval | The goal of the issue. End, number and networks hold instead |
| Revoked | At once at the server; the hosts forget the door at once, or after 13 s. Hosts that joined stay | |

Making, listing and revoking needs `hosts:enroll`, as for install commands that approve by themselves. A project has 32 good keys at most: each
question is tried with each door.

**The switch** `join_enabled` of the project is off by default and needs `projects:settings`. Off: no key is made, none is
taken, hosts get no doors. The search also needs *Hosts behind hosts*, for the server and the project, as the hosts answer on its port and the
new host may need them afterwards. Without it a key must have the server's address: making one without is refused with the reason, and the dialog always puts it in and says so,
as such a key would never work.

**Shown once.** The server keeps the hash of the secret and the door. With a copy of the database one can knock at hosts, but not
enroll.

## Clones, repetition, restart

- **Each host has its own identity.** The image has the key, never an identity: the private key is made in memory
  when a host has proven itself, just before the request. Clones with the same machine id are hosts of their own, as today. Whoever makes the image must
  not start the agent before; the guide says so.
- **A request that is sent again** does no harm: the server notes the public key of each use. The same one gets the same certificate again,
  within 10 minutes, without another use or host. The answer can only be read by who made the request. So whoever carries it
  cannot use up the key, and a new host whose answer was lost asks again with the same key.
- **The agent restarts in the middle**: what is needed later (server, CA, first host to go through) is written before the
  identity, and the identity becomes valid last. If it ends after the server enrolled it and before the answer arrived, one use is lost and
  a host that never connected stays in the list. The private key is not kept for that case: a copied disk would
  give two machines one identity.
- **An identity wins over the key.** The same command can stay in a service: after the first time it only connects. A key for another
  server changes nothing then; it says so in the log. If the certificate expired, the key is used again while it is good.
- **Removed or rejected hosts** do not come back by restarting. Somebody with a key that is still good can delete the data and join
  anew. The dialogs that remove or archive a host say so while the key it joined with is good, and offer to revoke that key first. It is not chosen
  beforehand: the key may be in an image that others still need. Only who may see join keys (`hosts:enroll`) gets this.

## When nobody answers

The agent says what it tried and what to check, and goes on. Pauses begin at 2 s and double up to 5 minutes, each between half
and all of it, so that 50 machines do not ask together. The answers of a round are tried in random order, 8 at most. A refusal of the server (revoked, expired, used
up, wrong network, switched off) is said in words. It is tried again all the same, see above.

## The server's address changes, and hosts that have an agent

The same rules as for the [install command](server-addresses.md):

- A key for an address that the server does not know adds it to the server's list. This needs `admin:settings`; others are told who can do it.
- The sealed answer has the address of the key, or the current one if the server gave the old one up. So **a key with an old
  address still works where a host of the project answers**. Where only the address leads to the server, the image needs a new key.
- After that the host is told all addresses, as every host. The address of a key in a file is then tried after all others, as the file is
  read at every start and may be older. `join`, `--join-key` and the installation of the Windows service put it first.
- Another port is another address: for the server's list, and for what a new host is told. The names of `--agent-hostname` and
  loopback always mean this server, with any port, as a proxy in front of it may have its own.
- On a host whose agent belongs to the server of the key, `join` enrolls nothing. The agent gets the address in the key; without one nothing
  is changed. For root and administrators this also holds if that agent, of root or the Windows service, has another data directory than their own default: it
  is looked for, and the command goes on there. The same is so for an install command. If the service is stopped, it is installed again as it is. An agent of another server is refused.
- If the agent there has no good identity, as its certificate has expired or its own key has ended, it is given the key, starts again and joins. An
  expired agent looks only once an hour by itself, and an agent whose key file is gone stays for this. `PLATYPUS_DATA_DIR` or `--data-dir` is the way to a second agent.
- An ordinary user beside an agent of root (Linux, macOS) or the Windows service is refused, as they would enroll the host a second time.

## Limits, honestly

- **One network segment only.** The question is a multicast packet for IPv4 that no router passes on. **AWS, Azure and Google
  Cloud do not pass on multicast or not by default**, nor do many wireless networks and overlay networks of containers. There the addresses in the key are needed, with TCP port 7420 open to them.
- Somebody in the network can flood hosts or new hosts so that joining takes longer, and can see that and when it happens. A recorded
  question that is sent again, with many false addresses, uses up the answers of a host for that second. The fixed addresses in a key do not need any.
- The firewall of a new host has to let the answer in: it comes from the address of the host, not from the multicast address.
- **A key that ends stops an image silently:** the machines say so only in their own logs. The page of the keys warns in the last week (or the last
  quarter of a shorter time) and from 90 % of the hosts on. It sends no message.
- If *Hosts behind hosts* is switched off later, keys without the server's address find nobody until it is on again. The project's
  switch names these keys before it is switched off, and the server's switch says it in general.
- **An expired certificate** is replaced with the key only when the agent starts the next time, and only while the host still has the key. Else `join` with a good key is needed.
- **Whoever has the key can add machines of their own** until it ends: such a host has a certificate, is told the addresses of up to 256 hosts,
  and can offer to carry others. It cannot read their connections. Keep a key like a password.
- On the command line the key can be seen by other users of the host. Use the file.
- A new server key ([rotation](../agent-link.md#rotating-the-server-key)) ends all join keys once the old one is retired.
- The agent program must be on the host already.

## Parts

| | |
|---|---|
| `internal/joinkey` | The key as text, the door, the MACs: for both sides |
| `internal/relay/join.go` | The host: answers questions, takes the request, limits |
| `internal/relay/joiner.go` | The new host: the search, the proof, the way for the request |
| `internal/agent/join` | The new host: rounds, pauses, what it says |
| `internal/cmd/agent/join_key.go` | Where the key comes from; before anything else at the start |
| `storage/join_keys.go`, migration 000151 | `join_keys`, `join_uses`, `projects.join_enabled` |
| `operations/ops_join_keys.go` | Make, list, revoke, the switch |

## Tried

`scripts/join_nettest/run.py`, real programs in containers. The new hosts were in a network from which only one host reaches the server.

| | |
|---|---|
| `platypus-agent join <key>` | Online at the first look; again after a restart with the same command |
| 20 clones of one image, same hostname, at once | All online after 4.6 s, 20 identities, 20 uses. One more is told that the key was used up |
| A stranger that answers falsely | No connection to it. What it saw is random; beside a real host, the new ones join as fast as without it |
| The same stranger asks again what others asked | It gets true answers. The next new hosts do not believe them, as their questions are others |
| A stranger floods a host: 1.4 million packets and 28,000 connections in 60 s | Five hosts join meanwhile, within a second. The host stays online with 51 MB, and answered 112 times |
| Revoked, expired, switched off, used up, wrong network | Not joined. The first three get no answer, as in an empty network; the others are told why |
| Killed three times while joining, 12 hosts | All online after the last start |
| The server gave up the address in the image | Joined through a host, and knows the current address |
| `join` on a host with an agent in another data directory, as root and as an ordinary user | Not enrolled again; it says so |
| `join` with a good key beside an agent that tries with a revoked one | That agent takes the key and joins |
| `join` beside a service whose certificate had expired (45 s for the trial) and whose key file was deleted | The service takes the key and is online within seconds |
| The server moves while the answering host runs | That host goes on to pass new hosts on, to the new address |
| No multicast | It says what to check. With the address of a host in the key it joins |

On a real Windows machine, at 00f118c3, beside the service: `join` as administrator with and without an address in the key, and an install command without
`--service`, add no second host; with a key of another server nothing is changed; a stopped service is installed again; a service whose addresses are all dead gets
the new one from a key file; one with a revoked key takes a good one and joins; an ordinary user is refused. Since then an agent that is given the address
it uses does not start again; that is not tried there yet, nor is an expired certificate.

Not tried yet: macOS, real clouds, IPv6 only.

## Decisions

| Question | Decided | Why |
|---|---|---|
| Hash of S or S itself in the key | S | As long, and needed before anything can be sealed |
| Who may answer | Hosts of the key's project only | Projects stay apart; a proof that means something |
| Pipe to the server, or one request | One request | Whoever has a door reaches nothing else |
| What to say in the clear | Nothing that identifies | A list of key ids in the question would let anybody recognise an image |
| Delete the key file after joining | No | It may be a mounted secret or shared. The guide shows how to do it |
| Keys of a person who leaves the project | They stay valid, also if the person is deleted, and still say who made them. The dialogs name them | Images depend on them, unlike display links and scheduled scripts, which end. The person may have kept a copy, so somebody has to decide |
| Read a key from a fixed path without being told | No | On Windows any user can create such a file |
| Refusals end the agent | No | The host between could say so falsely |
| Windows service | Keeps its own copy of the key in its private directory, joins by itself, and deletes the copy | Installing must not fail because nobody answers at that moment |
| Commands of `platypus-cli` | None | It has none for enrollment. The API and its clients have everything |
| Plugins of the key | Not in it: the required ones, more on the page of the host | Keeps the key and its dialog small |
