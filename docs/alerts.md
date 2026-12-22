# Alerts

Alert rules watch the data the server collects and open an alert when
something new and worth a look happens. They are under *Alerts* in the
web UI, whose tab counts the open ones, and there are a REST API and MCP
tools ([below](#api)).

## Rules

Every project has seven built-in rules:

| Rule | Opens an alert when | Severity | On |
|---|---|---|---|
| New SSH key (`ssh_key_added`) | an account accepts an SSH key it did not accept before | high | yes |
| Login after failed attempts (`login_after_failures`) | a login succeeds from an address that failed 10 times or more on that host in the 60 minutes before | critical | yes |
| New security finding (`finding_new`) | a security scan, the SSH audit or the collection of [autostart](host-inventory.md#autostart) or [containers](host-inventory.md#containers) finds a critical or high problem that was not there before, or one becomes that severe | the finding's | yes |
| Many failed logins (`login_failures`) | 50 logins or more fail on a host within 10 minutes, over all addresses | medium | no |
| Host offline (`host_offline`) | an approved host has not been seen for 15 minutes | medium | no |
| High usage (`usage_high`) | a disk of a host is 90 % full or more for 15 minutes | medium | no |
| Out of memory (`oom_kill`) | the kernel of a Linux host [ends a process](hosts.md#usage) for lack of memory | medium | yes |

Three are off, because hosts reachable from the internet see failed logins all
day, laptops and nightly shutdowns go offline every day, and how
full a disk may be differs between hosts.

`usage_high` watches each disk, the memory or the CPU of a host, or how much
of the time something waited for memory (`memory_pressure`, Linux), as
[recorded](hosts.md#usage): add a rule for each. It opens an alert per disk
when every record of that time is at the limit or above. With more than one
record in five missing it opens none. The alert ends when usage is more than 2
points below the limit, 88 % for one of 90 %, or when the disk is gone. While the host is offline or not recorded, nothing changes.

**Waiting for memory** says better than memory in use whether a host has too
little: a host can be 90 % full and fine.
It starts at 10 % for 5 minutes. In a test a database with room for its data
stayed at 0 %, and one that was short of it was at 11 to 23 %. When very much is
missing it can fall again, to 5 % in that test, because everything waits for the disk instead.

`oom_kill` opens one alert per host and service, with a count. In containers it
is one per program: what restarts for ever, each time in a new container, is
one alert, which names the last one. It ends after 24 hours without
another. When the agent may not read the kernel's log, there is one per host.
A kill opens no alert when the server hears of it more than 24 hours later, or
when it was before the host was added.

### Change and add rules

Admins can change the name, the limits, the severity and the hosts of
every rule, and add rules of the same kinds, up to 50 in a project: host
offline after 5 minutes for `env=prod`, for example. A built-in rule can
be turned off but not deleted.

- **Hosts:** all of the project, or those with a tag, and without those
  with another tag. A tag is a key or `key=value`. To keep a single host
  quiet, tag it `alerts=off` and exclude that tag in the rules.
- **A changed rule leaves its open alerts as they are**, also those it
  would no longer open. They end as they would have; one about usage once
  usage is below the new limit.
- **Preview** runs a rule on the data the server has, without storing
  anything. The login rules run on the last 7 days, over at most 200,000
  login records; it says so when there are more. So does the one on memory
  that ran out, which counts each service or program once. For findings and SSH keys
  it counts what is there now, which is the baseline and opens no alert.
- A finding has its own severity, so a rule on findings has none.

### What does not open an alert

- **The first result of a host is only a baseline.** A new host does not
  report the keys and findings it came with; they are on its page and
  under *Security*. The same holds for every host when the server is
  upgraded to a version with alerts.
- **New checks after an upgrade open no alerts.** When the server or a
  plugin starts to look for something new, what it finds the first time
  joins the baseline, or every host would alert at once. **This includes
  a problem that really appears in that same collection:** it is under
  *Security* but opens no alert. The same holds when a check that is
  already known changes its rating with new rules.
- **What happened before a rule was turned on.** Turning a rule on
  never reports old data. A disk that is full then, and stays full for the
  time of the rule, does open an alert.
- **Records of logins older than 30 days** by the time they are
  collected.
- **More of a problem the host already has.** A finding is one per host and
  problem, with the places as evidence. When one container runs privileged
  and a second one starts to, or a second cron entry downloads a script,
  the finding is the same and opens no further alert, unless it gets more
  severe.

If an audit could not read everything, for example the keys of one
account, what it left out is not taken as removed, and is not new when it
is read again. A key of an account that was never read before does open
an alert: "SSH key of bob seen for the first time". So does a finding that
appears after an incomplete result, and the alert says that it may be
older.

**While results stay incomplete, alerts on their findings do not end by
themselves**: acknowledge such an alert when it is dealt with. Container
runtimes are told apart: one that never answers, such as a `crictl`
without a container service, does not hold back the findings of the
others. Only when a runtime stops answering do the findings seen until
then stay, until it answers again.

### How soon

An alert opens within about 10 seconds of the data reaching the server
(a minute for an offline host or for usage, and up to a minute more until the agent reports memory that ran out). How old the data is by then depends on
its [collection](host-inventory.md#scheduled-collection): logins and the
SSH audit are collected when an agent connects, on demand and every hour
(`inventory.access_interval_hours`), so an alert on them can be an hour
late, and a few minutes more on a large fleet. Autostart and containers
are collected with the environment, once a day
(`inventory.schedule_interval_hours`), so an alert on them can be a day
late. A full security scan runs only when someone starts it.

After a start, or when another replica takes over, `host_offline` waits 5
minutes for the agents to reconnect.

## In the web UI

- *Alerts* opens on the open alerts of the project; remove the filter to
  see past ones. A row opens to its details, with a link to the page of
  the host it is about. Operators acknowledge one alert, or several ticked
  ones.
- *Alerts → Rules* says what each rule watches, how often the data behind
  it is collected and when it last opened an alert. Admins
  [change the rules](#change-and-add-rules) there. Turning one off resolves
  its alerts, so it asks first.
- *Alerts → Channels* is where admins say where alerts can be
  [sent](#channels). A red note over the alerts tells everyone when
  messages to a channel do not arrive.
- *Overview* has open alerts at the top of *Needs attention*.

## Alerts

| State | Meaning |
|---|---|
| `open` | nobody has dealt with it |
| `acknowledged` | someone has seen it; who and when is stored |
| `resolved` | it ended by itself, or its rule was turned off, or the host was archived or deleted; the reason is stored |

- An offline host, usage and a finding resolve by themselves when the host is
  back, usage is below its limit, memory did not run out for a day, or a later result no longer has the finding. Acknowledged, they
  stay quiet until then, unless the finding gets more severe.
- A new key and a login cannot be undone, so their alerts stay open until
  someone acknowledges them, also when the key is removed: an intruder
  may remove it too.
- The same thing happening again raises the count of its alert. If it
  comes back within an hour of the end of its alert, that alert opens
  again. A host that flaps is one alert with a count.
- An alert never contains commands, environment values, the evidence of a
  finding, key comments, or the names typed in failed logins, which may
  be passwords.

Alerts are kept forever. `alerts.retention_days` (Admin → Settings,
default 0) deletes finished ones, that is resolved alerts and
acknowledged ones about a key or a login, after that many days, and with
them the record of the messages about them.

## Channels

An admin can have alerts sent to Slack, Feishu / Lark or a service of
their own. Add a channel under *Alerts → Channels*, send a test, then
choose it in the rules that should use it. **No rule sends anything until
a channel is chosen in it**, and alerts that opened before that are not
sent later, unless they open again. A project can have 20 channels.

![Channels of a project: Slack, a service that gets JSON, whose last message failed with HTTP 503, and a Feishu bot that is turned off](screenshots/alert-channels.png)

([On a phone](screenshots/alert-channels-phone.png))

**Messages name hosts, accounts, IP addresses and key fingerprints**, as
the alert does. They contain nothing the alert leaves out.

### What is sent

- An alert is sent when it opens, and again when it is over.
- **That an alert is over is sent once it has stayed so for 10 minutes.**
  If it opens again before that, nothing is sent, so a host that flaps does
  not flood a channel. If it opens again after that, it is sent as opened
  again. *Alerts* shows the state at once.
- A message that arrives late, after an outage of the receiver, says so
  when its alert is over by then.
- Acknowledging an alert sends nothing.
- A channel gets at most one message in 30 seconds, with everything that
  happened since the last one. It lists up to 50 alerts and always gives
  the total, for example "1200 new alerts". A chat message may list fewer,
  since chats limit the length; it then ends with how many more there are.
- A message that does not arrive because of the network, a timeout (10
  seconds) or a status of 408, 429 or 5xx is tried 8 times over about 12
  hours. Other answers, redirects among them, fail at once. An alert shows
  what became of its messages; there an admin can send a failed one again.
- If the server stops at the wrong moment, a message may arrive twice. A
  JSON message has an id to tell.
- Turning a channel off gives up what was not sent yet. Deleting it also
  deletes the record of what was sent to it.

### Kinds

| Kind | |
|---|---|
| Slack (`slack`) | `{"text": "..."}` for an incoming webhook. Discord takes it too, at its webhook URL with `/slack` at the end |
| Feishu / Lark (`feishu`) | A card for a custom bot, with the bot's secret as signing key if it verifies signatures. This is separate from the [server-wide bot](notifications.md) |
| JSON (`json`) | A POST with the JSON below |

```json
{
  "event": "alerts",
  "delivery_id": "0197...",
  "sent_at": "2026-12-22T05:12:09Z",
  "text": "1 new alert in Production",
  "project": { "id": "...", "name": "Production" },
  "url": "https://platypus.example.com/projects/production/alerts/list",
  "total": 1,
  "opened": 1,
  "resolved": 0,
  "alerts": [
    {
      "id": "...",
      "event": "opened",
      "rule": "Login after failed attempts",
      "kind": "login_after_failures",
      "severity": "critical",
      "title": "root logged in from 203.0.113.200 after 37 failed logins",
      "host": { "id": "...", "name": "web-fra-01" },
      "count": 1,
      "opened_at": "2026-12-22T05:12:01Z",
      "last_seen_at": "2026-12-22T05:12:01Z",
      "url": "https://platypus.example.com/projects/production/alerts/list?host_id=..."
    }
  ]
}
```

An alert may also have `detail`, and `resolved_at` and `resolved_reason`
when it is over. A test has `"event": "test"` and no alerts. `total` can be
larger than the list. The links use `--web-url`.

Every request has `X-Platypus-Timestamp` (Unix seconds), and
`X-Platypus-Delivery` with the `delivery_id`, which stays the same when a
message is tried again. With a signing key it also has
`X-Platypus-Signature`: `sha256=` and the hex HMAC-SHA256 of the timestamp,
a dot and the raw body. To check it in Python:

```python
expected = "sha256=" + hmac.new(key, timestamp.encode() + b"." + body, "sha256").hexdigest()
ok = hmac.compare_digest(expected, signature) and abs(time.time() - int(timestamp)) < 300
```

### Addresses

Project admins choose the URL, and the request leaves from the server's
network. So a URL must be `https://` and lead to a public address:
loopback, private, link-local (cloud metadata) and reserved addresses are
refused, when the channel is saved and again with every message.

For a receiver in your own network, the server's operator allows its
address with `--alert-channel-allow 10.0.5.20` (or a range,
`10.0.5.0/24`; `PLATYPUS_ALERT_CHANNEL_ALLOW`). `http://` works for these
addresses only. Everyone who may manage alerts in any project can then
have the server send requests there, so allow the receivers and not the
whole network.

The server connects directly: `HTTPS_PROXY` is not used, because behind a
proxy it could not check the address. **A server that reaches the internet
only through a proxy cannot send alerts.**

The settings of a channel, its URL and signing key, are stored encrypted.
Nobody can read them again, and they are in no log; only the host of the
URL is shown.

## Permissions

| Permission | Allows | Held by |
|---|---|---|
| `hosts:read` | read alerts and rules | viewer, operator, admin |
| `alerts:ack` | acknowledge alerts | operator, admin |
| `alerts:manage` | change rules and channels, send a test, send a failed message again | admin |

Everyone sees only the kinds whose source they may read: new SSH keys
need `inventory:read` and both login rules `inventory:history`. Other
alerts and rules are left out of lists and counts, and answer 404.
The count of failing channels and the names of the channels a rule or an
alert was sent to are shown to everyone who may read it. Acknowledging
alerts, changing rules and channels, tests and sending again are in the
activity log.

## API

Under `/api/v1/projects/{pid}`; lists are paged (`limit`, default 50, at
most 200, and `cursor`).

| Route | |
|---|---|
| `GET /alerts` | The last seen first. Filters: `state`, `severity`, `kind` (several, separated by commas), `host_id`, `rule_id`, `seen_from_ms`, `seen_before_ms` |
| `GET /alerts/{id}` | Also `deliveries`: what each channel was told, or will be, and whether it arrived. The last 50; `deliveries_total` counts all |
| `GET /alerts/summary` | Open alerts by severity, and `failing_channels` |
| `POST /alerts/acknowledge` | `{"ids": [...]}`, 1 to 200, all or none |
| `GET /alert_rules` | Also `collection_interval_sec`: how often logins and the SSH audit are collected, 0 for never on a schedule |
| `POST /alert_rules` | `kind`, and optionally `name`, `enabled`, `severity`, `params` (`failures`, `window_min`, `min_severity`, `offline_min`) `scope` (`tag`, `not_tag`) and `channel_ids`. What is left out is as in the built-in rule of the kind |
| `PATCH /alert_rules/{id}` | The same fields but `kind`. `params` and `scope` are replaced as a whole. Turning a rule off resolves its alerts |
| `DELETE /alert_rules/{id}` | Not for built-in rules. Resolves its alerts, which stay in the list |
| `POST /alert_rules/preview` | `kind`, `params` and `scope`: what the rule finds now |
| `GET /alert_channels` | With the names of the stored settings, not their values |
| `POST /alert_channels` | `kind`, `name`, `settings` (`url`, and for some kinds `signing_key`), and optionally `enabled` |
| `PATCH /alert_channels/{id}` | The same fields but `kind`. Settings that are left out stay; an empty one is removed |
| `DELETE /alert_channels/{id}` | Also deletes the record of its messages |
| `POST /alert_channels/{id}/test` | Sends a test and waits for the answer: `ok`, `error` |
| `POST /alert_deliveries/{id}/retry` | Sends a failed message again |

The `/notify` WebSocket sends `alerts_changed` with the `project_id` when
alerts or rules of a project change, at most once per round of
evaluation (10 seconds) and once per request that changes something.

Over [MCP](mcp.md#tools): `list_alerts`, `get_alert` and
`list_alert_rules`, read-only. Channels cannot be managed there.

How it works inside: [design](design/alerts.md).
