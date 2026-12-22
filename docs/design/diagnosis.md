# Automatic diagnosis (#474)

**Status: proposal, nothing is built.** Recommendation: **no diagnosis
engine.** Build one small part, *Around this alert*, for two kinds of alert,
once the inventory changes (#453) are in. Leave the rest of the issue until
the data for it exists.

## The question it should answer

An alert says *what* happened. The next question is *what else* happened on
that host at that time. Today a person opens three or four views and compares
times by eye.

| Exists | Says | Does not say |
|---|---|---|
| Findings | This is badly configured, with evidence and a remedy | When it came, or what came with it |
| [Alerts](alerts.md) | This is new, or over a limit | What else changed on the host |
| [Inspections](inspections.md) (#470) | So many hosts fail this check | The same |
| [Changes](../host-inventory.md) (#453) | This was added, removed or edited between two collections | Whether it has to do with an alert |
| [Usage](host-metrics.md) (#553, #450) | How busy, which services, what was ended for lack of memory | What changed before |

Findings, alerts and inspections **already are** the "structured findings with
severity, evidence and suggested action" of the issue. A fourth list of
problems, with a severity of its own for the same facts, would be worse than
none.

## The rules of the issue, one by one

| Rule | Data today | Verdict |
|---|---|---|
| New persistence or keys after a login | Login events (hourly), SSH keys (hourly), autostart and containers (daily), as changes | **Build.** No view joins them, and it matters most |
| Memory ran out, or pressure, against the services using most | Recorded per minute. The alert names process, service and whose limit it was. *Usage* names the services of a busy minute | **Build a small part:** show it in the alert, with changes to that service or container |
| Disk full against the largest directories | The mount and its curve. Sizes of directories are never collected | **Not now.** Walking a full disk is expensive; a person can do it from the terminal. When it began to grow is on *Usage* |
| Failed service against a changed configuration | Neither: the state of services is read live, contents of files are #466 | **Not now.** Needs #466 and a collector |
| Port conflict | A conflict shows only in the log of the service that did not start. Logs are not stored | **Not now** |
| New variables after a login | Step 2 of #453 | Comes by itself with that step |

## Smallest useful version: *Around this alert*

A section in the open alert, below its details. At most ten rows, each a fact
with its time and a link to the view that has it. The server computes it when
somebody opens the alert.

**`login_after_failures`, `ssh_key_added`**

> **After this login** (from 02:14, 24 hours)
> - 02:14 `deploy` logged in from 203.0.113.9 after 212 failed logins
> - between 02:00 and 03:00: SSH key added for `deploy`
> - between Tue 09:10 and Wed 09:10: cron job added in `/etc/cron.d/sync`. *May be from before the login*
> - Containers: no change. Autostart: last collected before the login. **Collect now**

- *Login:* starts at the login itself, read from the login events. Shows other
  logins and `sudo` of that user and address, and changes of kind `ssh_audit`,
  `autostart` and `containers`.
- *Key:* the same, starting at the collection before the key was seen, so it
  has the logins during which it can have been added.
- Order: what is certainly later first, then what may be, then by severity.

**`oom_kill`, `usage_high` for memory and memory pressure**

> **Before this** (24 hours)
> - 14:02 to 14:07: `postgresql.service` used most memory (71 %)
> - ended for lack of memory 3 times since 11:40, always at the limit of the service
> - between Mon 09:00 and Tue 09:00: container `shop-worker` changed: image

- Changes are shown only when they concern the service or container named in
  the alert. "Something else changed that day" is true every day.

**Rules for the words**

- It says *before*, *after* and *may be*, never *because*. A change has a time
  range, up to a day long, and nobody records who made it. There is no
  "confidence" number: the range is what we know.
- **Not collected is said**, never shown as "no change".
- No severity of its own, no message, no text written by a model.

## How it is built

- `internal/alerts/around.go`: per kind of alert one function that asks the
  existing lists (`AuthEvents`, `InventoryChanges`, `HostUsage`, `OomKills`) for
  a host and a time range. **No table, no migration, no background job, no
  setting**, nothing new on hosts. Deleted source data is simply absent.
- `GET alerts/{id}/around` and the MCP tool `get_alert_context`. An assistant
  then has the facts in one call; a written summary (the last point of the
  issue) is up to the user's own assistant and needs nothing here.
- **Permissions:** each source asks for its own permission
  (`inventory:read`, `hosts:read`); a missing one gives "2 sources hidden". Titles
  of changes only: no commands, no values of variables. Names from failed
  logins stay hidden, as they may be passwords.
- **Load:** four indexed reads of one host, when an alert is opened.
- **Tests:** per rule a fixture with a hit, with nothing, with a change that
  straddles the login, with a source not collected, and without a permission.

Rough size: 400 lines of Go and 100 of TypeScript, tests not counted. The
[timeline](https://github.com/WangYihang/Platypus/issues/468) needs the same
readers with the same time ranges. So write them once: whichever comes first
brings them.

## Is it worth building now?

- **The whole issue: no.** Three of its six rules have no data. The other
  results would repeat findings and alerts in a second list.
- **For logins and keys: yes, but not urgent.** It is the only join that no
  view offers, and in an intrusion it saves the most time. It is weaker than it
  sounded while autostart and containers were collected once a day: right
  after a login the honest answer was "not collected since". Since #469 it is a
  matter of minutes, for the hosts [collected sooner](runbooks.md).
- **For memory: little.** The alert and *Usage* have nearly all of it, one
  click away. It is only worth adding because the section is there already.
- **The alternative is the timeline (#468).** With a link "what happened around
  this time" from the alert it gives perhaps two thirds of the value, for every
  kind of alert, and is wanted anyway. What it lacks: it does not leave out what
  has nothing to do with the alert, and does not say what was not collected.

**Recommended order:** #453, then #468 with that link, then this section for
the two login kinds if people still compare by hand. If #468 is far off, build
this section first.

## Decisions for the owner

1. **Close the "engine" of #474** and keep *Around this alert*? Recommended: yes.
2. **Timeline first?** Recommended: yes.
3. **Collect autostart and containers after a `login_after_failures` alert**, by
   itself? Recommended: yes, as a second step: it turns "up to a day" into
   minutes, on the hosts where it matters. It is a read the schedule does
   anyway, and the policy still applies.
