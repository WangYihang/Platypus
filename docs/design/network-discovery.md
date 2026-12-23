# Machines without an agent (#490)

**Status: step 1 is built** (Linux only); step 2 is not planned, and there is no
port scan. How to use it:
[machines on the networks](../inventory/network.md#machines-on-the-networks). The
issue asks for live hosts and open ports as seen
from a host with an agent. Recommended is less: **which addresses in our own
networks have no agent**, in two steps, and no port scan.

## How a machine is found

To send anything inside its own subnet, a host must first ask "who has this
address?" (ARP). Whoever is on answers, also behind a firewall that drops
everything. The kernel keeps the answers in its neighbour table, which any
user may read (`/proc/net/arp`).

| | Finds | Misses | Sends |
|---|---|---|---|
| **1. Read the table** on every Linux host with an agent, and join the tables | whom these hosts talked to in the last minutes | quiet machines | nothing |
| **2. Ask every address once**: one TCP connect to port 9 each, then read the table | every IPv4 machine in the subnet that is on | machines that are off or asleep, IPv6 | see below |
| 3. Connect to many ports | services | UDP; ports behind a firewall look like nothing | much |

Tried in a private Docker network with one machine that had no open port and
one that dropped every packet: a plain connect sees nothing of the second,
the table shows both.

**Limits of all of them.** Other subnets answer only with an open or a closed
port, so a machine that drops packets stays unseen: better an agent there
than a list of ranges. An IPv6 subnet is too large to ask. A router that
answers for others (proxy ARP) shows as many addresses with one MAC: they
become one row that says so. An agent in a container sees the container's
network only.

## Limits of a run (step 2), and why

| Limit | Value | Reason |
|---|---|---|
| Speed | **2 addresses a second**, fixed | An unused address cost 3 ARP packets (measured: 759 for 253), so 6 a second. Cisco's ARP inspection **switches a port off** at more than 15 a second by default, until someone turns it on: from about 5 addresses a second we could cut off our own host |
| Size | 1,024 addresses (a /22), 9 minutes; a /24 takes 2 | The kernel holds 1,024 neighbours. At 200 a second the test was stopped with 914 in the table; at 2 a second, tried with a /24, it held 128 at most. A full table would disturb the host's own connections |
| Ports | one | Used addresses get one connection attempt, unused ones none |
| At once | one run per project | |

A small switch does not notice this. A firewall between subnets sees nothing.
**An intrusion detection that sees the subnet will report it, and should**:
Zeek's scan script counts 25 addresses in 5 minutes. Going slower to stay
below that is not a goal; the page says before the start what will be seen,
and from which address.

**Own subnets are checked by the agent**, not only by the server: today a
plugin may connect to what its signed manifest lists, and that cannot say
"my own subnets". A new word there, `local-subnet:9`, means the subnets of
the host's network cards. An old agent does not know it and refuses. Networks
that exist only inside the host (Docker and other bridges without a card) are
left out.

**Stopping.** The server asks for 16 addresses at a time, 8 seconds, and
waits for each answer. Stop, an agent that goes offline, a permission that is
taken away or a server that restarts: at most the current 16 are finished.
What was found stays, and the run is marked as stopped.

## Who may do it

- Off by default. A project setting turns on step 1, another step 2.
- Step 2 needs a new permission, `network:discover`, only for admins at first.
  Reading the list needs `inventory:read`.
- Runs are started by hand, never by a schedule or an MCP client.
- Each run is in the activity log: who, from which host, which range, how it
  ended, how many were found.

## The list

One row per machine and project: MAC, addresses, first and last seen, seen by
which hosts, and one of

| State | When |
|---|---|
| Has an agent | the MAC or address belongs to a host of the project; hidden by default |
| **No agent** | nothing else applies |
| Expected | someone marked it, with a note: "printer, 2nd floor" |

- The match is by MAC first, because `192.168.1.10` exists at every site. For
  that each agent must report **all** its MACs and addresses. We store only the
  main one today, so a server with two network cards would be listed as a
  machine without an agent.
- A MAC that belongs to a host in another project says "known to this server"
  and nothing else.
- A random MAC (phones, virtual machines) is marked: it may come back as
  another row.
- No names of manufacturers: the list is large and must be kept current. No
  reverse DNS.
- Kept forever unless a retention is set (default 0), like other data. At most
  10,000 rows per project; when it is full the page says so and new ones are
  not added. A run keeps its summary, not a copy of the list.

**It lists machines of people too**: a phone in the office network, with the
times it was there. That is a reason for "off by default" and for a retention
in such networks.

## Is it worth it now?

Step 1: **yes, if hosts share networks with machines that were forgotten.**
It is small: one plugin that reads three files, one table, one page, and
nothing on the network. How complete the list gets in a real network is **not
measured**; servers talk to few machines, so expect gateways, databases and
hypervisors, not every device. If all hosts are single rented servers, it will show
little more than the provider's router: then it is not worth it.

Step 2: only when step 1 has proved useful and leaves gaps. It needs the change
in the agent, the permission and the run with its stop.

Port scan: **no.** For hosts with an agent the Network view knows the ports
better, with the process behind each. For one machine without an agent, nmap
answers in seconds, with service names. A scanner in every agent is also what
an intruder would want to find there.

## Decisions of the owner

1. Build step 1.
2. Step 1 alone. Step 2 is looked at again when there are real results.
3. No port scan.
4. Only the host's own subnets, no list of further ranges.
5. Linux only. Windows and macOS need a command to read the table.

Nothing is sent into the network.

## Step 1 as built

What differs from the proposal above, and why:

- **The agent reads the table itself, over netlink, not a plugin from
  `/proc/net/arp`.** That file has IPv4 only and does not say when a machine
  last answered: without that, one that went away an hour ago looks present. A
  plugin may not use netlink, and the kernel has no file for IPv6. No plugin,
  capability or signature is new.
- "Last answered" is the kernel's *confirmed* time. Its *updated* time also
  changes when an entry goes stale, so it is not used.
- **Only what is behind a network card counts**: an interface with a device, or
  one that has such an interface below it, as a bond, a VLAN or a bridge with a
  card in it. So containers and virtual machines on a bridge of the host's own
  are not listed.
- **Three more states**, so that `no_agent` is not said of what is known:
  `on_server`, `router`, and `host_address` for a host's IP address behind
  another MAC, which would be a host with an old agent or a failover. A network
  of the same range at another site also gives that: the page says "probably".
- The agents report the MACs and addresses of all their cards; the server
  keeps them in `host_addresses`. The addresses of networks inside the host are
  marked by the agent and not used for the match, since every Docker host has
  `172.17.0.1`.
- **`on_server` says only that**: "known to this server", without the host, the
  project or a count of projects, whoever asks. A member of a project so learns
  that a machine that their own host sees is managed by someone. Not saying it
  would list it as a machine without an agent, which is wrong and has people
  look for its owner anyway. The search does not look at the other host either.
- **Reading does not make the kernel ask a neighbour.** The request is a dump of
  the table (`RTM_GETNEIGH`), which looks up and uses no entry. Measured in a
  private Docker network: 1,000 reads sent no packet, and an entry that had gone
  stale stayed so; one ping sent three packets and renewed it.
- An answer has at most 4,096 addresses, less than half of what a frame of the
  agent link holds, and says how many it left out.
- **Off means off**: unlike the other kinds, *Collect now* is refused while the
  policy leaves neighbours out.
- It is a kind of the host inventory, so the schedule, the retention, the
  permissions, the activity log and the MCP tools are the same as for the others.
  It has no findings and no history of changes: what comes and goes in an office
  network is not a change of the host.
- Marking a machine needs `hosts:annotate`. MCP does not offer it.

Not measured: how complete the list gets in a real network.
