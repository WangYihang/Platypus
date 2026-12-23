# Ports, firewall and neighbours

## Network

*Network* shows which ports the host listens on **now**, and on Linux the
process, user, systemd service and container behind each. It is read from the
host each time and not stored, so there is nothing to see while the host is
offline. It needs `rpc:invoke`, and `inventory:read` for the names of
containers.

![Network view of a host: each open port with its process, user, service and container](../screenshots/host-network.webp)

- *Reachable on* says which address the port is bound to. The firewall is not
  considered.
- **UDP client** marks a UDP port that the kernel handed out. A service with a
  port in that range is marked too.
- *Login session* as the service means that somebody started it by hand.
- Ports of Docker belong to `docker-proxy`. The container comes from the last
  [collection](software.md#containers).
- *Not found*: no process that the agent can see has the port. Without root the
  agent sees only the processes of its own user.
- The search for processes stops at 50,000 open files, and says so.

**Not covered**: other network namespaces, such as a container's port that is
not published; ports that only a firewall forwards (Docker without
`userland-proxy`, NodePort of Kubernetes); Unix and raw sockets. On macOS and
Windows the ports have no process.

## Network security

*Network security* shows what can be reached on the host, what the firewall
does with the rest, which DNS servers it asks, and its TLS certificates.

**Nothing is scanned, asked or contacted.** The collector reads files, `/proc`
and the rules of `nft` and `iptables-save`.

| Check (`network_security.…`) | Severity |
|---|---|
| A service that often has no login can be reached from other hosts `data_service_exposed`: the port of the Docker API, Redis, Memcached, MongoDB, Elasticsearch, etcd, CouchDB, ZooKeeper or the read-only kubelet | high; medium behind `default_deny` |
| A database can be reached from other hosts `database_exposed`: MySQL, PostgreSQL, SQL Server, Oracle, Cassandra | medium; low behind `default_deny` |
| A service that sends passwords unencrypted can be reached `cleartext_service_exposed`: Telnet, FTP, TFTP, rsh, rlogin, rexec | medium; low behind `default_deny` |
| No firewall on this host filters what comes in `no_firewall`: nothing is dropped, and something listens for others | medium |
| The firewall filters IPv4 but not IPv6 `ipv6_not_filtered`: `default_deny` for IPv4 only, with a public IPv6 address | medium |
| The firewall only blocks some of what comes in `firewall_allows_the_rest`: `partial`, and something listens for others | low |
| A certificate has expired `certificate_expired` | medium |
| A certificate expires soon `certificate_expires_soon`: under a quarter of its lifetime left, and at most 30 days | low; medium from 14 days |
| A certificate uses weak cryptography `weak_certificate`: RSA under 2048 bits, or signed with MD5 or SHA-1 by another | medium |
| Any user can change who answers this host's DNS questions `resolver_file_writable` | high |
| The host asks a public DNS server that is not a well-known one `resolver_unknown` | low |

- *Exposed* means: listening on all addresses, or on a public or private one.
  The port says only what usually runs there, so the confidence is medium.
- `default_deny`: the firewall drops what no rule allows. `partial`: it drops
  some of it. Ports that Docker publishes go around these rules, so `default_deny`
  does not lower their severity.
- Certificates are looked for in `/etc/ssl`, `/etc/ssl/certs`,
  `/etc/pki/tls/certs`, `/etc/nginx/{ssl,certs}`, `/etc/{apache2,httpd}/ssl`,
  `/etc/haproxy/certs`, `/etc/kubernetes/pki` and `/etc/letsencrypt/live`: the
  first one of each file. A private key in the same file is not sent.

**Not covered**: firewalls outside the host, such as security groups; whether a
rule allows a certain port; services in containers without a published port;
rules of iptables-legacy when `iptables-save` is the nftables one;
certificates in other places, in binary format, or in Java and PKCS #12
stores, and whether a certificate is used. Without root, the programs and the
firewall are not known.

## Machines on the networks

Which machines on the networks of your hosts have no agent? Linux remembers the
address and the MAC of machines that answered it in the last minutes. *Neighbours*
shows this for a host, *Inventory → Network machines* for the project.
**Nothing is sent into the network**, so you see only machines that a host
talked to: mostly gateways, databases and hypervisors, not every device.

**It is off by default.** Switch it on in *Settings → Data collection*, or for
one host with the [policy](../host-inventory.md#policy) in the API. In an office network, set
first [how long to keep the list](../host-inventory.md#storage-lifecycle): it also has
the phones of people, and when they were there.

| Stored | Until |
|---|---|
| MAC, addresses, interface and when each last answered, per host | the next collection of the host |
| MAC, addresses, first and last seen, by which host last, the note of who marked it, per project | forever, or `inventory.neighbours_retention_days` after it was last seen; one that was marked stays |
| MACs and addresses of the hosts' own network cards | they change, or the host is deleted |

Switching it off deletes nothing. A machine has one row for its MAC, with the
first state that fits:

| State | When |
|---|---|
| `agent` | the MAC is that of a host of the project; hidden until you ask for it |
| `expected` | someone marked it, with a note such as "printer, 2nd floor" (`hosts:annotate`) |
| `on_server` | shown as *Known to this server*: the MAC is that of a host that is not in this project. Which host, and of which project, is not said to anyone |
| `router` | hosts send packets for other networks through it |
| `host_address` | a host of the project has its IP address, but reported another MAC |
| `no_agent` | nothing else applies |

- Networks inside a host, such as Docker's bridges, are left out. An agent in a
  container sees no network cards, and the page says so.
- A MAC made by software, as of virtual machines and phones, is marked as
  *made up*. The machine can come back with another one, as a new row.
- One MAC with many IPv4 addresses is mostly a router that answers for others.
  The last 100 addresses are kept.
- With an older agent the server knows only the main network card of a host.
  Its others can show as `no_agent`. Upgrade the agent.
- Anyone on the network can fake a MAC or an address.
- When a project has 10,000 machines, new ones are not added, and the page says
  so.

There are no findings, no names of manufacturers and no names from DNS. macOS
and Windows are not covered.
