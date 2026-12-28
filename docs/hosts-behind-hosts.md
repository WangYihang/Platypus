# Hosts behind other hosts

A host that cannot reach the server connects through another host of its project
that can. If that one fails, it changes to the next by itself, usually within
seconds. Terminals, files, collections and upgrades work as on any other host.

[中文](zh/hosts-behind-hosts.md)

## Turn it on

It is off until both are on:

1. **For the server**: *Admin → Server settings → Hosts behind hosts* (permission
   `admin:settings`).
2. **For the project**: *Settings → General → Hosts without a way to the server*
   (permission `projects:settings`).

Every host of the project that is not left out then listens on **TCP and UDP port 7420**. Allow it
between your hosts in their firewalls, but not from the internet. On Windows the
firewall needs a rule for it; without one the host can connect through others, but
none through it.

**To leave a host out**, open the menu on its page and choose *Connect no other hosts
through it*.

Whoever runs a host can refuse too, whatever the server says: start its agent with
`--no-relay`. For the [Windows service](agent-link.md#as-a-windows-service), run this in
the same PowerShell before the install command:

```powershell
$env:PLATYPUS_AGENT_NO_RELAY = 'true'
```

The service keeps the option when you run a later install command without it. The project's
settings list such a host with this reason, and nobody can lift it there. In both cases TCP
port 7420 stays closed; UDP is only used to look for other hosts, and the host may still
connect through them.

Turning it off closes the ports. Hosts that do not reach the server themselves
**go offline and cannot be managed** until it is on again.
Meanwhile they ask the hosts they know about once a minute. So once it is on again they
come back by themselves within about a minute, and a minute more for each further host in
between.

## Add a new host

Make an install command as usual, with *Enroll agent*. Below it, *The host cannot
reach the server?* has a command that installs the agent through a host of the
project. Choose one that the new host reaches.

- It works for as long as the install link in it, and **one hour** at most. The new
  host needs `curl`. There is none for Windows yet.
- The host between sees neither the enrollment token nor the key of the new host.
- The new host waits for approval like every other.

## What to know before

- There can be **7 hosts at most** between a host and the server. Every 2 minutes or so each
  host looks for a shorter way. In a network with hundreds of hosts it can take about an
  hour until all have found a new shortest one. A host that carried others and was away for
  less than an hour is usually used again within minutes.
- A change of the way ends open terminals and downloads. They can be opened again
  as soon as the host is back. Only for a better way, a host does not change while a terminal or a transfer is open.
- The host between passes on encrypted data. It cannot read or change it, but it sees
  when and how much is sent, and it can cut the connection. The
  [security notes](design/mesh-security.md) say more.
- It is a way to the server's port out of networks that had none. Who controls a host
  there, or has an install command that is still good, also reaches the sign-in page.
- Turn it off **before** you go back to a release without it. An older server cannot
  turn it off, nor tell the hosts whom it has rejected since.
- For the server, a host behind another has the address of the last host before it.
- If a host is the only way for others, they go offline with it. The topology
  (*Hosts → Topology*) shows who is behind whom, and two
  [alert rules](alerts.md) tell of it: *Host offline* counts the hosts that
  went with it, *Host connected through another* names those that depend on one.
  Both are off by default. The [bar below the topology](hosts.md#the-network-in-the-past) shows
  through whom each was connected in the past, and why a host took another way.
- At most **128 hosts** can be behind one host that itself connects through another. With
  more, some stay offline or take turns. Then give one more host there a way to the
  server: one that reaches it directly can carry 512.
- Archiving does not keep a host out: it comes back when its agent connects. Reject
  it instead.
