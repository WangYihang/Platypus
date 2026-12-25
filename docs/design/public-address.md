# The public address of a host

Issue #679, for v2.5.0. Today the agent asks two websites, api.ipify.org and
then ident.me, at most every 5 minutes. Both are outside of anybody's control
here, and one address per family is all the host page can show.

## Where the address comes from

Per family, IPv4 and IPv6 each for itself, in this order:

| | Source | Asked | Used when |
| --- | --- | --- | --- |
| 1 | The address that the server sees | nobody | the link shows the host's own address, see below |
| 2 | STUN: this server, and servers that an admin adds | one or two UDP packets to each | it answers |
| 3 | api.ipify.org, then ident.me | HTTPS, as today | 1 and 2 gave nothing for the family, and an admin has not switched it off |

The first hit is the public address: lists, search, alerts and the map go by it,
so where the server and STUN differ, the one the server sees counts. It is the
way that the link takes, and it cannot be forged by an answer over UDP.
STUN is asked even if 1 is known: it costs a packet, and it is how several
exits show. All different addresses are kept, each with its source.

**When the address the server sees counts.** The server decides, since it knows
its front; the agent decides about its own side.

- It must be public: a Docker bridge, a load balancer inside or CGNAT is not.
- Behind a proxy, only the address that a trusted proxy (`--trusted-proxy`)
  names. A forwarding header from anybody else, `--listen-plain` without a
  trusted proxy, or a header that names yet another address (Cloudflare before
  nginx) all say that a proxy is between, so it does not count.
- Not if the link goes through another host (#595) or an HTTP proxy.
- A TCP load balancer with a public address of its own that hides the client
  cannot be recognised. The STUN address then differs, and the page shows both.

## Decisions

**Port: UDP, the number of `--listen`; on by default.** One number to open, and
the agent knows it: it asks the host and port that it dials. #646 can share it:
the first byte tells QUIC and STUN apart (RFC 9443). `--stun-listen` chooses
another address or `off`. A port in use is a warning, not a failed start.

**An old Compose file or firewall loses nothing.** The question gets no answer
within 0.7 s, and that server is not asked again for an hour, or until there is
a new link or network. The websites then answer as today. The agent looks for
the address while it collects the rest, where today it does so afterwards.

**The server tells the agent what to ask,** in the request for the system
information that it sends on each link: the address it sees, whether it answers
STUN, the other servers, whether websites are allowed. With an old agent or an
old server all is as today. A changed setting counts from the next question.

**No answer larger than its question.** A question shorter than the answer
(32 bytes for IPv4, 44 for IPv6) is dropped, so our agents fill theirs up. Only
the binding question is answered, with the address alone and no error replies.
Each address (a /64 for IPv6) gets 50 answers a second, and 4096 addresses are
counted at most; more are dropped. So a false sender gains nothing, and an office
of hosts behind one address still fits after a restart.

**The answer must belong to the question:** a random transaction ID, and only
from the address asked. Private and reserved addresses, also of CGNAT, are
dropped, whoever names them.

**An own codec,** about 100 lines in `internal/stun`. One question and one
attribute are needed; `pion/stun` brings TLS, DTLS and authentication.

**When it is asked.** At every new link, at once: a new network nearly always
means a new link. Else when somebody asks for live system information. Never
twice in 5 minutes, unless the address that the server sees, the settings or the
host's own outgoing address changed. No timer. No longer while enrolling: the
server cannot say then that the websites are off, and the link follows at once.

**A host behind another host** asks STUN and the websites by itself, never
through the carrier, whose address would be the answer. Without a way out it
has no public address, which is true.

**Several replicas** each answer alone; nothing is shared. **Without UDP** (a
Cloudflare tunnel, an Ingress) 1 and 3 remain, and an admin can add the address
where a STUN server does listen.

## Settings and storage

- Admin settings `public_address.websites` (on) and `public_address.stun_servers`
  (`host:port`, at most 5; none, so no more third parties than today).
- `hosts.public_addresses` (migration 000153), a JSON list of address, source
  and who said it. `public_ipv4` and `public_ipv6` stay (the first hit).
- Before the merge: 000153 creates the trigger `host_list_rev_host_update` anew.
  If another migration changes it as well, the later one needs the columns of both.
- `egress_ip` behind a trusted proxy becomes the client's address, not the proxy's.

## Host page

Each family has its address, where it is, and under it how it was found:
"Seen by the server", "STUN (this server)", "Website api.ipify.org". Other
addresses follow in the same way: [wide](public-address/host-1440.webp),
[narrow](public-address/host-390.webp), [settings](public-address/settings-1440.webp).

## Helm and Compose

Compose publishes the port for UDP as well. The chart leaves it off: many load
balancers refuse TCP and UDP in one Service. `service.stun: true` turns it on.
