# Alert rules (#467)

**Status: accepted** (2026-12-22), with the
[decisions](#decisions) recorded below. All steps are built.
For users: [alerts](../alerts.md).

An alert rule watches data the server already stores and opens an alert
when something new and worth a look happens. Alerts are listed in the web
UI, stay in a history, and can be sent to a webhook.

* [Facts that shape the design](#facts-that-shape-the-design)
* [First version, and what waits](#first-version-and-what-waits)
* [Rules](#rules)
* [Alerts](#alerts)
* [Evaluation](#evaluation)
* [Webhooks](#webhooks)
* [Host events and a proxy](#host-events-and-a-proxy)
* [Other events](#other-events)
* [Permissions, audit, API](#permissions-audit-api)
* [Tables](#tables)
* [Load](#load)
* [UI](#ui)
* [After an upgrade](#after-an-upgrade)
* [Steps](#steps)
* [Decisions](#decisions)

## Facts that shape the design

| Fact | Where | Consequence |
|---|---|---|
| Before step 5, login records and the SSH audit were collected when an agent connects, on demand, and every 24 h | `inventory.schedule_interval_hours` | On a host that stays connected, an alert on them can be a day late ([decision 1](#decisions)) |
| A full security scan runs only when a person starts one; the SSH audit's findings are collected on the schedule | `ops_security.go`, `internal/inventory/kinds.go` | Without scans, only SSH findings can raise an alert. Scheduled scans are #470 |
| Listening ports are read live by the `sys-net` plugins and not stored | `CROSS_PLATFORM.md` | No "new listening port" rule until #453 stores them |
| Each SSH audit replaces the host's keys and findings | `SSHAuditRepo.Save` | "New" needs a stored record of what was there before |
| A user name in a failed login may be a password (`name_private`) | `000071_auth_events` | Alerts and webhooks never contain it |
| A server-wide Feishu bot already reports every host going online or offline | `internal/notify` | It stays as it is. Its message code is reused |

## First version, and what waits

**In:** seven kinds of rule, a rule editor with a preview, the Alerts tab,
acknowledging, history, webhooks (generic JSON, Slack-compatible, Feishu)
with retry, read-only MCP tools.

**Later:**

| What | Waits for |
|---|---|
| New listening port, new environment variable, new process | Stored changes (#453) |
| File integrity | #466 |
| Command matching a pattern | Its own design: a match quotes a command, which may hold a secret |
| Alerts with the browser closed | Web Push (#442) |
| Actions other than notifying | Runbooks (#469) |
| Discord and Telegram formats, email, escalation, quiet hours | Demand. Discord accepts the Slack format at `<webhook URL>/slack` |

There is no rule language. A rule is one of a fixed set of kinds with a
few typed parameters. This keeps the editor, the checks and the preview
simple. A new kind is one Go file, listed in a registry as inventory kinds
are.

## Rules

| Kind | Opens an alert when | Parameters (default) | Severity | On by default |
|---|---|---|---|---|
| `ssh_key_added` | An account accepts an SSH key it did not accept before | none | high | **yes** |
| `login_after_failures` | A login succeeds from an address that failed at least N times in the W minutes before it, on that host | N (10), W (60) | critical | **yes** |
| `finding_new` | A finding of at least severity S appears, or an existing one becomes more severe | S (high) | the finding's | **yes** |
| `login_failures` | At least N logins fail on a host within W minutes, over all addresses | N (50), W (10) | medium | no |
| `host_offline` | An approved host has not been seen for T minutes | T (15) | medium | no |
| `host_indirect` (#595, later) | A host has not reached the server directly for 10 minutes, but through another one | none | low | no |
| `usage_high` (#553, later) | A disk, the memory or the CPU of a host is at P % or more for T minutes | metric (disk), P (90), T (15) | medium | **yes**, in projects made with v2.4.0 or later (#670) |
| `disk_filling` (#670, later) | At the rate of the last 17 days a disk will be full within D days ([design](disk-forecast.md)) | D (7) | medium | **yes** |
| `host_health` | A thing on a host gets a problem of at least severity S that the collection of `hardware` finds, one alert for each thing (#581) | S (high) | the problem's | **yes** |
| `service_failed` (#583) | A service or timed job fails, or restarts by itself 3 times within 15 minutes, of at least severity S, one alert for each | S (medium) | the problem's | **yes** |
| `backup_problem` (#585) | A backup check finds that a backup is missing, too old, empty or much smaller, of at least severity S, one alert for each check and host, also at its first look | S (medium) | the problem's | **yes** |
| `vulnerability_new` (#603) | The server learns of a vulnerability of at least severity S in an installed package, or of its repair; only with a repair, one alert for each package and host ([design](known-vulnerabilities.md#alerts)) | S (high) | the vulnerability's | **yes**, while the comparison is on |
| `oom_kill` (#450, later) | The kernel of a host ends a process for lack of memory | none | medium | **yes** |
| `item_new` (#453, later) | A collection finds an autostart entry, a container, a port or a program that is new on a host. More than 10 of a kind in one collection are one alert | items (all but program) | medium | no |
| `machine_changed` (#634, later) | A host reports other hardware than before ([design](machine-identity.md)) | none | medium | no |

- **Why some are off.** A host with SSH open to the internet sees failed
  logins all day, so `login_failures` would always be open there. Laptops
  and nightly shutdowns do the same to `host_offline`, and the Overview
  already lists offline hosts.
- **One alert per host for a failure burst**, naming the five busiest
  addresses. One per address would let a botnet open thousands.
- **Built-in rules** are one row per kind and project. They can be edited
  and turned off, not deleted. Admins can add more rules of the same kinds,
  for example `host_offline` after 5 minutes for `env=prod`.
- **At most 50 rules** in a project, since each is evaluated for every host.
- **Changing a rule** leaves its active alerts. A finding that is gone ends
  its alert also when the rule no longer covers its severity.
- **Scope:** all hosts of the project, or those with a tag, optionally
  without those that have another tag (`TagFilter`). Tagging a host
  `alerts=off` and excluding that tag silences one host.

## Alerts

One row per rule and *subject*: host and key for SSH keys, host and finding
for findings, host and address for a login after failures, the host alone
for the other two.

| State | Meaning |
|---|---|
| `open` | Nobody has dealt with it |
| `acknowledged` | A person has seen it: who and when is stored |
| `resolved` | The condition ended by itself, or the rule was turned off or the host archived. The reason is stored |

- **Conditions** (`host_offline`, `finding_new`, `host_health`) resolve by themselves when
  the host returns or a later result no longer has the finding.
  Acknowledging one keeps it quiet until then. If a finding gets more
  severe, the alert opens again.
- **Events** (`ssh_key_added`, the two login kinds, `item_new`, `machine_changed`) cannot be undone, so
  they never resolve by themselves. Acknowledging closes them. Removing the
  key does not: an intruder may remove it too.
- **Deduplication.** `active_key` holds the subject while the alert is
  active and is NULL afterwards. `UNIQUE (rule_id, active_key)` lets the
  database refuse a second active alert. A repeat raises `count` and
  `last_seen` on the first one.
- **Cooldown** (per rule, default 60 minutes). A subject that comes back
  within the cooldown reopens its last alert instead of starting a new one,
  and sends no message. A host that flaps is one alert with a count.
- **History** is kept forever. `alerts.retention_days` (default 0) deletes
  finished alerts through the existing reaper.

## Evaluation

The elected leader runs one task, `alerts`, next to the other singleton
work.

**When data arrives.** Database triggers, as for the host-list revision
(000044), raise a revision per host and source:

| Source | Raised by a write to | Read for |
|---|---|---|
| `ssh_audit` | `host_inventory_status`, kind `ssh_audit` | keys, findings |
| `auth_events` | `host_inventory_status`, kind `auth_events`, which is written when a collection ends | both login kinds |
| `security_scan` | `host_security_latest_scans` | findings |

Triggers also catch writes of an older replica during a rolling upgrade.
Every 10 s the leader takes the rows whose revision differs from the
evaluated one and compares the host's current data with the *baseline*,
the compact record of what it knew before.

**On a timer.** Every 60 s one query per `host_offline` rule finds hosts
that went quiet, and one finds those that came back.

**Exactly once.** One transaction writes the alerts, their webhook
deliveries, the new baseline and the evaluated revision. It commits only if
the evaluated revision is still the one that was read.

| What happens | Result |
|---|---|
| The leader stops before the commit | Nothing was written. The next leader evaluates again |
| The leader stops after the commit | The revision is done. Nothing repeats |
| Two leaders overlap for a moment | The second commit finds the revision moved and is dropped. For the timer, the unique key refuses the second alert |
| Data arrives during the evaluation | The revision moved on, so the host is evaluated again |
| No server runs for a while | The revisions wait in the database |

**What counts as new:**

- **First result of a host and source:** it becomes the baseline and opens
  nothing. A newly enrolled host therefore does not report its existing
  keys and findings. They are on its page and under Security.
- **Rules that are off or changed** do not affect the baseline, so turning a
  rule on never reports old data.
- **Incomplete results.** An audit can leave accounts out, and a check can
  fail. What was not read stays in the baseline and is not taken as
  removed. A key of an account that was never read before does open an
  alert, worded "seen for the first time". A finding that appears after an
  incomplete result does too, worded "may be older".
- **Other inventory kinds** (autostart, containers, and what else puts its
  findings into `host_inventory_findings`) are a source each, with a
  baseline of their own. An unchanged content hash is not compared again.
  A finding that is missing is gone unless the collection left something
  out, or a container runtime does not answer that did when the finding was
  last seen. When the rules version changed, or the agent now reports file owners,
  what is found joins the baseline silently.
- **New checks.** If the server's SSH rules or the checks of a scan changed
  since the baseline, findings of checks that had not run before join the
  baseline silently. Otherwise an upgrade would alert on every host. A real
  problem that appears in that same collection shows under Security but
  opens no alert.
- **Logins** are chosen by when they were collected, not by their own time,
  so records that arrive late still count. The read overlaps the last one
  by a few minutes for collections running at the same time, and the
  baseline remembers which bursts were reported. Logins from before the
  baseline never count, nor do records more than 30 days old.
- **Offline.** A host must have gone quiet after the rule was turned on. A
  new leader waits 5 minutes first, so agents can reconnect after a server
  outage (their retry delay is at most 1 minute).

## Webhooks

Built as **channels**: a webhook is one kind of channel, Slack and Feishu
are others, and more kinds may follow. A kind has its own settings, checks,
message format, length limit and least time between messages
(`internal/alerts/channel_kinds.go`). Notices, deliveries, retries, sealing
and the address check are shared. The tables and the API know a channel's
`settings`, an object, and its `target`, which may be shown; they do not
assume a URL. "Webhook" below means any channel.

A webhook belongs to a project. A rule names the webhooks it sends to;
built-in rules name none, so nothing leaves the server until an admin sets
it up.

**Content.** Event (`opened`, `resolved`, `taken`, `released`), rule, severity, project, host
name and id, title, a short detail, count, times, and a link to the alert
(`--web-url`). The detail may name an account that exists on the host, an
IP address, a key fingerprint and a finding's title. It never contains
commands, environment values, a finding's evidence, key comments, or names
typed in failed logins.

**Sending:**

- The alert's own transaction writes one notice per alert, event and
  webhook. When a webhook is due, its waiting notices join one message.
- A receiver must never believe that an alert is over while it is open.
  `resolved` is sent once the alert has stayed resolved for 10 minutes. If
  it opens again before that, nothing is sent; if later, `opened` is sent
  again, also within the cooldown. A `resolved` in a message that has not
  arrived is taken out of it when the alert opens again, so a late retry
  cannot contradict the newer message. An `opened` that arrives late says
  that the alert is over, if it is.
- Only webhooks that were told `opened` hear `resolved`. Acknowledging
  sends nothing. `taken` and `released` are in [Working together](working-together.md#1-taking-an-alert-655).
- One message per webhook and 30 s at most. It lists up to 50 alerts and
  gives the total, so an outage of 3,000 hosts is a few
  messages. All the alerts are in the UI.
- Up to 8 attempts over about 12 hours. The attempt is stored before the
  request goes out. Statuses 408, 429 and 5xx and network errors are
  retried; other errors fail at once. News goes before earlier failures,
  and a message that arrives brings the waiting ones forward. *Send again*
  repeats a failed message.
- Two leaders cannot send the same message at once: the webhook's row is
  locked while one takes a message, and holds when the next may follow.
- Turning a webhook off gives up what was not sent.
- A server that stops between sending and storing the result sends the
  message a second time. Each message has a delivery id, so a receiver can
  drop it. Exactly once holds for alerts, not for webhooks.
- A failure shows on the webhook, on the alert and in a banner on the
  Alerts tab, with the HTTP status or a short reason. The response body is
  not kept.

**Secrets.** The URL often is the credential, so the whole URL and the
optional signing key are sealed with the KEK, like bulk tasks. After saving,
only the host name of the URL is shown, and neither is logged, audited or
returned. The generic format is signed with HMAC-SHA256 over the time and
the body.

**Address checks (SSRF).** Project admins choose the address, and the
request leaves from the server's network. So:

- HTTPS only, no user info in the URL, no redirects followed.
- The IP address is checked when the connection is made, after DNS, so a
  name that changes its address does not help. Loopback, private,
  link-local (cloud metadata), CGNAT, multicast and reserved ranges are
  refused, also inside IPv6 forms of IPv4 addresses.
- The operator can allow internal receivers with
  `--allow-internal-address 10.0.5.0/24`, which also permits plain HTTP there.
  A project admin cannot.
- `HTTPS_PROXY` is not used, because behind a proxy the server no longer
  sees the address it connects to. See
  [Host events and a proxy](#host-events-and-a-proxy).

## Host events and a proxy

**Host events.** A channel has a switch *Host online and offline*, off by
default. A rule still decides about alerts, so a channel gets alerts, host
events, or both.

- *Noticing.* The leader compares every 10 s who is online (seen in the last
  60 s, as in the host list) with a new table `host_presence`, the state that
  was last told. One transaction updates the state, if it is still the one
  that was read, and writes a notice for each channel with the switch on. So
  a restart or a second leader neither repeats nor loses a change. After a
  start, "offline" waits 5 minutes for the agents, as `host_offline` does.
- *Sending.* The notices join the channel's next message, next to alerts:
  same spacing, attempts, failure display and limit of 50 listed with the
  total. A message says name, time and link. One that arrives late also says
  what the host is by then, so an old "offline" cannot mislead.
- *Flapping.* A host has one waiting notice per channel, with its latest
  state. After two notices within 10 minutes the next waits for 10 minutes.
- *Failures.* Host events have no alert to show them on, so the channel gets
  a list of its messages with state, reason and *Send again*.
- *The server-wide Feishu bot* (gone since v2.3.0, see [One way out for messages](unified-messages.md); `--feishu-webhook`) stays the code it is, with
  its templates, its leader job and `HTTPS_PROXY`. It reports all projects
  and is not a channel. **Nothing is sent twice after an upgrade, because no
  channel has the switch on.** Later, a project that turns it on for a
  channel with the same URL as the bot is refused with that reason; two bots
  in one group cannot be recognised, so the form says when the server has
  such a bot.

**Proxy.** `--alert-channel-proxy` (or its `-file`), for the operator only:
`socks5://proxy:1080` for every kind, `telegram=socks5://...` for one. Without
it channels connect directly, as now, and `HTTPS_PROXY` is still not used:
whoever has it set would otherwise lose the address check unnoticed.

A proxy resolves the name itself, so the server cannot check the address.
It decides by name instead, for each request, in this order:

| The receiver | With a proxy |
|---|---|
| Is a fixed host of the channel's kind, such as `hooks.slack.com` | Through the proxy, `https` and port 443 only |
| Is a host name in `--allow-internal-address` (new: it takes names too) | Through the proxy, `https` only. The operator vouches for the name |
| Resolves only to addresses in `--allow-internal-address` | Direct, and the dialler accepts only those addresses |
| Anything else, so every own JSON receiver not named by the operator | Refused, with the flag in the reason |

There is no fallback: when the proxy fails, the message is tried again.

An internal address stays out of reach even if the proxy resolves a fixed
name wrongly: the certificate has to be valid for that name. Redirects are not
followed. The proxy's address and password are in no error, log or answer.

**Fixed names are not resolved before the request.** Where a proxy is needed,
public names often do not resolve, or resolve to false addresses because the
service is blocked, and that check would refuse Telegram exactly there. It
would add nothing to the certificate. A proxy that opens TLS with an
authority the server trusts sees everything; the docs say so.

**Tables** (one migration): `alert_channels.host_events`; `host_presence`
(host_id, online, changed_at), which the first round after the upgrade fills
while no channel has the switch on; `host_notices` (channel_id, host_id,
hostname, online, at, noted_at, due_at, delivery_id).

## Email

**The operator sets the server**, with flags of its own: `--smtp-address`
(host and port), `--smtp-tls` (`starttls`, the default, `implicit`, or
`none`), `--smtp-username`, `--smtp-password` or `--smtp-password-file`, and
`--smtp-from`. Certificates are always checked. With `starttls` a server that
does not offer it is an error, never a reason to go on without. `none` is for
a relay on the same machine or network and is refused together with an
account. The server is reached directly: not through
`--alert-channel-proxy`, and also at an internal address.

**A project admin sets recipients only**: at most 10 addresses, without
display names. Without an SMTP server the kind is listed as not available,
with the reason, and a channel from before says the same as its failure.

**One mail** goes to all recipients of a channel, who see each other. It has
plain text and simple HTML with the same content and says at its end which
channel of which project it comes from. Headers are encoded, and an address
with a line break or a second address in it is refused, so that a name from a
host adds neither a header nor a recipient. When the server refuses some
recipients, the others get the mail and the channel shows who did not; it is
not sent again, as the others would get it twice.

**Limits.** A channel sends a mail at most every 5 minutes, which also
groups the alerts: the first is told at once, what follows within 5 minutes
comes in the next one. A project may send 200 mails an hour
(`--smtp-hourly-limit`), where a mail to 5 people counts as 5 and a test
counts too. It is counted in the database, so that neither a restart, a
second server nor a new channel starts it afresh. At the limit a channel
waits and shows since when; its alerts are collected, no attempt is used up,
and the next mail says that it is late. A test is refused with the time to
wait.

**Threads.** A mail that tells that alerts are over refers to the mails that
told of them (`References`, `In-Reply-To`). Programs that follow these
headers show them as one thread. Gmail asks for the same subject as well, and
the subject says what happened, so there they stay apart.

## Other events

A channel can also be told of these (#549), each chosen on its own and all
off until then:

| Event | When | Fields besides the common ones |
|---|---|---|
| `host.pending` | An enrolled host waits for approval | host; `conflict` when it looks like a host that exists |
| `host.approved` | A host becomes approved, by a person or by its token | host; `automatic` |
| `bulk_task.ended` | The last host of a bulk task is done, or the task was cancelled | task id, kind, `result` (`succeeded`, `partial`, `failed`, `cancelled`), hosts by state |
| `terminal.opened` | Someone opens a terminal on a connected host, also when no shell starts then | host |
| `plugin.installed`, `plugin.upgraded` | A host confirms the plugin a person sent to it | host, plugin id, version, `from_version` |
| `enrollment_token.created` | An enrollment token or install command is created | its id, `type` |
| `inspection.ended` | A run of an inspection ended (#470) | inspection id, run id, name, `result`, counts of hosts and changes |
| `server.disk_low` | A disk of the server is low, then critical. Of no project, so only for channels of the server; on in a new one, since few messages come and after them none can | directory, `level`, free and total bytes |

- *Common fields:* `id`, `event`, `at`, `actor` (type, id, name) and `url`.
- *Never in an event:* commands, output, the shell, tokens, reasons and
  descriptions people typed, a caller's address. A user name with an `@` is
  left out, as it may be an e-mail address; the id stays.
- *Refused and failed calls* are no events. The activity log has them.
- *A bulk install* is one `bulk_task.ended`, not one event per host. The
  plugins that the server itself keeps on every host are no events either.
- *Personal access tokens* belong to a user, not to a project, so no
  project's channel is told of them.

**Where they come from.** The activity log has a row for all but the two host
events, written once per occurrence by the one server that handled it. The
notices are written in the transaction that inserts the row, for the enabled
channels of the row's project that chose the event. So nothing polls, no
operation has a new call, and several servers do not repeat an event. When
the notices cannot be written, the row is stored without them and the server
logs it: the log must not depend on a channel.

Reading the log later by its id would miss rows, as PostgreSQL may commit a
lower id after a higher one. The log has one gap that the events share: rows
wait in memory, usually for milliseconds, and a server that crashes loses
them.

"Waits for approval" has no row, and approving an approved host again has
one. So the host events are written where the state changes, in the
transaction that inserts or approves the host.

**Sending.** Events join the channel's next message, with the same spacing,
signature, attempts, address checks and *Send again*. A message has up to 50
events, and **the next ones follow in the next message, so none is left
out**: 100 hosts approved at once are two messages, 30 seconds apart. An
event keeps its `id` in every attempt, so a receiver drops repeats by it.

**The JSON** gets `events` and `version: 1`. The top `event` is `events` when a
message has nothing else. Fields can be added at any time, which receivers
have to ignore; a field that goes away or changes its meaning raises
`version`.

**Chat, push and email may choose them too.** The text counts them by kind and
lists them as far as it has room, for example "12 hosts approved". A limit to
the JSON webhook would be a rule more, and an opened terminal is worth a
message to people.

**Who may choose.** `alerts:manage`, as for the rest of a channel, and also the
permission to read the source: `activity:read`, for tokens `hosts:enroll`.
Otherwise a role without the activity log could have it sent to itself.

**Tables** (one migration): `alert_channels.events`, the names of the events,
and `event_notices` (id, channel_id, event, at, data, due_at, delivery_id), where
`data` is the JSON of the fields as they were when it happened.

## Language of a channel

Each channel has a language, English or Chinese (#644); JSON is always English. An
alert is stored once, in English and as codes with values
(`internal/sentence`), and put into the language of the channel when a message is
sent. Details of problems have no codes in the database: their closed list of forms, for
the web UI and the server, is `details.json` beside `findings.json`, and text of programs stays as it is.

![1440 wide: the form of a new channel in Chinese, with the language of its messages](alert-language/desktop.webp)

![390 wide: the same form](alert-language/phone.webp)

## Permissions, audit, API

| Who | May |
|---|---|
| `hosts:read` | List alerts and rules, but only of kinds whose source they may read: `inventory:read` for SSH keys, `inventory:history` for logins, `hosts:read` for the others. Bulk tasks do the same |
| `alerts:ack` (new, operators) | Acknowledge and take the alerts they may read, comment on them |
| `alerts:manage` (new, admins) | Change rules and webhooks, send a test, retry |

Audited: every change of a rule or webhook, test, retry, acknowledge, take, release and comment.
Alerts have their own history and are not copied to the activity log.

REST, under `/projects/{pid}`, lists paged as usual:

| Route | |
|---|---|
| `GET /alerts`, `GET /alerts/{id}` | Filters: status, severity, kind, host, time. One alert comes with its deliveries |
| `GET /alerts/summary` | Open alerts by severity |
| `POST /alerts/acknowledge`, `/alerts/take`, `/alerts/release` | Up to 200 ids |
| `POST /alerts/{id}/comments`, `DELETE /alerts/{id}/comments/{cid}` | |
| `GET`, `POST /alert_rules`; `PATCH`, `DELETE /alert_rules/{id}` | |
| `POST /alert_rules/preview` | What a rule would have found |
| `GET`, `POST /alert_channels`; `PATCH`, `DELETE /alert_channels/{id}` | |
| `POST /alert_channels/{id}/test`, `POST /alert_deliveries/{id}/retry` | |

MCP: `list_alerts`, `get_alert` and `list_alert_rules`. Webhooks are not
exposed.

A `/notify` event `alerts_changed` carries only the project id. It needs
`hosts:read`, and the page then asks for what the user may see.

## Tables

The migration `alerts` has the first three, `alert_channels` the channel
tables and `alert_finding_kinds` the triggers for the other kinds with
findings.
The triggers need a PostgreSQL version of the file.

| Table | Columns |
|---|---|
| `alert_rules` | id, project_id, kind, builtin, name, enabled, active_from, severity, params, scope, cooldown_sec, created_by, created_at, updated_by, updated_at. Unique (project_id, builtin) |
| `alerts` | id, project_id, rule_id, rule_name, kind, host_id, hostname, subject, active_key, state, severity, title, detail, count, opened_at, last_seen_at, acknowledged_at, acknowledged_by, taken_by, taken_at, finished_at, resolved_reason, texts and resolved_text (title, detail and reason by code, for the web UI). Unique (rule_id, active_key); indexes for the list, a host and open alerts |
| `alert_comments` | id, alert_id, user_id, body, created_at |
| `alert_sources` | host_id, source, project_id, rev, evaluated_rev, baseline. Primary key (host_id, source); partial index on `rev <> evaluated_rev` |
| `alert_channels` | id, project_id, name, kind, language, target, setting_names, settings (sealed JSON), enabled, next_send_at, last_ok_at, last_error, last_error_at, created_by, created_at, updated_by, updated_at |
| `alert_rule_channels` | rule_id, channel_id: where a rule sends |
| `alert_deliveries` | id, channel_id, state, attempts, next_attempt_at, error, created_at, finished_at |
| `alert_notices` | alert_id, event, channel_id, round, due_at, delivery_id. Primary key (alert_id, channel_id, event, round): a round is one `opened` and its `resolved` |

`alerts` copies the rule's and the host's name and has no foreign key to
either, so the history outlives both. Deleting the project deletes
everything. One index is added on
`host_auth_events (host_id, collected_at_unix)`; on a large timeline it
makes this migration take longer.

## Load

For 5,000 hosts. Measured on 4 cores with
`go test ./internal/alerts -run '^$' -bench . -benchtime 1x`, both
databases on the same machine:

| Work, per host | SQLite | PostgreSQL |
|---|---|---|
| Write that ends a collection, without the trigger | 0.05 ms | 0.25 ms |
| The same with the trigger | 0.11 ms | 0.51 ms |
| First evaluation of an SSH audit with 20 keys | 0.42 ms | 2.6 ms |
| Evaluation when nothing changed | 0.28 ms | 1.9 ms |
| Evaluation that opens an alert | 0.74 ms | 3.9 ms |

The offline check takes 0.02 s (PostgreSQL 0.05 s) with all 5,000 hosts
offline, and 0.2 s (0.4 s) when it opens their alerts. Collecting logins
and SSH keys hourly therefore costs the engine 3 s of work an hour on
SQLite and 19 s on PostgreSQL.

- **Evaluations:** about 10,000 a day at today's interval, 240,000 a day
  (3 a second) if logins and SSH keys are collected hourly. Each reads one
  host by index. A write transaction is needed only when something changed;
  otherwise it is one autocommit update.
- **Hourly collection** (step 5), with agents that answer at once:

  | | Before | After |
  |---|---|---|
  | Finding out what is due, nothing due | SQLite 0.6 s, PostgreSQL 4.1 s, every 5 minutes | 0.07 s, 0.05 s, every minute |
  | Collections a second | SQLite 42, PostgreSQL 43 to 53 | SQLite 169 to 216, PostgreSQL 140 to 153 |
  | Longest wait of another write on SQLite, everything overdue | 2.7 s | 0.9 s |

  5,000 hosts need 2.8 collections a second. Agents take longer than
  these: calls of a real one took 0.03 to 0.17 s. 16 collections at once
  keep up as long as one takes less than 5.7 s on average. Before, most
  of the time went
  into counting the hosts that share a key, which read the whole fleet
  for every audit of a key that is on every host, inside the write
  transaction. It is now read before it, and at most every 10 minutes
  for a key on 100 hosts or more. Measured with
  `go test ./internal/inventory -run '^$' -bench Scheduler -benchtime 1x`.
- **Baselines:** 1 to 2 KB per host and source, at most about 1.5 MB for a
  host at the audit's limit of 20,000 keys.
- **Offline check:** one scan of the host table a minute. The Feishu monitor
  does the same every 5 s.
- **Login flood:** a collection stores at most 50,000 events per log. They
  are read as time, address and count only.
- **A mass outage** writes alerts in batches of 500 per transaction, so
  other writers are not held up.

## UI

**Alerts** becomes the seventh top tab, after Hosts, with the number of
open alerts. On a phone the tab row scrolls, as it does today. Sub-tabs:

- **Alerts:** a server-mode `DataTable` with severity, title, host, count,
  last seen and state, opening on *Open*. A row expands to the detail, a
  link to the source (the host's SSH, Logins or Security view) and its
  deliveries. Rows can be ticked and acknowledged together.
- **Rules:** kind, scope, webhooks, last alert, an on/off switch. The editor
  is a `FormDialog`.
- **Webhooks:** name, format, host name, last success or error, *Send test*.
  Admins only.

Red is for critical and high alerts and failed deliveries, grey for offline
hosts.

**Preview** in the rule editor runs the rule on stored data without writing
anything. It answers with the number of alerts, the hosts and up to 20
examples.

| Kind | Preview covers |
|---|---|
| Login kinds | The last 7 days. It reads at most 200,000 events and says so when it stops there |
| `host_offline` | Hosts that are offline that long now |
| `host_indirect` | Hosts that are connected through another one now |
| `finding_new`, `host_health` | Findings or problems of that severity now. It says that only later ones would alert |
| `ssh_key_added` | The number of keys and hosts in scope. Older states are not stored, so the past cannot be replayed, and it says so |

For 5,000 hosts with more login records than it reads, a preview takes
0.4 s on SQLite and up to 1.5 s on PostgreSQL.

**Overview.** "Needs attention" gets one row, for example "3 open alerts,
1 critical", linking to the tab. The findings and offline rows stay: they
say how things *are*, alerts say what *changed*. With the two noisy rules
off, an offline host is not shown twice.

**Freshness.** The Rules page says how often the data behind each kind is
collected, so nobody takes a daily check for live monitoring.

## After an upgrade

- Every project gets the seven built-in rules, three of them on.
- The first evaluation of each host records its baseline and opens nothing.
- No webhook exists, so nothing is sent.
- While old and new replicas run together, alerts wait until a new one leads.
- The Feishu bot goes on unchanged. With `host_offline` on and a Feishu
  webhook, an outage is reported by both.

## Steps

Each can ship on its own.

1. **Engine:** tables, triggers, evaluation, the five kinds, built-in rules,
   retention setting. REST and MCP for reading, acknowledging, and turning
   rules on and off. Tests on both databases: a stop at each point of the
   table above, two leaders, scale.
2. **UI:** the Alerts tab with the list and the rule switches, the Overview
   row, the `/notify` event.
3. **Rule editor:** own rules, parameters, scope, preview.
4. **Webhooks:** storage, address checks, sending, retry, tests, failure
   display.
5. **Faster collection** (decision 1). Comes right after step 1.

## Decisions

Decided on 2026-12-22: **1 B, 2 A, 3 A, 4 A, 5 A**, each as recommended.
With them:

- 1: hourly collections are spread over the hour, so hosts do not all
  report in the same minute, and the scheduler's throughput is measured
  first. This is done right after step 1.
- 4: the form's error text names the flag.
- The UI and the user documentation say that the first result of a host
  is only a baseline and that new checks after an upgrade open no alerts.
- A webhook message that lists 50 of more alerts gives the total.

The options were:

1. **How late may a login or SSH key alert be?**
   - A: up to a day, as collected today. No extra load.
   - **B (recommended): collect logins and the SSH audit every hour**, with
     a setting of their own. The scheduler runs four collections at a time;
     its throughput on thousands of hosts has to be measured first and
     probably raised.
   - C: every 15 minutes. Four times the work of B on every host.
2. **Which rules are on after an upgrade?**
   - **A (recommended): new SSH key, login after failures, new critical or
     high finding.**
   - B: all five. Expect many alerts on hosts reachable from the internet
     and on machines that are switched off.
   - C: none, until an admin turns them on.
3. **Where do alerts live in the navigation?**
   - **A (recommended): a seventh top tab**, with a count.
   - B: under Activity. Six tabs remain, but the count is less visible.
4. **Webhooks to internal addresses?**
   - **A (recommended): refused, unless the server operator allows a range
     with a flag.**
   - B: allowed for project admins. Simpler for internal chat servers, but
     a project admin could then reach services in the server's network.
5. **May webhook messages name hosts, accounts, IP addresses and key
   fingerprints?** Secrets are never sent either way.
   - **A (recommended): yes.** The message is useful by itself.
   - B: only rule, severity, number of alerts and a link.
