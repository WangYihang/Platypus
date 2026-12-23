# Alerts

Alert rules watch the data the server collects and open an alert when
something new and worth a look happens. They are under *Alerts* in the
web UI, whose tab counts the open ones, and there are a REST API and MCP
tools ([below](#api)). A row opens the details, with a link to
[what happened on the host around that time](host-timeline.md#on-the-host-page).

## Rules

Every project has twelve built-in rules:

| Rule | Opens an alert when | Severity | On |
|---|---|---|---|
| New SSH key (`ssh_key_added`) | an account accepts an SSH key it did not accept before | high | yes |
| Login after failed attempts (`login_after_failures`) | a login succeeds from an address that failed 10 times or more on that host in the 60 minutes before | critical | yes |
| New security finding (`finding_new`) | a security scan, the SSH audit or the collection of [autostart](inventory/software.md#autostart), [containers](inventory/software.md#containers), [credential files](inventory/access.md#credential-files), [network security](inventory/network.md#network-security), [updates and package trust](inventory/software.md#updates-and-package-trust) or [Git repositories](inventory/software.md#git-repositories) finds a critical or high problem that was not there before, or one becomes that severe | the finding's | yes |
| Many failed logins (`login_failures`) | 50 logins or more fail on a host within 10 minutes, over all addresses | medium | no |
| Host offline (`host_offline`) | an approved host has not been seen for 15 minutes | medium | no |
| High usage (`usage_high`) | a disk of a host is 90 % full or more for 15 minutes | medium | no |
| Host health (`host_health`) | the collection of [hardware](inventory/health.md#hardware) finds a [problem](inventory/health.md#problems) that is high or worse and was not there before, such as a failing disk, a RAID without a disk or failing memory | the problem's | yes |
| Failed service (`service_failed`) | a [service or timed job](inventory/health.md#services) of a Linux host fails, or restarts by itself 3 times or more within 15 minutes | high, or medium for one that keeps restarting | yes |
| Backup problem (`backup_problem`) | a [backup check](inventory/health.md#backups) finds that a backup is missing, too old, empty or much smaller than before | high, or medium for a smaller one | yes |
| Out of memory (`oom_kill`) | the kernel of a Linux host [ends a process](hosts.md#usage) for lack of memory | medium | yes |
| New on a host (`item_new`) | a collection finds an [autostart entry, container or port](inventory/changes.md#changes) that is new there | medium | no |
| Watched file changed (`file_changed`) | a [watched file](inventory/changes.md#file-integrity) of high severity or worse changes and no package delivers it like that | the file's | yes |

Four are off because hosts reachable from the internet see failed
logins all day, laptops and nightly shutdowns go offline every day, how
full a disk may be differs between hosts, and every deployment brings
something new.

`host_health`, `service_failed` and `backup_problem` open one alert for each thing: two RAIDs without a disk are two
alerts, and more than 10 new problems in one collection are one. An alert ends
when the thing is well again, or when somebody marks the problem as expected
under *Inventory → Problems*. What was broken when the rule was turned on, or
when the host was first collected, opens none; only a new backup check may alert at its first look. A host that cannot be read keeps
its alerts.

The titles of `item_new` carry names and paths as they are on the host. So a
secret in the name of a file or container reaches the channels of that rule.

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
Within 24 hours at most 50 services and programs of a host get one.
A kill opens no alert when the server hears of it more than 24 hours later, or
when it was before the host was added.

`item_new` can tell of new programs too, which every update brings. What a
host had when it was first collected is not new. More than 10 of a kind in one
collection are one alert. The alert names what is new; before and after are in
the host's [Changes](inventory/changes.md#changes). It does not end by itself:
acknowledge it.

`file_changed` opens one alert per file, and one for all when more than 10
changed in one scan. It ends when the change is accepted or undone. It names
the path, never what is in the file. A dangerous edit of `sudoers` or the SSH
configuration can open a second alert, of the audit that says why it is
dangerous.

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
its [collection](host-inventory.md#scheduled-collection): logins, the
SSH audit, watched files, network security and hardware are collected when an agent connects, on demand and every hour
(`inventory.access_interval_hours`), so an alert on them can be an hour
late, and a few minutes more on a large fleet. Autostart, containers,
credential files, updates and Git repositories are collected with the environment, once a day
(`inventory.schedule_interval_hours`), so an alert on them can be a day
late. Services are looked at every 5 minutes (`inventory.services_interval_minutes`).
A full security scan runs only when someone starts it.

After a start, or when another replica takes over, `host_offline` waits 5
minutes for the agents to reconnect.

### Collected sooner

After a login that follows failed attempts, what matters is what changed
since. So the server collects more from that host **by itself**: autostart,
containers and command history, within a minute or two and then every hour, in
place of once a day. This ends 24 hours after the last such login, or when
someone acknowledges the alert. The alert says what is collected and until when.

- It only reads, and nothing that is not read every day anyway. What it finds
  is under [Changes](inventory/changes.md#changes) and *Security*, and can open
  alerts of its own; those collect nothing sooner.
- It is on for every host the rule covers. What turns it off: the rule, and
  what turns scheduled collection off, such as the
  [policy](host-inventory.md#scheduled-collection) of a project, a host or a
  kind of data. The alert then does not name that kind.
- At most 100 hosts at a time, those with the newest logins, and between two
  collections there are at least 5 minutes, so after one that was just before the
  login the next can take that long. They do not take turns away from
  the other hosts.

Platypus does nothing else because of an alert, since an attacker can cause
one on purpose. For more, [use a webhook](alert-webhook.md).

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

An admin can have alerts sent to Slack, Feishu / Lark, Telegram, WeCom,
DingTalk or Discord, to phones, by email or to a service of their own.
Add a channel under *Alerts → Channels*, send a test, then choose it in
the rules that should use it. **No rule sends anything until a channel
is chosen in it**, and alerts that opened before that are not sent
later, unless they open again. A project can have 20 channels.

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

### Hosts online and offline

A channel can also be told when a host goes online or offline: turn on
*Tell when a host goes online or offline* in it. It is off for every
channel until then. No rule is needed, and it covers all approved hosts of
the project.

- Offline is told after a minute without contact, online within seconds.
  If a rule for offline hosts sends to the same channel, an outage is told
  twice: at once, and as an alert after the minutes of the rule.
- These join the channel's messages about alerts, with the same limits and
  attempts. A message lists up to 50 hosts and gives the total.
- **A host that flaps does not flood a channel.** What waits for the next
  message is replaced by the host's latest state, and after two messages
  about a host within 10 minutes the next one waits for 10 minutes.
- A message that arrives late says when the host's state is another one by
  then.
- A restart of the server repeats nothing. After it, hosts have 5 minutes
  to reconnect before they are told as offline.
- The details of a channel list its messages, where a failed one can be
  sent again.

This is apart from the [server-wide bot](notifications.md), which reports
the hosts of all projects. A channel with the same URL as that bot is
refused these events, since they would arrive twice. Another bot in the
same group cannot be recognised.

### Other events

Under *Tell also when* a channel can choose more events, each on its own.
All are off until then, and every kind of channel may have them.

| Event | When |
|---|---|
| `host.pending` | A new host waits for approval |
| `host.approved` | A host is approved, by a person or by its enrollment token |
| `bulk_task.ended` | A bulk task is done or was cancelled |
| `terminal.opened` | Someone opens a terminal on a connected host |
| `plugin.installed`, `plugin.upgraded` | A host confirms a plugin that someone sent to it |
| `enrollment_token.created` | Someone creates an enrollment token or an install command |
| `inspection.ended` | A run of an [inspection](inspections.md) is done or was given up. The inspection can leave out runs without new failures |

- They tell who did it, but never commands, output, tokens, IP addresses of
  people, or the reasons and descriptions people typed. A user name with an
  `@` is left out, since it may be an e-mail address; the user's id stays.
- Calls that were refused or failed are in the activity log only.
- Installing a plugin on many hosts at once is one bulk task, so it is told
  as `bulk_task.ended`. Plugins the server itself keeps on every host are
  not told.
- Personal access tokens belong to a user and not to a project, so no
  channel is told of them.
- A message has up to 50 of these events. **The next ones follow in the next
  message; none is left out.**
- If the server crashes, events of the last moment can be lost, together
  with their rows in the activity log.
- To add an event to a channel you also need `activity:read`; for
  `enrollment_token.created` it is `hosts:enroll`, and for
  `inspection.ended` `inventory:read`.

### Kinds

| Kind | |
|---|---|
| Slack (`slack`) | `{"text": "..."}` for an incoming webhook. Channels that send to Discord this way go on working |
| Feishu / Lark (`feishu`) | A card for a custom bot, with the bot's secret as signing key if it verifies signatures. This is separate from the [server-wide bot](notifications.md) |
| Telegram (`telegram`) | A message from your own bot, see [Telegram](#telegram) |
| WeCom (`wecom`) | A text from a group bot, by its webhook URL. WeCom takes 2 KB, so a long list is cut and the message says how many it leaves out |
| DingTalk (`dingtalk`) | A text from a group bot, by its webhook URL, see [DingTalk](#dingtalk) |
| Discord (`discord`) | A message from a webhook of a Discord channel. It mentions nobody |
| ntfy, Gotify, Bark (`ntfy`, `gotify`, `bark`) | A push to phones, see [Phone push](#phone-push) |
| Email (`email`) | A mail to up to 10 people, see [Email](#email) |
| JSON (`json`) | A POST with the JSON below |

```json
{
  "version": 1,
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

A message about hosts has `hosts_online`, `hosts_offline` and `hosts`, next
to alerts if there are any. Without alerts its `event` is `hosts`:

```json
"hosts_offline": 1,
"hosts": [
  {
    "event": "offline",
    "id": "...",
    "name": "web-fra-01",
    "since": "2026-12-22T05:11:02Z",
    "url": "https://platypus.example.com/projects/production/hosts/..."
  }
]
```

`since` is the last contact of a host that is offline. `changed_at` is there
when the host's state is another one by the time the message is sent.

[Other events](#other-events) are in `events`, next to alerts and hosts if
there are any. Without those the `event` of the message is `events`, so read
the lists rather than this field:

```json
"events": [
  {
    "id": "0197...",
    "event": "bulk_task.ended",
    "at": "2026-12-22T05:11:02Z",
    "url": "https://platypus.example.com/projects/production/activity/tasks/...",
    "actor": { "type": "user", "id": "...", "name": "alice" },
    "task": { "id": "...", "kind": "exec", "result": "partial", "hosts": { "succeeded": 3, "failed": 1 } }
  }
]
```

| Field | In |
|---|---|
| `actor` | All. `type` is `user` (also with an access token), `agent` or `system`; `name` can be absent |
| `host` (`id`, `name`) | `host.*`, `terminal.opened`, `plugin.*`. Absent if the host was deleted meanwhile |
| `conflict` | `host.pending`, `true` when the host looks like one that exists |
| `automatic` | `host.approved`, `true` when its token approved it |
| `task` | `bulk_task.ended`. `result` is `succeeded` (all hosts), `partial`, `failed` (none) or `cancelled`; `hosts` counts them by state |
| `plugin` (`id`, `version`, `from_version`) | `plugin.*` |
| `token` (`id`, `type`) | `enrollment_token.created`. `type` is `enrollment_token` or `install_command` |
| `inspection` (`id`, `run_id`, `name`, `result`, `hosts`, `hosts_failed`, `newly_failed`, `fixed`) | `inspection.ended`. `result` is `finished`, or `failed` when the run was given up before the last host. `newly_failed` and `fixed` count checks on hosts against the run before |

**Ignore fields and events you do not know: more can be added at any time.**
`version` is raised only when a field goes away or changes its meaning.

**A message can arrive twice**, for example when the answer to the first
attempt was lost. Remember the `delivery_id` (also in `X-Platypus-Delivery`)
of the messages you have handled, for a day at least, and skip one you know.
An event also keeps its own `id` in every attempt and for every channel.

Every request has `X-Platypus-Timestamp` (Unix seconds), and
`X-Platypus-Delivery` with the `delivery_id`, which stays the same when a
message is tried again. With a signing key it also has
`X-Platypus-Signature`: `sha256=` and the hex HMAC-SHA256 of the timestamp,
a dot and the raw body. To check it in Python:

```python
expected = "sha256=" + hmac.new(key, timestamp.encode() + b"." + body, "sha256").hexdigest()
ok = hmac.compare_digest(expected, signature) and abs(time.time() - int(timestamp)) < 300
```

[Act on alerts with a webhook](alert-webhook.md) has a complete program that
receives these messages and calls the API.

### Telegram

1. Send `/newbot` to @BotFather in Telegram. It answers with the token of
   the new bot.
2. Add the bot to the group, or to the channel as an administrator. To get
   the messages yourself, send `/start` to the bot.
3. For a public group or channel, the chat id is its `@name`. Otherwise
   send a message that starts with `/` to the group and open
   `https://api.telegram.org/bot<token>/getUpdates`: the chat id is the
   number at `chat`, `id`, negative for a group.
4. For a group with topics, the topic id is the number before the last one
   in the link to a message of the topic.

The token is stored encrypted. It is a part of the address Telegram uses,
and is in no log, error or answer of Platypus. Whoever has it controls the
bot, so use a bot for this only.

Names from hosts are shown as they are, in a block in which Telegram makes
no links or mentions. When Telegram asks for a pause, nothing is sent to
the channel before it is over. The same holds for other receivers that
answer 429 or 503 with `Retry-After`, up to a day.

Where Telegram is blocked, the operator can set a
[proxy](#through-a-proxy), or a self-hosted Bot API server with
`--telegram-api-url http://telegram-bot-api:8081`. That server is reached
directly, may be internal, and gets the bot tokens of all projects.

### DingTalk

A custom bot of a DingTalk group asks for a security setting. Choose
signing ("加签") and enter its secret, which starts with `SEC`, as the
signing key. The others work too:

- Keyword ("自定义关键词"): enter `Platypus`, with which each message
  starts. Without it DingTalk refuses the messages.
- IP address ("IP地址"): enter the public address of the server, or that
  of the [proxy](#through-a-proxy).

DingTalk and WeCom take 20 messages a minute from a bot. A channel sends
at most two, so up to ten channels can share a bot. Beyond the limit
DingTalk takes nothing for ten minutes; the channel waits and sends the
alerts afterwards. An error shows the code of the service.

### Phone push

All three can be self-hosted. A server at an internal address has to be
allowed by the operator, see [Addresses](#addresses). A tap on the push opens
the alerts.

| Kind | Settings |
|---|---|
| ntfy | The server without the topic (`https://ntfy.sh`), the topic, and an access token if the server asks for one |
| Gotify | The server, and the token of an application (not of a client) |
| Bark | The server (`https://api.day.app`), and the device key from the app |

**A topic of a public ntfy server can be read by anyone who knows its name**,
and the messages name hosts, accounts and IP addresses. Use a long random
name, or better a server of your own that asks for a token. The name is
stored encrypted and not shown again.

The worst new alert in a message decides how urgent the push is:

| Severity | ntfy | Gotify | Bark |
|---|---|---|---|
| Critical | 5 | 10 | `critical`: rings also when the phone is silent |
| High | 4 | 8 | `timeSensitive`: shows also in a focus mode |
| Medium, and a host that went offline | 3 | 5 | `active` |
| Low, alerts that are over, and a host that came online | 2 | 2 | `passive`: only listed |

### Email

The operator sets the mail server; without one the kind is not available.
Admins of a project enter the recipients only.

| Setting | Meaning |
|---|---|
| `--smtp-address` | Host and port, such as `mail.example.com:587` |
| `--smtp-tls` | `starttls` (default), `implicit` for TLS from the start (usually port 465), or `none` |
| `--smtp-username`, `--smtp-password` or `--smtp-password-file` | The account, if the server asks for one |
| `--smtp-from` | The sender, such as `Platypus <alerts@example.com>` |
| `--smtp-hourly-limit` | Mails a project may send in an hour, 200 by default |

The certificate of the mail server is always checked, and a server without
STARTTLS gets no mail with `starttls`. `none` is for a relay in the same
network: the mails can be read on the way, so it is refused together with an
account, and the server log warns at the start. The mail server is reached
directly, also with `--alert-channel-proxy` set.

- **Delay.** A channel sends a mail at most every 5 minutes, so an alert can
  come up to 5 minutes after the one before. What happens in between comes
  in one mail.
- **Hourly limit.** Each recipient counts as one mail, tests count too, and
  an hour is one of the clock. At the limit the channel shows since when and
  until when it waits. No alert is lost: they come in the next mail, which
  says that it is late.
- **Recipients** see each other and are not asked to confirm. The end of each
  mail names the channel and project it comes from, and the activity log
  names the addresses that were added and removed. If the server refuses
  some, the others get the mail and the channel shows who did not.
- **Threads.** A mail that says that alerts are over refers to the mails that
  told of them, so mail programs show them together. Gmail may show them
  apart, because their subjects differ.

### Addresses

Project admins choose the URL, and the request leaves from the server's
network. So a URL must be `https://` and lead to a public address:
loopback, private, link-local (cloud metadata) and reserved addresses are
refused, when the channel is saved and again with every message.

For a receiver in your own network, the server's operator allows its
address with `--allow-internal-address 10.0.5.20` (or a range,
`10.0.5.0/24`; `PLATYPUS_ALLOW_INTERNAL_ADDRESS`). `http://` works for these
addresses only. Everyone who may manage alerts in any project can then
have the server send requests there, so allow the receivers and not the
whole network.

### Through a proxy

The server connects directly, and `HTTPS_PROXY` is not used: behind a proxy
it does not see the address it connects to. If the server reaches the
internet only through a proxy, its operator sets one for the channels:

```bash
# for all channels
PLATYPUS_ALERT_CHANNEL_PROXY=socks5://10.0.0.5:1080
# for one kind; several are separated by commas
PLATYPUS_ALERT_CHANNEL_PROXY=slack=http://user:password@proxy.example.com:3128
```

`http://`, `https://` and `socks5://` work. The value can be read from a
file with `--alert-channel-proxy-file`. For channels with a proxy:

| The receiver | |
|---|---|
| A host of the channel's service: `hooks.slack.com`, `hooks.slack-gov.com`, `open.feishu.cn`, `open.larksuite.com` (Feishu / Lark), `api.telegram.org`, `qyapi.weixin.qq.com` (WeCom), `oapi.dingtalk.com`, `discord.com`, `ntfy.sh`, `api.day.app` (Bark) | Through the proxy |
| A host name in `--allow-internal-address`, such as `chat.example.com`. It must be exact, without wildcards | Through the proxy |
| An address in `--allow-internal-address`, or a name that leads only there | Directly |
| Anything else, so also a JSON receiver on the internet that the operator did not name | Refused |

- Through the proxy only `https://` is used, and the certificate has to be
  valid for the name. So a project admin cannot reach internal addresses
  with it.
- **A proxy that opens TLS with a certificate authority the server trusts
  sees the messages and the secrets in the URLs.**
- When the proxy fails, the message is tried again later. It is never sent
  directly instead.
- Without a proxy, a host name in `--allow-internal-address` does nothing, and
  the log says so at the start: allow the address.

The settings of a channel, such as its URL and signing key, are stored
encrypted. Nobody can read them again, and they are in no log; only the
host of the URL, the chat id or the recipients of mails are shown.

## Permissions

| Permission | Allows | Held by |
|---|---|---|
| `hosts:read` | read alerts and rules | viewer, operator, admin |
| `alerts:ack` | acknowledge alerts | operator, admin |
| `alerts:manage` | change rules and channels, send a test, send a failed message again | admin |

Everyone sees only the kinds whose source they may read: `ssh_key_added`,
`host_health`, `service_failed`, `backup_problem`, `item_new` and `file_changed` need `inventory:read`, and
both login rules `inventory:history`. Other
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
| `POST /alert_rules` | `kind`, and optionally `name`, `enabled`, `severity`, `params` (`failures`, `window_min`, `min_severity`, `offline_min`, `metric`, `limit_percent`, `high_min`, `items`), `scope` (`tag`, `not_tag`) and `channel_ids`. What is left out is as in the built-in rule of the kind |
| `PATCH /alert_rules/{id}` | The same fields but `kind`. `params` and `scope` are replaced as a whole. Turning a rule off resolves its alerts |
| `DELETE /alert_rules/{id}` | Not for built-in rules. Resolves its alerts, which stay in the list |
| `POST /alert_rules/preview` | `kind`, `params` and `scope`: what the rule finds now |
| `GET /alert_channels` | With the names of the stored settings, not their values. `server_bot` says whether there is a server-wide bot, `unavailable` which kinds the server cannot send to and why |
| `POST /alert_channels` | `kind`, `name`, `settings` (`url`, and for some kinds `signing_key`; for Telegram `bot_token`, `chat_id` and optionally `topic_id`; for ntfy `topic` and optionally `token`; for Gotify `token`; for Bark `device_key`; for email `recipients`), and optionally `enabled`, `host_events` and `events` (a list of [these](#other-events)) |
| `PATCH /alert_channels/{id}` | The same fields but `kind`. Settings that are left out stay; an empty one is removed |
| `DELETE /alert_channels/{id}` | Also deletes the record of its messages |
| `GET /alert_channels/{id}/deliveries` | The messages, the latest first, with how many alerts, hosts and other events each told of and whether it arrived |
| `POST /alert_channels/{id}/test` | Sends a test and waits for the answer: `ok`, `error` |
| `POST /alert_deliveries/{id}/retry` | Sends a failed message again |

The `/notify` WebSocket sends `alerts_changed` with the `project_id` when
alerts or rules of a project change, at most once per round of
evaluation (10 seconds) and once per request that changes something.

Over [MCP](mcp.md#tools): `list_alerts`, `get_alert` and
`list_alert_rules`, read-only. Channels cannot be managed there.

How it works inside: [design](design/alerts.md).
