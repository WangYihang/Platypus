# Usage statistics

**Nothing is sent unless an administrator says yes.** If one does, the server sends one small
message a week about itself: its version, its system, its database, how many hosts it has. The project uses
the totals to decide which systems to build for and what to improve.

> No release asks or sends yet. This page says what one does that has an address to send to. In
> every other one, and in a server you built yourself, the question and the switch are not there.

- [The question](#the-question)
- [What is sent](#what-is-sent)
- [What is never sent](#what-is-never-sent)
- [When](#when)
- [Switch it off for good](#switch-it-off-for-good)
- [What happens to it](#what-happens-to-it)

## The question

- **A new server** asks in its setup, after the second factor. Opening the page notes a *no*, so closing it
  or going on is a *no* too. Only *Share* is a *yes*.
- **A server that was set up before** shows one notice under *Admin → Server status*. It sends nothing while
  nobody answers, and the notice does not come back after an answer.

*Show the message* shows what would be sent from this server now. You can change your mind at any time under
*Admin → Server settings → Usage statistics*. For both you need `admin:settings`. An API token cannot answer.

When a new version wants to send other fields, the old *yes* does not count for it. It asks again, and sends nothing until then.

## What is sent

```json
{
  "format": 1,
  "version": "2.15.0",
  "system": "linux/amd64",
  "database": "sqlite",
  "hosts": "11-50",
  "host_systems": ["linux", "windows"],
  "age": "1-6 months",
  "features": ["alerts", "port_forwarding"]
}
```

| Field | Values |
|---|---|
| `format` | The version of this message |
| `version` | The version of the server, or `other` for a test version or a build of your own |
| `system` | `linux`, `darwin` or `windows`, with `amd64` or `arm64`, or `other` |
| `database` | `sqlite` or `postgres` |
| `hosts` | `0`, `1-10`, `11-50`, `51-200` or `over 200`, of those seen in the last 30 days |
| `host_systems` | Those of `linux`, `macos`, `windows` and `other` that your hosts have |
| `age` | Of the server: `under 1 month`, `1-6 months` or `over 6 months` |
| `features` | Those of `alerts`, `inspections`, `remote_desktop`, `port_forwarding`, `mcp`, `relay` and `replicas` that are set up, or were used in the last 30 days |

No other value leaves the server. The receiver refuses a message with any other field or value.

## What is never sent

Names and addresses of hosts, of the server or of people; commands, files and recordings; anything that
tells your server from another. The message has no number for the server, so two messages of
the same one cannot be put together.

The receiver sees the IP address that the request comes from, as with every connection. It neither
reads nor stores it. The receiver runs at Cloudflare, which does see it.

## When

Once in a calendar week (UTC), at a time that is drawn by lot when you agree. The first message goes out a day after the
*yes* at the earliest, so that you can change your mind. With [several replicas](deploy-kubernetes.md#several-replicas) one of them sends.

If the receiver does not answer within 10 seconds, or answers with an error, the server waits for the next week. It changes nothing else.
The settings show the last message, when it was sent and whether it arrived.

The server uses `HTTPS_PROXY` if it is set. The settings name the address that it sends to.

## Switch it off for good

```bash
PLATYPUS_USAGE_STATISTICS=off
```

or `--usage-statistics=off`, or `DO_NOT_TRACK=1`, which other programs know too. Then nobody is asked, nothing is sent,
and the switch in the settings is grey and says why. An earlier *yes* is kept: without the
switch, the server sends again, and the settings say so. Set it on every replica. [Configuration](configuration.md) has both.

To have no such code at all, [build the server yourself](https://github.com/WangYihang/Platypus/blob/main/CONTRIBUTING.md): only the release build sets an address to send to.

## What happens to it

Each message is added to the totals of its week and not kept. The totals are
on the website at `/usage-statistics/`, from 20 servers a week on. The same page says who is responsible.
It is there once a release asks.

A *no* stops the sending. There is nothing to delete, as nothing in the totals belongs to your server.

A restored [backup](backup.md) brings back the answer that the server had when it was made.
