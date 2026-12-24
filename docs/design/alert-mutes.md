# Muting alerts for a while (#614)

**Status: accepted and built.** Tonight web-01 is under maintenance: for 2 hours nobody is
woken, and it ends by itself. Today somebody switches a rule off, which also ends its
alerts, and has to remember to switch it on again.

**A mute holds messages back. It never stops the recording:** alerts open, count and
end as always and are in the list at once.

## What a mute is

| | |
|---|---|
| Hosts | one host, the hosts with a tag, or all of the project |
| Rule | one, or all |
| Time | from now or a later time, to an end that is always set. At most 30 days long, and planned at most 30 days ahead |
| Reason | optional, up to 500 bytes, like the note of an expected problem |

- *Mute…* on an alert fills in its host and its rule, on a host the host, on a rule the
  rule. There is no mute of a single alert: acknowledging already does that.
- "All hosts, all rules" is the whole project, for work on the network. It needs no
  form of its own.
- A tag counts as it is when a message is due, so a host tagged later is muted too.
- **Login after failed attempts** is sent all the same, unless the mute names that rule:
  maintenance does not cause it, and an intruder may.
- A mute can be ended early, and its end moved. One that has not begun is
  deleted instead. For anything else, make another. Where
  several cover an alert, it is quiet until the last one ends.

## What is sent

| What happens | Message |
|---|---|
| An alert opens in the mute and is still open at its end | one, at the end, together with all others |
| It opens and is over, or acknowledged, before the end | none |
| It was sent before the mute and is over in it | "is over", at the end |
| It was sent before the mute and is still open | none, it was told |
| A host goes offline and comes back (*Hosts online and offline*) | none; only a state other than the last one told is sent, at the end |
| Other events of a channel, such as an opened terminal; tests | sent as always |
| A message that was already on its way, and is tried again | sent |

- Hosts going online and offline are held back only by a mute of all rules. The same
  goes for the bot of the whole server, or it would wake people about web-01.
- There are no repeats and no escalation today, so nothing to settle. A channel gets
  one message with everything that is due, with [the same in one line](#the-same-in-one-line).
- When nothing is left at the end, nothing is sent, also not "the mute is over".

## Who, and what is recorded

- `alerts:ack` may mute: operators and admins, the same who may mark a problem as
  expected. Whoever may read alerts sees the mutes. No new permission.
- A mute keeps who made it, when and why, and who ended it early. Making, moving and
  ending are in the activity log.
- The list has the running mutes first, then the planned, then the ended, which stay for 90 days.

## How it is built

- **Table `alert_mutes`** (migration 000124): project, host or tag or neither, rule or none,
  start, end, reason, made by and at, ended by. It stays when its
  host or rule is deleted, as a record. A project may have 100 that are not over.
- **Sending looks at it, not the engine.** Notices already wait in `alert_notices` and
  `host_notices` until a channel's next message. A notice that a running mute covers is not
  due. No job has to run at the end: the notices are due again, also after a restart or
  on another server.
- When a notice is due after a mute that covered it, and its alert is no longer open, it is
  dropped with its "is over".
- The server's bot keeps the last state it told of a muted host, and compares again after.
- **API:** `GET` and `POST …/alert_mutes`, `PATCH …/alert_mutes/{id}` for another end, `DELETE` to
  end it now. An alert has `muted_until_ms` while it is muted.
- **MCP:** no tool.

## The same in one line

The network of a room fails and 12 hosts go offline. A channel had one message with 12 lines; now it is one line, and
one again when they are back. The time between messages stays: 30 seconds, 5 minutes for mail.

```
[medium] 12 hosts offline: web-01, web-02, web-03 and 9 more
[high] 5 hosts (db-01, db-02, db-03 and 2 more): New SSH key for root
[medium] 3 hosts (web-01, web-02, web-03): High usage, such as: Disk / is 97% full
```

- **The same** is the event, rule, severity and title, without a percentage or a count in it. So a disk or a service is
  a subject of its own, and logins from two addresses stay two lines.
- An alert about no host, such as a failed script, always has a line of its own. A mute of its rule or of the whole
  project holds it back, one of a host or a tag does not.
- From **three different hosts** on, with **three names**. The line stands where the first of its alerts would, so
  the most severe comes first. Details are left out; the link leads to the list.
- All text channels use it (`message.lines`), also at the end of a mute. JSON lists each alert and host, up to 50, as before.
- Up to 5,000 alerts and hosts of a message are read for it. More are counted at the end: *and 200 more, 5200 in all*.
- Channels write English only, as they did: a channel has no language.
- The bot of the whole server sent a message for each host. It now sends one for three or more hosts of a project, in Chinese
  like its built-in text, and at most every 30 seconds. With an operator's own template each host keeps its
  message, because a template is for one host.

## Pictures

A tab *Mutes*, a line over the alerts while something is muted, a mark on each muted alert,
and a line on the host's page. The data is made up.

![1440 wide: the alerts with a line about what is muted, the list of mutes, and the form](alert-mutes/desktop.webp)

![390 wide: a host whose alerts are muted, the list of mutes, and the form](alert-mutes/phone.webp)

## What others do

- **Grafana:** a silence has a start and an end, [without a longest
  time](https://grafana.com/docs/grafana/latest/alerting/configure-notifications/create-silence/), and does not stop the
  evaluation. Ended ones go after 5 days. Taken: all but the missing limit, because a forgotten
  mute is the danger here.
- **Alertmanager:** [matchers on labels](https://prometheus.io/docs/alerting/latest/alertmanager/), also
  regular expressions. Not taken: host, tag and rule are what we have.
- **Uptime Kuma:** [maintenance](https://github.com/louislam/uptime-kuma/wiki/Maintenance), once or
  repeated by day, week, month or cron. Taken: planning ahead.

## Not in the first version

Mutes that repeat, by severity or by channel, several hosts without a common tag, and a mute from
the list of hosts.

## Decisions

1. The whole project may be muted, by the same people, with the line over the alerts.
2. *Login after failed attempts* is sent in spite of a mute, unless the mute names the rule.
3. The longest time is 30 days.
4. A mute also holds back the bot of the whole server, for its hosts.
5. Mutes that repeat, such as every Sunday at 02:00, come later, when somebody asks.
6. A reason is not needed, as with expected problems.

## Before the merge

- claude/next-2.1.0 is merged in up to 74d42f465, with `docs/swagger.*`, the types of the web UI and the clients generated
  again. The migration is 000124.
- `alerts:ack` is as it was, also its description, *Acknowledge alerts*. When the texts of permissions change next,
  it can say *Acknowledge and mute alerts*, also in `docs/permissions.md`.
- `desktop/frontend/vite/sizeLimits.json`: 218 kB instead of 215 for the image and media viewers of a host. They load the
  shared code of the host page, which got the 0.6 kB that loads the dialogs of mutes, and the table code is now two
  files, 0.7 kB more. Nothing of the alert pages is in them.
- With claude/615-saved-scripts: `alertLine` is in `internal/alerts/channel_lines.go` now and leaves out an empty host as
  that branch does; its `alertPath` stays in `channel_message.go`.
- `task e2e:screenshots` takes `alert-mutes.webp` for the guides, in English and Chinese.
