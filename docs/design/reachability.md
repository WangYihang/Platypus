# Reachability: can this host connect to an address and port (#606)

**Status: built**, for the release after 2.0.0. How to use it is in
[Hosts](../hosts.md#check-a-connection).

**The question.** "Why does the application not reach the database?" On the
host, *Reachability*, `db.internal:5432`:

> **web-1 cannot reach db.internal:5432: no answer.** The name leads to
> 10.0.3.7. Nothing came back in 5 s, so a firewall drops the packets, or
> no machine has this address.

## Where it goes

| | Can it? |
|---|---|
| A plugin | No. `net.dial` allows addresses that are fixed when the plugin is signed, and one connection tells it no reason. `net.http` does not work yet |
| Port forwarding (#491) | Nearly. The agent has a dialer that resolves a name, tries its addresses and names the reason. It stops at the first address that answers, and knows nothing of TLS |
| **Choice** | `Check` beside that dialer in `internal/forward`, asked by an RPC, `ConnectCheckRequest` |

**One host and many are the same thing**: a bulk task of the new kind
`connect_check`. So the result is stored for each host, can be seen, repeated and
cancelled, and is recorded, with the code that commands have. No new table.

## What it does

1. Looks the name up as port forwarding does: `/etc/hosts` and the DNS servers of the host.
2. Connects to each address of the name, at most 8, at the same time. Each is *open*,
   *refused*, *no answer* or *unreachable* with the words of the system.
3. With TLS: a handshake with the first open address. It reads the certificate: names,
   issuer, end, and whether this host trusts it. No data is sent.

A host is *succeeded* if an application could use the connection: a port is
open and, with TLS, the certificate is valid for the name and trusted. Otherwise it is
*failed*, with a code: `name_not_found`, `name_lookup_failed`, `connection_refused`,
`timeout`, `unreachable`, `tls_failed`, `certificate`.

## Limits

- One address and one port in a request; no ranges, no lists. At most 500 hosts, 32
  at a time, and each request counts for the limit of calls that commands have.
- 5 s each for the name, the connection and TLS; 15 s in all.

**Who:** `hosts:exec`. The activity log has `connection.check` with target, hosts and
who; the task has the results.

## Decisions taken for the owner

| Decision | Price |
|---|---|
| The list of targets of port forwarding does not apply, nor its refusal of loopback and cloud metadata: `hosts:exec` reaches all of it with `curl`, and the check returns no data | An agent with `--no-forwarding` answers checks too |
| A certificate that the host does not trust is *failed* | An application with a CA of its own may work all the same; the text says so |
| TLS only from the first byte | PostgreSQL, MySQL and SMTP, which begin without TLS, can be checked for an open port only |
| No tool over MCP | An AI agent needs `exec` for it |
| No UDP: silence there means nothing | DNS or syslog servers cannot be checked |

## For the changelog

- **Reachability** (#606). *Reachability* on a host, or *Check a connection* for
  selected hosts, says whether they reach one address and port: what the name
  leads to, open, refused or no answer, the time, and with TLS the certificate and
  when it ends. Needs `hosts:exec` and is recorded. New: `POST
  /projects/{pid}/agents/bulk/connect`, the task kind `connect_check`. Agents
  have to be upgraded.
