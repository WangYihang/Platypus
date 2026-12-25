# A direct connection between a computer and a host (#646)

**Status: built small, off by default.** `platypus-cli cp` of one file, both directions, goes
directly if that is clearly faster, and else through the server as before. Whether that is safe was decided in a
laboratory of simulated networks ([the trial](https://github.com/WangYihang/Platypus/blob/55b565b29ee67b4534d896b23310e51e37d200aa/trial/646/README.md), not part of the source any more): no copy failed, and none took more than
5% longer because of the try. **No real network was tried**; what that leaves open is [below](#what-a-simulation-cannot-tell).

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

## Which networks go direct

The host is behind the network in the column, the computer behind the one in the row. 6 tries each, 20 ms there and
back. ✓ is 6 of 6, ready after 0.13 s (median); – is 0 of 6, and the copy went through the server. Nothing was in between.

| | Home router | Carrier NAT, port kept | Carrier NAT, any port | Office | Cloud, closed | Cloud, UDP open |
|---|---|---|---|---|---|---|
| Home router, same or another port outside | ✓ | ✓ | – | – | ✓ | ✓ |
| Carrier NAT, one port for all targets | ✓ | ✓ | – | – | ✓ | ✓ |
| Carrier NAT, any port for each target | – | – | – | – | – | ✓ |
| Phone hotspot, any port for each target | – | – | – | – | – | ✓ |
| Office: no UDP, or only 53 and 443 | – | – | – | – | – | – |
| VPN with an MTU of 1400 or 1280 | ✓ | ✓ | – | – | ✓ | ✓ |
| VPN with an MTU of 1200 | – | – | – | – | – | – |

Both in one home network: ✓ after 0.07 s. Both behind one carrier NAT: ✓ if it passes packets between its
customers, else –. IPv6 on both sides, each with a firewall that refuses strangers: ✓. IPv6 on one side only: as with IPv4.

## What the try costs, and what it brings

The time of a copy that may go direct, divided by that of a copy through the server only. Above 1.05 would have
been too slow. Own lines: 50 Mbit/s up.

| Pair or line | Server 5 Mbit/s | Server 100 Mbit/s | The product, server 5: download / upload |
|---|---|---|---|
| Home, carrier NAT or closed cloud, 5 pairs | 0.20 to 0.21 | 1.00 to 1.01 | 0.18 to 0.19 / 0.29 to 0.29 |
| Phone hotspot > cloud, UDP open | 0.20 | 1.00 |  |
| VPN, MTU 1280 > home | 0.21 | 1.00 | 0.19 / 0.29 |
| Both in one home network | 0.10 | 0.10 | 0.09 / 0.22 |
| Both behind one carrier NAT that passes packets | 0.20 | 1.00 |  |
| Not direct: hotspot > home | 1.00 | 1.00 | 0.99 / 1.00 |
| Not direct: office > home | 1.00 | 1.00 | 1.01 / 0.99 |
| Not direct: VPN, MTU 1200 > home | 1.03 | 1.00 |  |
| Not direct: one carrier NAT that passes none | 1.00 | 1.00 |  |
| 1% loss, 50 ms | 1.01 | 1.01 | 0.97 / 1.04 |
| 3% loss, 50 ms | 1.02 | 1.04 |  |
| 1% loss, 200 ms | 0.97 | 0.98 |  |
| 200 ms | 0.26 | 1.01 |  |
| 30 ms jitter, 1% loss, 100 ms | 0.96 | 0.97 |  |
| Carrier slows UDP to 2 Mbit/s | 1.00 | 1.00 |  |
| Carrier slows UDP to 20 Mbit/s | 0.33 | 1.02 |  |
| The host's upload is as slow as the server | 1.01 | 1.01 | 1.01 / 1.03 |
| The NAT gives a new port in the middle | 0.45 | 1.01 |  |
| UDP is blocked in the middle | 0.45 | 1.01 | 0.89 / 1.01 |
| The computer changes its network in the middle | 0.12 | 0.33 |  |
| The NAT forgets after 30 s | 0.14 | | |

The first two columns are the trial (12 to 200 MB, median of 3), the last is the real server, agent and CLI (15 and 40 MB,
2 each). 49 cases of the trial, 20 of the product, and one with IPv6 (0.36): **no copy failed or had other bytes, and the worst took 1.045 times as long.**
With the server on 100 Mbit/s only the home network wins, as the host's own 50 Mbit/s are then the limit.
Most copies stayed with the server there, so that column shows what the try costs, not what happens to a direct copy.

The first rule of the trial went direct as soon as it could. On lines that lose packets that was 13 to 17%
slower than the server. The rule now, `internal/direct/race.go`:

- The copy starts through the server. There is a try only if the rest would take 15 s or more.
- The direct way starts at the same byte, while the server's goes on. After 1.5 s it must be 1.25 times as fast, and after
  3 s also ahead: then it takes over. After 5 s the race is lost. The next one comes after 15 s, then after twice as long each time.
- Later, one second without a byte, or two seconds slower than the server was, bring the server's way back.
- Only time in which the way could show something counts. While the reader of the copy pauses, as when a disk is busy, the clock stands
  still, and what arrived meanwhile is taken before anything is judged. The server's speed is measured only from
  when the reader has to wait for data again, as what piled up would look like speed; if it never has to, all time counts.

An upload goes in parts of 8 MiB. The first go through the server; the direct way is measured with zeros
meanwhile, then takes whole parts. If it breaks, that part is sent again. Time in which the file is slow to read does not count here
either. If a part stands still or is slow, zeros sent beside it show whether that is the way or the disk of the host; for the disk nobody leaves the way.

Measured with the trial before: 47 and 94 Mbit/s on lines of 50 and 100; 1 GB costs the computer 3.5 s and the host 3.0 s of processor
time, plain TCP 0.4 and 0.5 s.

## How many real pairs that is

Nobody has published how often each kind occurs, so this is an estimate from the sources above and these:

- [82% of the NATs tested in 2005](https://bford.info/pub/net/p2pnat/) allow hole punching with UDP.
- [UDP is blocked for about 3 to 4% of the probes of RIPE Atlas](https://arxiv.org/abs/1612.07816) (2016), most of them in company networks.

| Pair | Share that should go direct |
|---|---|
| A host with an open UDP port, any computer | more than 90%: all but where UDP is blocked |
| Home, or cloud without an open port, on both sides | about 65 to 80%: both must keep their port, 0.8 × 0.8 at the least |
| Computer on a phone's hotspot, host behind a router | perhaps half; the 40% above are those carriers that never can |
| An office on either side | few |
| IPv6 on both sides | most |

The 70% that libp2p measured on real networks fits the second row. The home router, carrier and cloud
rows of the first table together stand for most pairs of such users; we cannot give a number for one owner's hosts, nor for
mainland China.

## What a simulation cannot tell

- How often each kind occurs, and what routers with faults of their own do: those that change a port under load, or drop UDP as an "attack".
- Whether carriers slow long UDP streams down, and when. The laboratory only shows that the copy then goes back.
- Lines whose speed changes by the minute, Wi-Fi, and what else shares the line of a household.
- The firewalls of Windows and macOS. Everything ran on Linux.
- More than one user at once on a host's line.

The copy goes back to the server in every simulated case, so a wrong guess about real networks should cost the gain, not
the copy. The CLI says at the end how much went directly, and the activity log has each connection.

## What it means for the product

**How.** The CLI asks for a copy as today. The server checks the right, writes the transfer and the
activity log, and tells host and computer of each other: addresses, and a public key that each made for this
one copy. The host gets the order (which file, as which user) **from the server only**. From the computer
it takes nothing but the byte to start from.

**Where.** `internal/direct` finds the way and holds the race, `internal/agent/direct.go` is the host's side,
`internal/api/handler_file_direct.go` the server's, `internal/cmd/cli/direct.go` and `direct_upload.go` the computer's. Agent and CLI
grow by about 2 MB (7% and 9%), for `quic-go` (MIT), which the server already contains.

**Ports.** The server needs one UDP port, to tell each side its address. Behind a proxy or tunnel for HTTP
only it has none: then the STUN servers of the settings are asked, if there are any. A host needs no port. A
fixed one, opened by hand, would work with every NAT on the other side; that is not built. Windows [lets answers in](https://learn.microsoft.com/en-us/windows/win32/fwp/ale-stateful-filtering)
for 60 s after a packet went out, so only a fixed port should need a rule. macOS may ask. Not tried.

**Log and rights.** The server knows who, which file and when before the first byte. The number of bytes comes from the host. When a right or the link to the server ends, the host
cuts, whatever the computer does. Terminals stay on the
server, so recordings do not change. Port forwarding needs the server's word for each connection: later, if at all.

**What an attacker gains.** Each side learns the other's public address. The private ones are passed on only if both
sides name one public address. That spares useless tries and protects nothing, because a computer can always claim the address of the host. So a user who may copy a file can make its host send small
packets for up to 5 s to at most 16 addresses that they name, private ones too. Three things bound that:
the cap; the filter, which allows no loopback, no link-local address (so no cloud metadata) and no port below 1024, also for addresses that show up only
during the search; and that nobody is told whether an address answered. The packets are signed and mean nothing to other programs.
The server answers only signed questions, never with more bytes than it got, so it amplifies nothing. All this is off by default,
with a switch for the server and the project, and `--no-direct` on the host. More in the [threat model](threat-model.md).

**Browser.** Only with WebRTC, one more large library in the agent.

## Not built, on purpose

- **256 sockets and guessing** for carriers with any port for each target: it reached 20 of 20 pairs with one such side, but looks like a port scan.
- **A fixed UDP port of the host**, which would help hotspots. The next step if people miss it.
- **Directories from a host**, the web UI, terminals and port forwarding.

**What would change this:** if `cp` seldom reports a direct copy, take it out: more bandwidth for the server helps
everybody, the browser too. If hotspots matter, build the fixed port.
