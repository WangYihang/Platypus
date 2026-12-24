# Muting alerts for a while (#614)

**Status: proposed.** Tonight web-01 is under maintenance: for 2 hours nobody is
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
- A mute can be ended early, and its end moved. For anything else, make another. Where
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
- There are no repeats and no escalation today, so nothing to settle. Grouping stays as it
  is: a channel gets one message with everything that is due.
- When nothing is left at the end, nothing is sent, also not "the mute is over".

## Who, and what is recorded

- `alerts:ack` may mute: operators and admins, the same who may mark a problem as
  expected. Whoever may read alerts sees the mutes. No new permission; the text of this
  one changes.
- A mute keeps who made it, when and why, and who ended it early. Making, moving and
  ending are in the activity log.
- Ended mutes stay in the list for 90 days.

## How it is built

- **Table `alert_mutes`** (migration 000124): project, host or tag or neither, rule or none,
  start, end, reason, made by and at, ended by. It goes with its host or rule.
- **Sending looks at it, not the engine.** Notices already wait in `alert_notices` and
  `host_notices` until a channel's next message. A notice that a running mute covers is not
  due. No job has to run at the end: the notices are due again, also after a restart or
  on another server.
- When a notice is due after a mute that covered it, and its alert is no longer open, it is
  dropped with its "is over".
- The server's bot keeps the last state it told of a muted host, and compares again after.
- **API:** `GET` and `POST …/alerts/mutes`, `PATCH …/alerts/mutes/{id}` for the end, now
  or later. An alert has `muted_until_ms` while it is muted.
- **MCP:** no tool.

## Pictures

A tab *Mutes*, a line over the alerts while something is muted, a mark on each muted alert,
and a line on the host's page.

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

## Open questions

| # | Question | Recommended |
|---|---|---|
| 1 | May the whole project be muted? | Yes, by the same people, with the line over the alerts |
| 2 | Is *Login after failed attempts* sent in spite of a mute? | Yes, unless the mute names the rule |
| 3 | The longest time? | 30 days |
| 4 | Does a mute also hold back the bot of the whole server? | Yes, for its hosts |
| 5 | Mutes that repeat, such as every Sunday at 02:00? | Later, when somebody asks |
| 6 | Must there be a reason? | No, as with expected problems |
