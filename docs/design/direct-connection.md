# A direct connection between a computer and a host (#646)

**Status: trial, not decided.** Is it worth building? **Yes, but a small version,
and only if a test on the owner's own networks succeeds first**: file copies of
`platypus-cli`, nothing else. The code of the trial is in [`trial/646`](../../trial/646/README.md).

## What others do and reach

- **Tailscale** starts every connection through its relay (DERP) and
  [moves it to a direct one](https://tailscale.com/docs/reference/connection-types.md)
  if small signed packets (["disco"](https://github.com/tailscale/tailscale/blob/main/disco/disco.go)) get through. It says
  ["well north of 90%"](https://tailscale.com/blog/nat-traversal-improvements-pt-1) are direct, but not how it counts.
- **libp2p** (DCUtR) has the best public measurement, 4.4 million tries:
  [70% ± 7.1%](https://arxiv.org/pdf/2604.12484), after the 29% that failed earlier were left out.
  A [later look by kind](https://probelab.io/blog/can-libp2p-punch-through-nats/): 83% behind a NAT that keeps its port, about 40%,
  in doubt, behind one that does not ("symmetric").
- **WebRTC** (ICE, [RFC 8445](https://www.rfc-editor.org/rfc/rfc8445.txt)) tries all pairs of addresses. **WireGuard** follows a peer that
  [changes its address](https://www.wireguard.com/#built-in-roaming); tools around it have to find the first one.
- **Carrier-grade NAT**: [symmetric at best in 40% of mobile and 11% of other networks that have it](https://ar5iv.arxiv.org/html/1605.05606) (2016).
- **Mainland China**: we found no measurement of NAT, only single reports, such as
  [one that counts ports up](https://github.com/GuoWQ222/Queqiao/pull/3). IPv6 is common: [869 million users, 71% of mobile and 32% of fixed traffic](https://www.news.cn/info/20260729/e3793c4b1c3a428bb365a1f5a2b64513/c.html).

## What was measured

Network namespaces with nftables on one Linux, 20 ms there and back, 10 tries for each pair.
**No real network was tried.** All NATs here also refuse strangers, as most do. "Ready" is
from the wish to the open QUIC connection, median. Copies start through the
relay after 0.13 s and move over by themselves.

| Computer and host | Direct | Ready |
|---|---|---|
| Both NATs keep one port for all targets, the same or another as inside (3 pairs) | 30 of 30 | 0.13 s |
| The same, behind a second NAT on one side | 10 of 10 | 0.13 s |
| One keeps its port, one counts up (nobody else uses it) | 20 of 20 | 0.13 s |
| One keeps its port, one takes another for each address, or any (4 pairs) | 0 of 40 | |
| … any port, with 256 sockets and 500 guesses a second, either side | 20 of 20 | 0.6 s, at most 1.4 s |
| Neither keeps its port (6 pairs) | 0 of 60 | |
| Any port on one side, the host has an open UDP port | 10 of 10 | 0.13 s |
| UDP blocked on one side | 0 of 10 | |
| IPv6 on both, each firewall refuses strangers, hard IPv4 NATs | 20 of 20 | 0.4 s (slow, emulated) |
| IPv6 on one side only, hard IPv4 NATs | 0 of 10 | |
| **Speed**, relay on 5 Mbit/s; own lines 50 and 100 Mbit/s | **47 and 94 Mbit/s** | relay: 4.4 |
| **Processor** for 1 GB without limits, computer and host | 3.5 s and 3.0 s | plain TCP: 0.4 and 0.5 s |
| NATs forget after 10 s, 25 s of silence | goes on; without keep-alive a gap of 2.2 s | |
| Computer or host gets another network during a copy | goes on after 2.2 s, all bytes right | |
| The right ends; the server is away (limit set to 3 s) | host cuts within 0.1 s; after 3 s | |

1 GB takes 30 minutes at 4.4 Mbit/s and 3 at 47. At 94 Mbit/s QUIC took a quarter of a
processor core.

## What it means for the product

**How.** The CLI asks for a copy as today. The server checks the right, writes the transfer and the
activity log, and tells host and computer of each other: addresses, and a public key that each made for this
one copy. The host gets the order (which file, from which byte) **from the server only**. It never
takes a path from the computer.

**Where and how much** (estimate): `internal/direct` (700 lines), agent (300), server with
settings and log (500), CLI (350), UI and texts (250), and about 1,500 lines of tests. Measured: agent and CLI
grow by 1.8 and 2.0 MB (7% and 9%). One dependency, `quic-go` (MIT), which the server already contains; agent and CLI do not.

**Ports.** The server needs one UDP port, to tell each side its address. Behind a proxy or tunnel for HTTP
only it has none: then IPv6 or an open port on the host is left. A host needs no port, and may have
a fixed one, opened by hand, which works with every NAT on the other side. Windows [lets answers in](https://learn.microsoft.com/en-us/windows/win32/fwp/ale-stateful-filtering)
for 60 s after a packet went out, so only a fixed port should need a rule. macOS may ask. Not tried.

**Log and rights.** The server knows who, which file and when before the first byte. The number of bytes comes from the host. When a right ends, the host
cuts, whatever the computer does, and also after 30 s without the server. Terminals stay on the
server, so recordings do not change. Port forwarding needs the server's word for each connection: later, if at all.

**What an attacker gains.** Each side learns the other's public address, and its private ones if they are sent.
A user with the right could name addresses for the host to send to. So the server passes on only the public
address that it saw itself, and private ones only if both sides share a public one. The trial sent about 50 packets of 64 bytes to each of at most
16 addresses. The server answers only signed questions, never with more bytes than it got, so it amplifies nothing.
At a fixed port, strangers can reach the host's QUIC code. All this is off by default,
with a switch for the server and the project, and `--no-direct` on the host.

**Browser.** Only with WebRTC, one more large library in the agent.

## Recommendation

1. **First the test at home**, about an hour: `trial/646` between two or three hosts and the networks one really
   uses, the phone too.
2. **If at least half of these pairs go direct at three times the speed or more**, build copies of single files, both directions,
   CLI only. IPv6, an open port and hole punching are one mechanism: leaving out punching saves some 200 lines, not the work on rights and log.
   Not the 256 sockets: that looks like a port scan.
3. **If not, leave it.** More bandwidth for the server helps everybody, the browser too. A relay of one's own
   needs the same work on rights and a faster line; hosts that
   [carry others](mesh.md) lead to the same server.

**What would change this:** towards more, if forwarding is what is slow, or many hosts have IPv6. Towards nothing, if
carriers slow UDP down, if the hosts' upload is not much faster than the server, or if the server cannot have a UDP port.
