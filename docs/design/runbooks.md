# Automatic responses (#469)

**Status: proposal, nothing is built.** Recommendation: **no runbooks.** Build
one fixed behaviour instead: after a suspicious login the server **collects
that host sooner**. Everything else is done by a person, or by the owner's own
automation, for which the alert webhook and the API are enough today.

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
  below. **A worked example is missing in the docs** (receive, check the
  signature, collect, answer). That is one page and helps more than an engine.

## Smallest useful version: collect sooner

The first thing anyone wants to know after a suspicious login is what changed.
Autostart and containers are collected once a day, so the answer can be a day
old; the login itself is known after an hour at most.

**While a `login_after_failures` alert is open and not acknowledged, for 24
hours at most, its host has autostart, containers and command history collected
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
- **Storms:** each kind and host at most once an hour, however many alerts there
  are. The four places for daily collections stay the limit. If each took 5
  seconds, a guess to be measured first, that is 2,880 an hour, or 960 hosts.
  Hosts that do not answer use up two minutes each, so then it is only 40. So:
  at most 100 hosts at a time are collected sooner, the newest alerts first. The
  others keep their normal turn, and the log says how many.
- **Not for `ssh_key_added`.** New keys usually come from a rollout to the
  whole fleet at once: the largest storm for the least reason.
- **Visible:** the status line of a kind says "Last collected 3 minutes ago
  after an alert", and the next run is the real one. Like every scheduled
  collection it is not in the activity log.

This removes the weak point of [*Around this alert*](diagnosis.md) (#474): "not
collected since the login" is over after minutes. It is of use without it too:
[Changes](../host-inventory.md#changes) shows the same, and new findings open
their alerts within the hour rather than the day.

**Size:** about 100 lines of Go (one query, the due time in one place for
scheduler and status, a new trigger `alert`), 5 of TypeScript, 200 of tests
and two paragraphs of docs. No API, no form, no setting.

**Tests:** due at once and then hourly; ends when acknowledged, after 24 hours
or with the rule off; policy off and interval 0 win; 101 hosts; a failed
collection keeps its growing pause; the finding it brings starts nothing.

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

## Is it worth building now?

- **Runbooks: no.** What is safe is one thing, and what is not safe should not
  start by itself. An engine with a form, a history, dry runs and limits, for a
  list with one entry, is a bad trade.
- **Collect sooner: yes.** Small, no new risk, and it makes alerts, changes and
  #474 better. After #453, which is done, nothing blocks it.
- **The docs page for webhooks: yes**, before anything else.

## Decisions for the owner

1. **Close #469** with "collect sooner" and the docs page? Recommended: yes.
2. **Command history as well?** Recommended: yes. It follows the policy, and the
   permission to read it stays `inventory:history`.
3. **On for everybody**, as the rule is on by default? Recommended: yes. It
   reads nothing that is not read daily.
