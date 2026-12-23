# A network of a host under its own addresses, as with a VPN (#596)

**Status: built**, for the release after v2.0.0: `internal/vpn` and
`cmd/platypus-cli/forward_vpn.go`. Tried on Linux with IPv4. IPv6 is only tested
between two of its own stacks. macOS and Windows are built and unit tested, but
**nobody has run them there yet**.

```
sudo --preserve-env=PLATYPUS_TOKEN platypus-cli forward --vpn 10.0.5.0/24 \
  --server https://platypus.example.com --project <project ID> --host app-1
psql -h 10.0.5.20        # in another terminal
```

`--vpn` makes a virtual network card on the user's computer and routes the
network to it. A TCP/IP stack in the CLI accepts each connection, and from there
on it is a connection of [port forwarding](port-forwarding.md), like one of
`-D`.

## Nothing changes on the server and the agent

For both, `--vpn` is a tunnel of the mode `socks`: each connection names its
target. So the permission, the two switches, the list of targets, the limits, the
ways it ends and the activity log apply as they are, also with older servers
and agents of v2. The network after `--vpn` only says which packets the
computer sends into the card. It allows nothing: the server and the agent
check every target against the project's list.

The log shows such a tunnel as `socks`, and as the place where it listens
`vpn 10.0.5.0/24`. A mode of its own would be a change of the API and the web
UI for one word.

## How the connections are taken

| | Card and TCP/IP stack in the CLI | Card, and packets turned back to a normal listener | Redirect rules of the system, as `sshuttle` | tun2socks beside `-D` |
|---|---|---|---|---|
| Libraries | `tun` of wireguard-go (MIT), netstack of gVisor (Apache-2.0) | `tun` of wireguard-go | none | tun2socks (MIT since 2.6), which has gVisor inside |
| Own code for packets | none | addresses, checksums and a table of connections, for IPv4 and IPv6 | none | none |
| Systems | all three | all three; the firewall of Windows asks about the listener | rules differ for each system, none for Windows | all three |
| A refused target looks refused | yes: the answer waits for the host | only with more own code | no: it connects, then breaks | no, the same |
| After `kill -9` | card and routes are gone | the same | **rules stay**, and lead nowhere | the same as the first |
| CLI for Linux, amd64 (23.2 MB) | **+4.2 MB** | +0.1 MB | +0 | +6.6 MB in the CLI, or a second program |
| Compressed (8.2 MB) | +1.4 MB | +0.05 MB | +0 | +2.3 MB |

**Choice: the first.** 18 % more is the price for no packet code of our own. macOS and Windows grow by
the same 4.2 MB. The server and the agent do not grow: only the CLI imports
`internal/vpn`, and a rule of the linter (`depguard`) keeps it so.

Both licences allow use in a program under the LGPL 3; their texts go into
`THIRD_PARTY_NOTICES.md` of a release by themselves (`scripts/licenses`).

gVisor has no releases. The version in `go.mod` is a commit of its branch
`go`, and it needs Go 1.27.4 as the lowest version there.

## The card

- Its address is the first free one of `192.0.2.0/24`, and for IPv6 networks
  of `2001:db8::/64`. These are reserved for documentation, so no real network
  has them. The inner network never sees it: the host connects from its own.
- One route for each `--vpn`. The system's own tools set them: `ip`,
  `ifconfig` and `route`, `netsh`.
- **Only this computer uses it.** A packet from another address than the
  card's own is dropped, so a computer that passes on packets for others does
  not open the network to them. Every user of the computer can use the card,
  and so can containers on it whose address the system replaces.
- **TCP only.** UDP gets "port unreachable" at once. Ping is dropped: the
  stack would answer for every address, also where nobody is.

## Rights

| | Needs root or administrator | Afterwards |
|---|---|---|
| Linux, macOS, with `sudo` | to make the card and the routes | the CLI becomes the user who called `sudo` before it connects to the server, for good |
| Linux, macOS, as root without `sudo` | the same | stays root |
| Windows | the same | stays administrator: there is no simple way to give it up |

On Windows the card is made by `wintun.dll` from <https://www.wintun.net>. It has
a licence of its own that is not free software. That licence allows to pass the
DLL on, unchanged, beside a program that uses it only through its published
interface (point 3 d), which the CLI does. So a Windows release could hold it.
That is for the owner to decide; until then the user puts it beside
`platypus-cli.exe`.

## Networks that are refused

Before the card is made:

- **A default route**: any network larger than a `/8`, in IPv4 and IPv6. A
  limit is simpler than finding out which halves make a whole.
- What is no address of a single computer, such as multicast.
- **One that overlaps a network of the user's computer**: the address and mask
  of any of its cards.
- **One that the computer reaches otherwise than the rest of the internet**,
  such as through another VPN. The system says which own address it would use
  (`connect` on a UDP socket, which sends nothing). If it is not the one for the
  default route, there is another route.
  *Price:* a route to another router on the same card is not noticed, and is
  covered while the command runs.

**The address of the server** is checked at each connection to it, once its name
is resolved: if it is in a `--vpn` network, the command ends and says so.
With an HTTP proxy it is the proxy's address that counts. The overlap is
checked again then too: whoever moves with a laptop into a network with the same
addresses would otherwise lose the server and that network.

## After a crash

Nothing has to be repaired. The card belongs to the process: when that ends,
also by `kill -9`, the system removes the card, and with it its address and
routes. No file is changed and no DNS setting. That is why there is no list of
what to clean up at the next start.

*Price:* after `kill -9` programs with an open connection wait until their own
time limit. If the command ends in another way, they see a reset.

## Names and UDP: not in the first version

Names of the inner network do not resolve. UDP does not pass, as the tunnel
carries TCP only, and a new kind of stream would need new agents.

DNS alone could go to a server of the inner network over TCP. The cost is not
in that, but in telling the computer to ask there for some names only: each
system does it in its own way, most of them with a setting that stays after a
crash. Until then there are the address, a line in the `hosts` file, or `-D`,
where the host resolves the names.

## Is the limit of 128 connections enough?

Yes, so it stays. It is the number of connections open at the same time of one
user through one host. A browser opens 6 to a server. The 129th gets a reset, and
the CLI says why. A port scan reaches the limits first, and is meant to.

The server resets a connection when 32 others of the tunnel wait to be accepted.
With 100 programs that connected at once this happened now and then, with `-L`
and `-D` it could too. The CLI now keeps to the 32 and lets the next one wait.

## What was tried

`scripts/forward_nettest/vpn.py` has the real server, agent and CLI on one Linux
machine, in network namespaces, with a web server and PostgreSQL in the inner
network. It takes a minute and needs root, so it is not part of CI:

- web pages, SQL, 512 MiB each way compared by their hash, 100
  connections at once; a closed port, a target that is not allowed, UDP, ping;
- root is given up, and without `sudo` everything works too;
- each kind of network that is refused, and the address of the server;
- the end by Ctrl+C, `kill -9`, a revoked token, changed targets, a removed card,
  and the same network joined while it runs: afterwards there is no card, address
  or route;
- the rows in the activity log.

A download of 200 MiB ran at 61 MiB/s, and at 69 with `-L`, all on one machine.

**Not tried:** macOS and Windows, IPv6 with a card (the system had none), Wi-Fi
and sleep, and `sudo` itself: the script sets what it sets.

## What a reviewer should try first

In this order: what nobody has tried comes before what the script covers.

1. **With the real `sudo`** on a computer in use: does the process belong to the
   user afterwards (`ps -o user,group -C platypus-cli`), and does the token
   arrive with `--preserve-env`? `DropRights` in `rights_unix.go` trusts
   `SUDO_UID` and `SUDO_GID`; without them the CLI stays root.
2. **macOS**: do the commands in `system.go` work, does `route -n get` show the
   card, and are the card and routes gone after `kill -9`?
3. **Windows**, with `wintun.dll` beside the program: the same with `route print`,
   also after ending the process in the Task Manager.
4. **IPv6**: a network such as `fd00:5::/64` on a computer that has IPv6, and
   whether its other IPv6 connections go on as before.
5. **A change of Wi-Fi, and sleep**, with a connection open; then a Wi-Fi with
   the same addresses as the inner network.
6. **Other VPNs, Docker and a firewall** on the computer: is a network refused
   that is free, or taken that is not (`overlap` and `otherRoute` in
   `networks.go`)?
7. **From another computer** that uses this one as its router: nothing may reach
   the inner network (`takes` in `card.go`).
8. **An address outside the project's list**: refused, and in the activity log.

## Decisions taken for the owner

| | Decision | Price |
|---|---|---|
| 1. Library | gVisor and `tun` of wireguard-go | 4.2 MB |
| 2. How it is written | `--vpn NETWORK`, repeatable, with `--host` as for `-L` and `-D`, also together with them | not `forward HOST --vpn` as in the issue |
| 3. Mode in the log | `socks` | only the address "vpn …" tells them apart |
| 4. Names, UDP, ping | left out | see above |
| 5. Overlap | refused, no option to force it | whoever has the same network at home needs `-L` or `-D` |
| 6. `wintun.dll` | not shipped, though its licence would allow it | one more step on Windows |
| 7. Web UI | does not offer it yet; a code for the SOCKS proxy works | known only from the docs |

## For the changelog

To go into `CHANGELOG.md` once v2.0.0 is released:

- (cli) `platypus-cli forward --vpn 10.0.5.0/24` opens a network of a host under
  its own addresses, as with a VPN (#596). TCP only, without the names of that
  network. It needs root or administrator rights to start. The server and the
  agents need no upgrade; permission, switches, targets and limits are those of
  port forwarding. Tried on Linux; on macOS and Windows not yet. See
  [a whole network, as with a VPN](../port-forwarding.md#a-whole-network-as-with-a-vpn).
- (cli) `platypus-cli` is 4.2 MB larger for it.
- (cli) `forward`: many connections opened at the same moment are not reset any
  more.
