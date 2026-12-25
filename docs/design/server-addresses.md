# The server gets a new address

**Status: built for v2.3.0.** The guide is [The server gets a new address](../agent-link.md#the-server-gets-a-new-address).

A server behind a quick tunnel, or on a line without a fixed address, gets a new address now and then. Until v2.2.0 the
names that agents may use were flags read at the start, each agent knew one address, and the install command did nothing
on a host that had an agent. So after a change every host stayed offline until somebody worked on it by hand.

## The server

- The setting `server.addresses` is a list of HOST:PORT, at most 20. **The first is the current address**: new install
  commands, the certificate the server makes for itself and links in messages use it. Agents may use every one.
- The address of `--external-addr`, the loopback names and those of `--agent-hostname` are always accepted. When
  `--external-addr` is changed, the new one becomes the first at the next start and the old one stays in the list.
  `server_state` keeps the last one for that. There is no migration.
- **Quick tunnels.** When another address takes the place of a name under `trycloudflare.com`, the old one leaves the
  list, also if `--external-addr` still has it. Such a name never comes back to this server, but may go to somebody else.
- An install command for an unknown address adds that address behind the first. A known name with another port is unknown too. This is the operation *set a setting*
  inside *make an install command*: it needs `admin:settings` and is in the audit log. Others are told who can do it.
- The web UI asks who has `admin:settings` whether to use the address of the page. Nothing is added without a click.
- The wizard uses the current address, also with a preset that was saved with another one, and says so.
- The hosts page compares its own address with the one by which the last host connected (`last_address` of
  `hosts/filters`, only while no host is online).

## The agent

- `servers` in its data directory has the addresses, the last good one first. After a failure it tries the next. An
  address given at the start and not in the file is tried first; one in the file may be an old setting and changes nothing.
- The server sends its addresses when a link begins and within half a minute of a change
  (`STREAM_TYPE_SERVER_ADDRESSES`), without those that mean the host itself. They replace the list; the address of the link stays.
- A host that carries others says by which address it reached the server. One behind it tries that address last, and
  keeps it only after a link. So one host with the new address is enough for those that reach the server through it.
- **The install command on a host with an agent.** If the agent pins the server key of the command, the command writes
  the address and the CA into `new-server` in the data directory. The agent takes the file, starts itself again and links.
  The install token is not used, and the host keeps its record.
  - An agent older than this does not take the file. If `--detach` started it, the new one takes its place, with the
    same identity. If a service or a container did, nothing is changed, and the message says what to change.
  - A user who may not reach the agent, that of root or the Windows service, is told to run the command with these
    rights. Otherwise the host would be enrolled a second time.
  - With another server key nothing is changed, as before.
  - On Windows the service is stopped, installed again and started. If the new address does not work, the old service
    is started again.
- The data directory belongs to the user of the agent. Who can write there is that user or root, who could replace
  the agent anyway, so the file needs no further proof.

## What an address can do for an attacker

The handshake did not change. The agent pins the key of the server, and the name that it dialled is part of the
handshake. The list of addresses decides which names the server answers on; it is no proof of who somebody is.

| Who has a name of the list | |
|---|---|
| can | pass connections on or not, see when and how much is sent, and see the host name and the id of the server key |
| cannot | pose as the server to an agent, read or change what is sent, or get an agent's key or an enrollment token |

Two things rest on the address itself and not on the key:

- **An install command** downloads its script from the address in it. So the first address is one to trust, and
  changing it needs `admin:settings`. Take a name out of the list when it is no longer yours.
- **A browser** trusts the name and its certificate, as with any web page.

What another host says about the address is only that host's word. The agent connects there, and without the pinned
key at the other end nothing follows from it.
