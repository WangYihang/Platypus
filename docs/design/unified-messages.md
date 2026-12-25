# One way out for messages (#673)

**Status: accepted for v2.3.0.** [Section 1](#1-a-channel-for-the-whole-server),
[2](#2-a-message-that-says-enough-about-a-host) and [3](#3-a-template-of-ones-own) are built, [section 4](#4-the-old-bot-goes) follows. Before, a bot for the whole server (`--feishu-webhook`) and the channels of projects tell of the
same hosts, with separate code. The bot has three things that channels lack: it covers all projects, its card says a lot about a host, and
its text can be changed. Channels get these three, then the bot goes.

| Picture | 1440 | 390 |
|---|---|---|
| Channels for the whole server, under *Admin* | ![](unified-messages/1-server-1440.webp) | ![](unified-messages/1-server-390.webp) |
| Adding one: a severity in place of rules | ![](unified-messages/1-dialog-1440.webp) | ![](unified-messages/1-dialog-390.webp) |
| A mail about two projects | ![](unified-messages/1-mail-1440.webp) | ![](unified-messages/1-mail-390.webp) |
| Feishu: offline, back online, and two hosts in one message | ![](unified-messages/2-feishu-1440.webp) | ![](unified-messages/2-feishu-390.webp) |
| A mail | ![](unified-messages/2-mail-1440.webp) | ![](unified-messages/2-mail-390.webp) |
| Telegram, phones, a line for many hosts, WeCom | ![](unified-messages/2-others-1440.webp) | ![](unified-messages/2-others-390.webp) |
| Slack, Discord, DingTalk | ![](unified-messages/2-more-1440.webp) | ![](unified-messages/2-more-390.webp) |
| The switches in the dialog of a channel | ![](unified-messages/2-dialog-1440.webp) | ![](unified-messages/2-dialog-390.webp) |
| A template of one's own | ![](unified-messages/3-template-1440.webp) | ![](unified-messages/3-template-390.webp) |
| What a project sees of them | ![](unified-messages/4-project-1440.webp) | ![](unified-messages/4-project-390.webp) |

The messages are what the server sends, with every switch on. The mail is itself; the others are drawn from their content, as a service shows it
in its own way.

## 1. A channel for the whole server

- **Who:** somebody with `admin:settings` adds it once, on a page of its own. It is for all projects, also those made later. Up to 20.
- **The same as in a project:** kinds, events, language, test, retries, list of messages, 30 seconds between two messages (mail: 5 minutes).
- **Alerts:** rules belong to projects, so it cannot be chosen in them. It has a least severity instead: none, critical, high, medium, all.
- **Mutes** of a project hold for it too. A channel of the server has no mutes of its own.
- **One message can be about several projects**, with a line for each. One message per project would take 20 minutes for an outage of 40 projects.
  Its button opens the host, the page of the one project, or the list of projects.
- **What a project sees:** whoever manages its alerts sees the name, kind and events of these channels, not where they send to, and cannot
  change them. So nobody is surprised that messages leave the project.
- **The same address in a project's channel:** both send. Saving the second one shows a warning with the name of the first, and allows it, as with several events and severities the two can differ on purpose. The old bot is still refused, until it goes.
- **What it may tell** is what whoever saves it may read in all projects, which are the global admins.
- **Access by tag (#612):** a channel always tells of all hosts. So a member who is limited to some hosts can neither manage channels nor see
  this list.
- **Stored** in `alert_channels` with an empty project, so sending, retries and lists stay one piece of code. The table has to be rebuilt in SQLite.
- Not in the first version: the weekly summary over all projects, leaving out single projects.

## 2. A message that says enough about a host

One model, made once: title, state, **what is bad**, groups of facts, links. Each service shows what it can. The first lines must do for somebody
who reads no further. A group without facts is not there, and nothing says "unknown" or "0".

| Group | Offline: why, how bad, whom does it hit | Online: back after how long, what changed | From |
|---|---|---|---|
| Top | project, last contact and how long ago | how long it was offline, from when to when; whether it restarted | `hosts`, `host_presence` |
| Bad | a file system, memory or swap at 90% and more; processes ended for lack of memory in the last hour; failed services; open alerts by severity, and who has taken them | the same, as far as it is newer than the return | `host_metrics_minutes`, `host_oom_kills`, `host_problems`, `alerts` |
| Changes | | kernel, system, agent, addresses, memory, CPUs | **new**, see below |
| Done before | in the last 30 minutes through Platypus: tasks, upgrades, stopping the agent, terminals and desktops; 3 at most | the same, before it went | `activities`, `host_work` |
| Usage | the last minute it sent: CPU with load, memory, swap, the fullest file system by name | now, with latency | `host_metrics_minutes`, `hosts` |
| Hit | tags, containers running with the time they were read | | `host_tags`, `host_container_items` |
| Host | system, kernel, hardware or cloud, time running, agent, addresses with place, note | system, hardware, tags; security updates waiting | `hosts`, `host_notes`, `host_audits` |

- **Better than the old card**, which has the usage of the last *connect*, seven hours old in the picture, and only the sum of all disks: 59% in
  green, while `/var` is full. The server has the values of every minute, but the bot does not read them.
- **It names facts, not a cause.** A full disk or a restart stand above, "offline because of" is never said: the server does not know.
- **A restart is seen only at the return**, by the time of the boot. That somebody asked for it is known only if a script or an upgrade in Platypus
  did it, not from a command typed in a terminal.
- **Changes need one new column:** connecting overwrites the values of the host, so those of before are kept with `host_presence` when it
  is told offline. One migration.
- **Not in it:** the region of a cloud, which no agent reads (vendor and model are there, such as *Amazon EC2 c5.xlarge*); people signed in, as logins
  are read once an hour and would be wrong at that moment; user of the agent, build, BIOS, MAC. All of it is one tap away.
- **Old values** say their time. Usage older than 15 minutes before the last contact, and lists older than 2 days, are left out.
- **One or two hosts** have all this. From three on, or together with alerts, there are lines as today: `12 hosts offline: a, b, c and 9 more`,
  with what is bad behind the name.

### What a group chat learns

Everybody in the chat reads it, also people without an account, and the service keeps it. So the default is what helps and names nobody:

| Always | Only with its own switch, off at first |
|---|---|
| name, project, times, usage, file systems, failed services, number and severity of alerts, tags, system, hardware, containers as a number | **Addresses:** IP addresses and their place, also in changes |
| "somebody works on it", "a terminal was opened" | **People:** the names in these sentences, and names of scripts |
| | **Note** of the host, 200 characters |

- Never: commands, names of files, text of alerts from logs, usernames on the host.
- To switch one on, a person needs the right to read it: `activity:read` for people, `hosts:read` for the others. Services and containers need `inventory:read` of whoever saves the channel. The dialog says the sentence above.
- Values come from hosts, so they are escaped for each service as today, and mention nobody.

### Times

Each channel has a time zone. A new one has that of the server, which becomes a setting (at first none, as many servers run in containers: then the web UI suggests that of the browser, and the API takes UTC). The
weekly summary uses the same one instead of its own. The zone stands once, behind the first time: `13:02 (UTC+8)`. The date is there only when it is
not today.

### What fits

| Service | Form | Usage | Limit |
|---|---|---|---|
| Feishu / Lark | card, all groups, two buttons | bars, red when bad | 20 KB. The bars and colours work today; **labels in a column and grey titles** must be tried with a real bot, else `label: value` |
| Mail | the look of the weekly summary, all groups | bars | none. Plain text has the same lines |
| Telegram | all groups, two buttons | bars in fixed width, without colour | 4,096 characters. A button with a private address may be refused, then a link |
| Slack | a section for each group | bars without colour | 10 fields a section, `text` stays as the short form |
| Discord | embed with coloured edge, a field for each group | bars without colour | 25 fields, 6,000 characters |
| DingTalk | markdown, all groups, link | bars without colour | the page on cards could not be read: **not checked** |
| WeCom | template card: top, then **6 rows**: 3 bad ones, usage, tags, system | in one row, as text | 26 characters a value |
| ntfy, Gotify, Bark | short form: title, what is bad, project and time | only what is bad | 3 lines, a tap opens the host |
| JSON | `details` gets all groups, with the same switches | numbers | nothing of today goes away |

If a message is too long, groups go from the bottom: host, hit, usage. Top and bad always stay.

## 3. A template of one's own

- **For** the message about one host that went online or offline, in each channel but JSON. Alerts come later, if somebody asks: they have over 15 kinds with
  other facts each.
- **Title and text**, 200 and 4,000 characters, as plain text. Project and link are always added. The old bot also took bold and colours of Feishu;
  that goes away, as one template must do for each service.
- **Language:** a template has one, the author's. Values such as "3 days" are in the language of the channel.
- **Three or more hosts** get the built-in message, one or two that of the template, each with its own title. With a template the old bot sends one for each host, 40 in an outage of 40 hosts.
- **Fields** keep their old names, so old templates can be pasted: 19 of the 66, such as `.Host`, `.Project`, `.Online`, `.SystemText`, `.DiskSummary`,
  `.AgentText`, `.LastSeenText`, `.URL`, and 6 on addresses. Raw numbers, coloured bars and doubles go away.
  New are `.Bad`, `.Changes`, `.Before`, `.Note` and `.OfflineFor`, each in one text.
- **Safe:** only text, fields and `if`/`else` with `and`, `or`, `not`, `eq`, `ne` are allowed, which is checked on the parsed template and run by code of ours, not by `text/template`. No loops, no functions, so
  a project's admin cannot make the server work or allocate without end.
- **Links** are made of addresses that the author wrote. A value of a host is never one; behind the path of an address of the author it is a part of it, escaped.
- **Not more than the channel may show:** the fields on addresses do not exist while addresses are off, and the note likewise. Names of people are left out of `.Before` and `.Bad`. Saving says so with the name of the field, also
  when addresses are switched off later.
- **Preview** is made by the server from an example, or from a host that the reader may see, online or offline, with the error and its line. *Back to the built-in one* fills in the
  built-in text; without the tick nothing is stored, and later versions can improve the message.

## 4. The old bot goes

Chosen: the warning.

| | A warning at the start | One import into a channel for the server |
|---|---|---|
| Work for the operator | adds a channel once, pastes the address and the template | none |
| Until then | no messages; the log and the page *Channels* of *Admin* say so | nothing is missed |
| Code | about 30 lines | about 120 lines with tests, and six settings that stay for one more release |
| Risk | the warning is not read | a channel that was deleted comes back, or templates with old fields fail |

An unknown key in the config file stops the server today, so the six old names
have to stay known: they are ignored, named in the log without their value, and point to the page. `--web-url` stays, channels use it.

## 5. Size and order

Lines with tests and texts, estimated from the code that is there. Each part can be released alone.

| Order | Part | New lines | Removed | Why there |
|---|---|---|---|---|
| 1a | Message about a host (2.): model, switches, time zone, Feishu, mail, Telegram, phones | 1,300 | 80 | every project gains at once, and 1. and 3. build on it. One migration |
| 1b | The same in Slack, Discord, WeCom, DingTalk, JSON | 400 | 50 | until then they have the lines of today |
| 2 | Channel for the server (1.) | 1,100 | 50 | the largest: storage, API, engine, page. One migration |
| 3 | Templates (3.) | 800 | 0 | two columns, a call for the preview |
| 4 | The bot goes (4.) | 60 | 2,000 | only when 1 to 3 are there |

## 6. Decisions

By the owner, or by the coordinator for the owner:

- The structure stands; the message gets richer data, and its times are not in UTC.
- A channel for the server begins with hosts going online and offline only, without alerts. The picture shows "high and above" chosen.
- Templates only for hosts online and offline in v2.3.0.
- A warning for the old bot, no import.
- The message as in section 2. Addresses, names of people and the note have a switch each, **off** at first.
