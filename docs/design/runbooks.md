# Automatic responses (#469)

**Status: decided and built.** There are **no runbooks.** One fixed behaviour
takes their place: after a suspicious login the server [collects that host
sooner](../alerts.md#collected-sooner). Everything else is done by a person, or
by the owner's own automation with the [webhook and the API](../alert-webhook.md).

## What exists

| The issue asks for | Today |
|---|---|
| Webhook, notification | [Channels](../alerts.md#kinds) per rule, eleven kinds, with repeats and a list of what failed |
| Collect again | *Collect now*, by hand; else hourly for SSH and logins, daily for the rest |
| Export of a host | [Host report](../host-report.md), by hand |
| Commands and plugins on many hosts | [Bulk tasks](../hosts.md#bulk-tasks): confirmed, audited, cancel and retry |
| Checks on a schedule | [Inspections](../inspections.md) |
| Disable a plugin | By hand, for admins |
| Isolate a host | Nothing. It would need a firewall plugin that can write |

What is missing is only the step from "an alert opened" to "something starts".

## Which response may start without a person

An attacker can cause alerts: ten wrong passwords and a right one are enough.
So the question is what somebody gains who starts the response *on purpose*.

| Response | By itself? | Why |
|---|---|---|
| Collect again | **Yes** | Reads what the schedule reads anyway, with the same policy, plugins and limits. The worst case is load |
| Make a report | Harmless, but not needed | A report has only what is stored, as far as its author may see it. Who is the author? A person makes it with two clicks, after the new collection |
| *Send* a report | **No** | It has host, user and address lists, and leaves the server. The alert has a link, which asks for a login |
| Tag a host | **No** | Tags decide which rules and inspections cover a host (`alerts=off`), so a tag can silence it |
| Commands, scripts | **Never** | As root, started by whoever can cause an alert, on input the host supplies |
| Stop services, disable users, isolate | **Never** | A way to shut out the owner: fail ten logins and succeed once, or spoil a check |
| Disable or enable a plugin | **Never** | Turns off the eyes just when they are needed, or gives a plugin its rights back |

"Never" means: not from an alert. A person who has looked can do all of these
today, and is asked to confirm.

## What the owner's own automation can do today

A channel of kind `json` posts each alert, signed, repeated until it is
accepted, with a `delivery_id` against doubles and the id of the host. The
receiver calls the [API](../api.md) with an access token. **That covers every
action of the issue that exists at all**, commands included, and the owner
decides about the risk in their own system.

- Give the token only the permissions it needs, and let it belong to a user who
  is a member of that one project: a token works in all projects of its user.
- Calls are limited (30 at once, then 10 a second), and are in the activity log
  under that user.
- What it lacks: it needs a program that runs somewhere and that the server can
  reach. Too much effort only to collect again, and the reason for the version
  below. [Act on alerts with a webhook](../alert-webhook.md) is a worked example.

## What was built: collect sooner

The first thing anyone wants to know after a suspicious login is what changed.
Autostart and containers were collected once a day, so the answer can be a day
old; the login itself is known after an hour at most.

**While a `login_after_failures` alert is open and not acknowledged, for 24
hours at most after the last such login, its host has autostart, containers and command history collected
at once and then every hour.**

- **It is a rule of the scheduler, not an action.** Every minute the scheduler
  asks which collections are due. It also reads the open alerts of this kind, and
  for their hosts a kind is due when its last attempt was before the alert, and
  after that as if the interval were an hour. No queue, no table, no migration.
  A restart or another leader loses nothing and repeats nothing.
- **Why again, not only once:** what an intruder does in the second hour counts
  too. Command history also because it is what intruders delete; what was
  collected stays on the server.
- **Whose rights:** nobody's. It is the schedule, which reads for the server
  itself. Who may *see* the result is decided when it is read. Switched off by
  what switches the schedule off: the policy of a host or project, an interval
  of 0, or the rule itself with its scope of hosts.
- **Loops:** impossible. A collection can open an alert about a finding, and
  that kind of alert collects nothing.
- **Storms:** a new login collects at once again, but 5 minutes after the last
  collection at the earliest, however many logins there are. At most 100 hosts
  at a time are collected sooner, the newest logins first. The others keep their
  normal turn, and their alerts name nothing that is collected sooner.
- **Others do not wait:** these collections have two places of their own beside
  the four for daily ones. In the four, a hundred hosts that do not answer, two
  minutes for each kind, would have held up everybody for two and a half hours.
- **Not for `ssh_key_added`.** New keys usually come from a rollout to the
  whole fleet at once: the largest storm for the least reason.
- **Visible:** the status line of a kind says "Last collected 3 minutes ago
  after an alert", and the next run is the real one. Like every scheduled
  collection it is not in the activity log.

This removes the weak point of [*Around this alert*](diagnosis.md) (#474): "not
collected since the login" is over after minutes. It is of use without it too:
[Changes](../inventory/changes.md#changes) shows the same, and new findings open
their alerts within the hour rather than the day.

The alert itself says which kinds are collected every hour, and until when.

### Measured

`scripts/task perf -- -sooner 100 sqlite 200`: 100 hosts are due for their three
daily collections, first alone, then at the same moment as 100 others have a
suspicious login. Simulated agents with 1,500 commands of history each, 4 cores
for everything. From the first to the last collection:

| | SQLite | PostgreSQL |
|---|---|---|
| 100 hosts due, alone | 7 s | 7 s |
| The same hosts, beside 100 with a login | 12 s | 11 s |
| The 100 hosts with a login | 13 s | 13 s |

No collection failed. With four places in place of two (SQLite) the hosts with a
login were not done sooner, and the others took 13 s.
Both wait up to a minute for the scheduler to look.

Simulated agents answer at once, so one real agent was measured too, on a host
made large: autostart with 400 services took 0.6 s, containers without a runtime
0.01 s, command history 7 s at the most the server stores (50,000 commands),
nearly all of the time. 100 such hosts would take 6 to 7 minutes of each hour
(calculated). A host with many containers was not measured.

## If a configurable response is wanted later

Not proposed. These rules should then hold, two of them already built for bulk
tasks and schedules:

- It runs as the user who set it up, and rights are **checked again each
  time** (`storedCaller`). When that user loses them, the response is switched
  off and says so; it never goes on with somebody else's.
- One field on the rule with a fixed list of responses, no steps, conditions or
  scripts. First in dry run, which writes what it would do.
- Limits per rule and per host, a pause after a failure, and what a response
  causes never starts another.

## Why no more than this

- **Runbooks: no.** What is safe is one thing, and what is not safe should not
  start by itself. An engine with a form, a history, dry runs and limits, for a
  list with one entry, is a bad trade.
- **Collect sooner: yes.** Small, no new risk, and it makes alerts, changes and
  #474 better. Command history is part of it: it follows the policy, and the
  permission to read it stays `inventory:history`. It is on for everybody, as
  the rule is: it reads nothing that is not read daily.
