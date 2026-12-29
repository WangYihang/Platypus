# Alerts

An alert tells you that something new happened that is worth a look: a new SSH key, a login after
many failed ones, a failing disk. You find them under *Alerts*, and they can be
[sent to you](#channels). *Alerts* shows the open ones; remove the filter to see the others. Open one for its details and
[what else happened on the host at that time](host-timeline.md#on-the-host-page).

## Rules

A rule says what opens an alert. Every project has these seventeen, under *Alerts → Rules*:

| Rule | Opens an alert when | Severity | On |
|---|---|---|---|
| New SSH key (`ssh_key_added`) | an account accepts an SSH key it did not accept before | high | yes |
| Login after failed attempts (`login_after_failures`) | a login succeeds from an address that failed 10 times or more on that host in the 60 minutes before | critical | yes |
| New security finding (`finding_new`) | a security scan, the SSH audit or the collection of [autostart](inventory/software.md#autostart), [containers](inventory/software.md#containers), [credential files](inventory/access.md#credential-files), [network security](inventory/network.md#network-security), [updates and package trust](inventory/software.md#updates-and-package-trust) or [Git repositories](inventory/software.md#git-repositories) finds a critical or high problem that was not there before, or one becomes that severe | the finding's | yes |
| Many failed logins (`login_failures`) | 50 logins or more fail on a host within 10 minutes, over all addresses | medium | no |
| Host offline (`host_offline`) | an approved host has not been seen for 15 minutes | medium | no |
| Host connected through another (`host_indirect`) | a host has not reached the server directly for 10 minutes, but [through another host](hosts-behind-hosts.md) | low | no |
| High usage (`usage_high`) | a disk of a host is 90 % full or more for 15 minutes | medium | yes, in projects made with v2.8.0 or later |
| Disk filling up (`disk_filling`) | at the rate of the last 17 days, a disk of a host will be [full within 7 days](hosts.md#when-a-disk-will-be-full) | medium | yes |
| Host health (`host_health`) | the collection of [hardware](inventory/health.md#hardware) finds a [problem](inventory/health.md#problems) that is high or worse and was not there before, such as a failing disk, a RAID without a disk or failing memory | the problem's | yes |
| Failed service (`service_failed`) | a [service or timed job](inventory/health.md#services) of a Linux host fails, or restarts by itself 3 times or more within 15 minutes | high, or medium for one that keeps restarting | yes |
| Backup problem (`backup_problem`) | a [backup check](inventory/health.md#backups) finds that a backup is missing, too old, empty or much smaller than before | high, or medium for a smaller one | yes |
| New vulnerability (`vulnerability_new`) | an installed package has a new [known vulnerability](inventory/software.md#known-vulnerabilities) that is high or worse and has a repair, or the repair is new. Needs the comparison, which is off by default | the vulnerability's | yes |
| Out of memory (`oom_kill`) | the kernel of a Linux host [ends a process](hosts.md#usage) for lack of memory | medium | yes |
| New on a host (`item_new`) | a collection finds an [autostart entry, container or port](inventory/changes.md#changes) that is new there | medium | no |
| Watched file changed (`file_changed`) | a [watched file](inventory/changes.md#file-integrity) of high severity or worse changes and no package delivers it like that | the file's | yes |
| Different machine (`machine_changed`) | a host reports [other hardware](agent-link.md#how-a-machine-is-recognised) than before | medium | no |
| Scheduled script failed (`script_failed`) | a [scheduled run of a script](scripts.md#schedule) fails on a host, or a script fails on a [new host](scripts.md#new-hosts), or it stops running by itself because who saved it last may no longer run commands | medium | yes |

Five are off: three because on many hosts they would alert every day, *Different machine* because VMs that are
moved or restored can change their hardware on purpose, and *Host connected through another* as that is how it is meant to work.

**Host offline** (`host_offline`) opens one alert for a host that other hosts are connected through and that
they went offline with. It says how many. If it comes back and they do not, each gets its own.

**High usage** (`usage_high`) can also watch the memory, the CPU, or how much of the time programs
waited for memory. Add a rule for each. The last one tells best whether a host has too little memory;
10 % for 5 minutes is a good start. An alert opens, one for each disk, when every record of that time is at the limit, and
ends when usage is more than 2 points below it. It opens none when more than one record in five is missing.
It is on in new projects. Projects from before v2.8.0 keep what they have: there it is off unless you switched it on.

**Disk filling up** (`disk_filling`) looks once a day, after midnight UTC, and opens one alert for each disk, with the date on
which it will be full. The days ahead can be set from 1 to 14. It says nothing about a disk that does not grow steadily, such as one that a log fills within hours,
so keep *High usage* on as well. A disk with an open alert of *High usage* gets none here. The alert ends within an hour or two after the disk was cleaned up or enlarged, or when it no
longer grows. It stays while the host sends no data.

**Out of memory** (`oom_kill`) opens one alert for each service of a host, or for each program in containers. It
ends after 24 hours without another. If the agent may not read the log of the kernel, there is
one for the whole host.

**New on a host** (`item_new`) can also tell of new programs, but every update brings some. The alert
has the names as they are on the host, so **a secret in the name of a file or container is sent to the channels**. It
does not end by itself.

**Watched file changed** (`file_changed`) ends when the change is accepted or undone. It names the file, not
its content.

**Different machine** (`machine_changed`) names the host, not its hardware ID or serial number. It does not end by itself.

**Host health, failed services and backups** open one alert for each thing. It ends when the thing is well again, or when
somebody marks the problem as expected under *Inventory → Problems*.

**New vulnerability** (`vulnerability_new`) opens one alert for each package of a host. It ends when the package is
updated, or its vulnerabilities are marked as expected.

**Scheduled script failed** (`script_failed`) opens one alert for each script, not for each host, and names up to 10 of the
hosts. It ends with the next scheduled run without failures. Failures on new hosts are an alert of their own, which ends once the script has succeeded there. The rule is for all scripts, so it has no hosts to
choose. Reading it takes `hosts:exec`.

When one collection finds more than 10 new problems, new things of a kind or changed files, they are one alert.

### Change and add rules

Admins can change each rule, switch it off, and add up to 50 of the same kinds. The built-in ones
cannot be deleted.

- **Hosts:** a rule is for all hosts, or for those with a tag, or without one. To keep one host quiet,
  tag it `alerts=off` and leave out that tag in the rules. For a while, [mute it](#mutes).
- **Preview** shows what a rule would find in the data of the server. For logins and memory that is the
  last 7 days.
- **When you switch a rule off, its alerts end.** Any other change leaves open alerts as they are.

### What does not open an alert

- **What a host had when it was added.** Its keys and findings are on its page and under *Security*. The
  same goes for what was there before you switched a rule on, except for a disk that is still full.
- **What a new check finds the first time**, after an upgrade of the server or a plugin. Otherwise all hosts
  would alert at once. **So look at *Security* after an upgrade.**
- **More of a problem that the host has already**, such as a second privileged container, unless it
  gets more severe.
- **Logins that are older than 30 days** when they are collected.

If something could not be read, it is not taken as gone or as new. **While results stay incomplete, alerts
on findings do not end by themselves**: acknowledge them.

### How soon

An alert opens within about 10 seconds of the data reaching the server; for offline hosts and usage it is a
minute, for memory up to two, for hosts that go offline together up to three. How old the data is depends on how often it is
[collected](host-inventory.md#scheduled-collection):

| Data | Collected |
|---|---|
| Services | every 5 minutes (`inventory.services_interval_minutes`) |
| Logins, SSH keys, watched files, network security, hardware | every hour (`inventory.access_interval_hours`), and when an agent connects after a longer time |
| Autostart, containers, credential files, updates, Git repositories | once a day (`inventory.schedule_interval_hours`) |
| Security scan | only when you start one |

After a restart of the server, hosts have 5 minutes to come back before they count as offline.

### Collected sooner

After a login that follows failed attempts, the server collects autostart, containers and
command history of that host **by itself**, within a minute or two and then every hour. It stops after 24 hours, or
when somebody acknowledges the alert.

It only reads what it reads every day anyway, on at most 100 hosts at a time. Switch off the
rule or [scheduled collection](host-inventory.md#scheduled-collection) if you do not want it.

Platypus does nothing else because of an alert, since an attacker can cause one on purpose. For
more, [use a webhook](alert-webhook.md).

## States

| State | Meaning |
|---|---|
| `open` | Nobody has acknowledged it. [Somebody may work on it](#who-works-on-an-alert) |
| `acknowledged` | Somebody has seen it. It stays quiet unless the finding gets more severe |
| `resolved` | It is over, or its rule was switched off, or the host was archived or deleted |

- Offline hosts, usage and findings end by themselves. **New keys and logins do not**: acknowledge them, also
  when the key is gone, because an intruder may have removed it.
- If the same happens again within an hour of the end, the alert opens again. So a host that comes and goes is
  one alert with a count.
- An alert never has commands, environment values, comments of keys, or the names typed in failed
  logins, which may be passwords.

Alerts are kept for ever. To delete finished ones after some days, set `alerts.retention_days` under
*Admin → Server settings*.

## Who works on an alert

When five people get the same message, one chooses *Take*. The list then shows their name in place of the state,
so the others need not look.

- **Taking is not acknowledging.** *Take* says "I am working on it" and the alert stays open. *Acknowledge* says "seen,
  nothing more to do".
- Only an open alert that nobody has can be taken. In the details of one that somebody else has, *Take over* makes it
  yours. *Give back* is only for whoever has it. There is no time limit.
- The name stays when the alert is over, and counts again if it comes back within an hour. An alert that was
  acknowledged and then got more severe has nobody.

**Comments** are in the details: write what the cause was and what you did. The next time the same happens on the
same host, they are shown there as *Comments from last time*. Everyone who may see the alert can read them, so enter no
passwords. A comment is plain text of up to 2,000 characters, and an alert has up to 100. It cannot be
changed; you can delete your own, and an admin every one.

On the command line: `platypus-cli alert take`, with `--take-over` or `--release`.

## Mutes

Before maintenance, mute the alerts of a host for two hours: **nobody is woken, and it ends by itself.** Alerts are
recorded as always and are in the list at once, only messages are held back.

Choose *Mute…* on an alert or a rule, *Mute alerts…* in the menu of a host, or *Alerts → Mutes*:

- **Hosts:** one, those with a tag, or all of the project. A host that gets the tag later is muted too.
- **Rule:** one, or all. **Login after failed attempts is sent all the same**, unless you choose that rule:
  maintenance does not cause it, and an intruder may.
- **Time:** from now or a later time, at most 30 days ahead and 30 days long.

![The mutes of a project: two that are running, one that is planned and one that somebody ended early](screenshots/alert-mutes.webp)

When the mute ends:

| What happened meanwhile | Message |
|---|---|
| An alert opened and is still open | one, with all others |
| It opened and is over or was acknowledged | none |
| An alert that you were told of before is over | "is over" |
| A host went offline and is back | none |

- To stop a rule for good, switch it off instead. That also ends its alerts.
- You can end a mute early or move its end. When several are for an alert, it is quiet until the last one ends.
- Only a mute of all rules holds back [hosts going online and offline](#hosts-online-and-offline). Tests and [other events](#other-events) are always sent.
- Mutes stay in the list for 90 days after their end. A project can have 100 that are not over.

## Channels

1. Add a channel under *Alerts → Channels* and send a test. You need to be an admin of the project. The test
   names the channel and says who sent it and what the channel receives, or that it receives nothing yet.
2. Choose it in the rules that should use it. **No rule sends anything before that**, and older
   alerts are not sent later.

![Channels of a project: Slack, a service that gets JSON, whose last message failed with HTTP 503, and a Feishu bot that is turned off](screenshots/alert-channels.webp)

![The channels on a phone](screenshots/alert-channels-phone.webp)

A project can have 20 channels. **Messages name hosts, accounts, IP addresses and
key fingerprints.** When messages do not arrive, a red note over the alerts tells everybody.

To change where a channel sends to, or a key of it, you need the rights for all that it tells and for its messages that did
not arrive, whoever chose that. Without them you can still change its name, language and time zone, or turn it off.

Each channel has a language, English or Chinese, for all its messages, mails and tests too. A new one starts with the language you use
the web UI in; one made through the API without a `language` is in English. Names and text of programs on the host
stay as they are. Webhook (JSON) is for programs and always in English.

It also has a time zone, for the times in its messages and for the [weekly summary](#weekly-summary). A new one starts with
that of the server, which an administrator sets as *Time zone of new channels* in the settings, or with that of your browser if there is none (through the API: UTC). The
JSON of a webhook always has UTC.

### What is sent

- One message when an alert opens, and one when it has been over for 10 minutes.
- One when somebody [takes it](#who-works-on-an-alert), after about 30 seconds and without a sound where the channel can
  do that, and one when they give it back, as urgent as the alert. Only channels that were told of the alert get
  them. Nothing when somebody takes it over, acknowledges it or comments.
- At most one message in 30 seconds, with everything since the last one, the most severe first. It has
  up to 50 lines and says how many alerts there are.
- The same on three or more hosts is one line: `12 hosts offline: web-01, web-02, web-03 and 9 more`. The same means one
  rule, severity and subject, such as a disk or a service. JSON messages list each alert, up to 50.
- If the receiver does not answer, or answers 408, 429 or 5xx, the server tries 8 times in about 12 hours. Any other error ends it at
  once. The alert shows what became of its messages, and an admin can send a failed one again there.
- A message can arrive twice if the server stops at the wrong moment.
- When you switch a channel off, messages that wait are dropped.

### Hosts online and offline

Switch on *Tell when a host goes online or offline* in a channel. It needs no rule and is for all
approved hosts of the project.

- Offline is told after a minute, online within seconds. If a rule for offline hosts sends to the same
  channel, you are told twice.
- Hosts that go offline together, such as those of one site, are one message: while more hosts are silent, it waits, for up to 90
  seconds. A host that goes alone is told at once.
- When a host comes and goes, you get two messages, and then at most one every 10 minutes.
- To switch it on you also need `hosts:read` and `inventory:read`.
- [Channels for all projects](#for-all-projects) tell of the hosts of all projects. They take the place of the [Feishu bot](notifications.md) of earlier versions.

A message about one or two hosts says what the server knows:

| | Offline | Back online |
|---|---|---|
| Top | last contact | how long it was offline, and whether it was restarted |
| Bad | a file system, memory or swap that is 90% full; processes ended for lack of memory in the hour before; failed services; open alerts | the same, as far as it is news since the return |
| Changes | | system, kernel, agent, CPUs, memory |
| Before | up to three things done through Platypus in the 30 minutes before: terminals, desktops, tasks, upgrades and stops of the agent | the same |
| Usage | the last one it sent | now |
| Host | tags, containers, system, hardware, how long it ran | tags, system, hardware, security updates |

- **These are facts, not the cause.** That `/var` was full does not mean that the host went offline because of it.
- What is not known is left out. So is what cannot be read within two seconds: the message does not wait. Older lists say when they were read.
- From three hosts on, or together with alerts, there is a line for each state, with what is bad behind the names of the first three.
- ntfy, Gotify and Bark have what is bad and since when; WeCom has what is bad and six rows. A tap opens the host.

**Everybody in a group chat reads it**, also people without an account here, and the service keeps it. So these are off until you switch them on:

| Switch | What it adds | Needs |
|---|---|---|
| *Include IP addresses* | private and public address, and the place of the public one | `hosts:read` |
| *Include names of people* | who did something or works on an alert, and names of scripts | `activity:read` |
| *Include the note of the host* | the note, up to 200 characters | `hosts:read` |

Commands, output, file names and usernames on the host are never in it.

### A template of your own

Tick *Use a template of your own* in the channel to write the title (200 characters) and the text (4,000) of these messages yourself, for instance with a
link to your runbook. The preview beside it shows an example, or one of your hosts with its data of now.

```
{{.Host}} ({{.Project}}), {{.LastSeenText}}
{{if .Bad}}{{.Bad}}
{{end}}https://wiki.example.com/hosts/{{.Host}}
```

- **It is for messages about one or two hosts.** When more change together, the built-in summary is sent. JSON channels have no template.
- It is plain text, so markup is shown as it is. Links that you write work. A name or note that comes from a host never becomes a link, but it can be the last part of yours.
- The name of the project and the link to the host are always added.
- Only fields, `if`, `else`, `and`, `or`, `not`, `eq` and `ne` are allowed. *Insert a field* lists the fields. One that is not known is empty, so
  put it in an `if`.
- `.PrimaryIP`, `.PrimaryIPText`, `.PublicAddress`, `.PublicAddressText`, `.Location` and `.ISP` need *Include IP addresses*, `.Note` needs *Include the note of the host*.
  Without *Include names of people*, `.Before` and `.Bad` name nobody.
- A template has one language, yours. Values such as "3 days" are in the language of the channel.

### Other events

Under *Tell also when* you can choose more:

| Event | When |
|---|---|
| `host.pending` | A new host waits for approval |
| `host.approved` | A host is approved, by a person or by its enrollment token |
| `bulk_task.ended` | A task is done or was cancelled |
| `terminal.opened` | Someone opens a terminal on a connected host |
| `plugin.installed`, `plugin.upgraded` | A host confirms a plugin that someone sent to it |
| `enrollment_token.created` | Someone creates an enrollment token or an install command |
| `inspection.ended` | A run of an [inspection](inspections.md) is done or was given up. The inspection can leave out runs without new failures |
| `server.disk_low` | A disk that the server itself writes to gets [full](database.md#when-the-disk-of-the-server-is-full), and again when it is almost full. Only for server-wide channels, and on in a new one |

- They say who did it, but not commands, output, tokens or, unless you [ask for
  it](#details-of-hosts), IP addresses. A user name with an `@` is left
  out, because it may be an email address.
- What was refused or failed is only in the activity log. So are personal access tokens, because they belong to no project.
- A plugin installed on many hosts at once is one `bulk_task.ended`.
- To choose an event you also need `activity:read`; for `enrollment_token.created` `hosts:enroll`, and
  for `inspection.ended` `inventory:read`.

### Weekly summary

Switch on *Send a weekly summary* in a channel and choose the weekday and the time, in the time zone of the channel. Once a week one message
says what the project needs, each with a link:

- **Disks nearly full**: hosts with a disk that is at least 90% full, the fullest first, with the date on which it will be full if that can be told.
- **Disks full within 14 days**: [at the rate of the last 17 days](hosts.md#when-a-disk-will-be-full), the soonest first. A disk of the list above is not in it.
- **Security updates not installed**: from the daily [package check](inventory/software.md#updates-and-package-trust), most first.
- **Alerts of the week**: how many opened in the last 7 days, how many of them are still active, and the most frequent rule.
- **Offline for more than a day**: these hosts are in none of the other lists.

It names three hosts of each and counts the rest. What there is nothing to tell of is left out, and when all is well one
line says so. Hosts whose disks or updates are not known are named, so that nobody takes them for healthy.

**In a mail** the summary has the numbers, the first three things to do and a PDF with the whole lists: what to do first, the disks and how they
changed in a week, the updates, the alerts by day and by rule, all that are still open and who works on them, and the hosts that
are offline or without data. *Attach a PDF report* is on when you switch on the summary.

- The PDF names all hosts concerned, up to 200 in a list. Think of who gets the mail, and to whom it may be forwarded.
- Without the PDF the mail names the hosts as other channels do. So it does when the PDF cannot be made or is larger than 5 MB; it then says so.
- A week with nothing to report has no PDF. The server does not keep the PDFs.

For all channels:

- ntfy, Gotify and Bark get only the counts, without a sound where the app can do that.
- If the server is off at that time, the summary comes later, up to a day. After that it is left out until the next week.
- It is off at first. To switch it on you also need `hosts:read` and `inventory:read`.

### Details of hosts

A message has only the id, name and URL of a host. In a channel of the kind *Webhook (JSON)*
switch on *Include details of the host* to also send its IP addresses, MAC address, tags, operating system,
hardware and agent version: when it goes online or offline, waits for approval or is approved. So another
system can take in a new host by itself: [how to set it up](alert-webhook.md#set-it-up),
[all fields](alert-webhook.md#details-of-a-host). When one or two hosts go online or offline, it also has what other channels
say about them, as numbers.

It is off at first. To switch it on you also need `hosts:read`. The names of people and the note of the host have switches of their own.

### For all projects

An administrator of the server can add channels that are told of all projects, also of those made later, under
*Admin → Server channels*. They are like the channels of a project, with these differences:

- No rule can name them. *Alerts* says from which severity on they get alerts: none, or for example *high* and *critical*.
- A message can be about several projects. Each line then has the name of its project, and the button opens the list of projects.
- What a project has [muted](#mutes) is not sent to them either.
- They have no weekly summary. The server can have 20.
- Whoever manages the alerts of a project sees below its own channels which of the server there are and what they are told of,
  but not where they send to.
- Only they can tell of [accounts and rights](#accounts-and-rights).
- If a channel of the server and one of a project send to the same address, both are sent. Whoever saves the second one gets a warning.

It needs `admin:settings`, and to have a channel told of anything you need to be able to read that in all projects, as global
admins do.

### Accounts and rights

A channel of the server can tell of what somebody would do who got hold of an account:

| Event | When |
|---|---|
| `account.new_admin` | Somebody becomes an administrator or gets a role with an `admin:` permission, or a role that people have gets one |
| `account.protection_removed` | An administrator, or a command on the server, removes the second factor or the passkeys of a user, or changes the password of an administrator. Also when fewer users must have a second factor (*Require a second factor*) |
| `account.wide_token` | An access token is made, or gets more rights or a new secret, that can manage the server, or in two or more projects run commands, change hosts, or read files or secrets ([the permissions](#wide-rights)). This includes `platypus-cli login` of an administrator |
| `account.new_network` | An administrator signs in from a network that they have not used in the last 90 days |
| `account.failed_sign_ins` | 10 wrong passwords in a row for a user, 5 wrong codes after the right password, or 10 sign-ins with the right password where nobody entered a code |

- **All five are on in a new channel.** After an upgrade they are off in the channels you have; the page asks once whether to turn them on.
- A message says what it means and what to do if it was not expected. Its button opens the entry in *Admin → Activity*, the activity log of the server.
- It has the names of users, tokens and roles, but never a token, code or password. Of a name that is an email address it has only the start.
  IP addresses are left out unless *Include IP addresses* is on.
- A network is the country, province and provider of an address. Where the server does not know these, it is the first 16 bits of
  an IPv4 address or 32 of an IPv6 address. The first sign-in of a user tells nothing.
- **Behind a reverse proxy, the server must trust it** ([`--trusted-proxy`](hardening.md#tls)). Otherwise all sign-ins seem to come from the proxy, and no network is ever new.
- Failed sign-ins: at most one message a day for each user, five for the server, and twenty more for administrators; the last one says so. The day is one of UTC. All others are always told.
- To choose one you also need `activity:read` in all projects, as global admins have it.

**Stopping these messages asks who you are**, as [a new access token](hardening.md#a-second-factor) does: when you turn such a channel off, delete it, take one
of the events away or change its address or key. An access token cannot do that. A last message then goes to where the channel sent until now, with who did it
and what was still waiting. An address that does not answer holds nothing up.
After five such changes of one channel within an hour, more are refused with 429 until the hour is over. Deleting the channel always works, and sends its last message.

#### Wide rights

A token is told of when it holds one of these in two or more projects that have hosts, whether it is for all projects or names them. The message says how many
projects, or that it is all of them:

- `hosts:exec`: run commands
- `files:write`, `files:delete`, `rpc:invoke`, `plugins:manage`, `desktops:open`, `tunnels:open`: change or control the hosts
- `projects:secrets`, `projects:pki`, `hosts:enroll`, `inventory:secrets`, `files:read`, `recordings:read-input`: read files or secrets, or enroll hosts

An `admin:` permission in a token for all projects always counts. Where only one project has hosts, a token for that one counts too: it reaches every host.

#### What is not told

- A token for one project, if others have hosts too. Such tokens are everyday work. Several of them can together reach what one token for all does;
  *Admin → Activity* has each.
- A user who becomes administrator of projects, but not of the server.
- A session that is used from another network than the one it began in.
- Everything that somebody does who can write to the database.

### Kinds

| Kind | What you need |
|---|---|
| Slack | The URL of an incoming webhook |
| Feishu / Lark | The URL of a custom bot, and its secret as signing key if it checks signatures |
| [Telegram](#telegram) | A bot of your own |
| WeCom | The webhook URL of a group bot. Long lists are cut at 2 KB, and the message says so |
| [DingTalk](#dingtalk) | The webhook URL of a group bot |
| Discord | The webhook URL of a channel |
| ntfy, Gotify, Bark | [Phone push](#phone-push) |
| [Email](#email) | Up to 10 recipients; the operator sets the mail server |
| Webhook (JSON) | The URL of a service of your own: [use a webhook](alert-webhook.md), with [the format](alert-webhook.md#the-messages) |

Settings such as URLs, tokens and keys are stored encrypted. Nobody can read them again.

### Telegram

1. Send `/newbot` to @BotFather in Telegram. It answers with the token of the new bot. Whoever has the
   token controls the bot, so use the bot for this only.
2. Add the bot to the group, or to the channel as an administrator. To get the messages yourself, send
   `/start` to the bot.
3. For a public group or channel, the chat id is its `@name`. Otherwise send a message that starts with `/` to
   the group and open `https://api.telegram.org/bot<token>/getUpdates`: the chat id is the number at
   `chat`, `id`, negative for a group.
4. For a group with topics, the topic id is the number before the last one in the link to a message of the topic.

Where Telegram is blocked, the operator can set a [proxy](#through-a-proxy), or a Bot API server of their own
with `--telegram-api-url http://telegram-bot-api:8081`. That server gets the bot tokens of all projects.

### DingTalk

A custom bot asks for a security setting. Choose signing ("加签") and enter its secret, which starts with
`SEC`, as the signing key. Or choose:

- Keyword ("自定义关键词"): enter `Platypus`. Without it DingTalk refuses the messages.
- IP address ("IP地址"): enter the public address of the server, or that of the [proxy](#through-a-proxy).

At most ten channels should share a bot: DingTalk takes 20 messages a minute, and after more it takes none for ten
minutes. The alerts then come later.

### Phone push

| Kind | Settings |
|---|---|
| ntfy | The server without the topic (`https://ntfy.sh`), the topic, and an access token if the server asks for one |
| Gotify | The server, and the token of an application (not of a client) |
| Bark | The server (`https://api.day.app`), and the device key from the app |

**Anyone who knows the name of a topic on a public ntfy server can read it.** Use a long random name, or better a
server of your own that asks for a token. If that server has an internal address, the operator has to
[allow it](#addresses).

The worst new alert in a message decides how urgent it is:

| Severity | ntfy | Gotify | Bark |
|---|---|---|---|
| Critical | 5 | 10 | `critical`: rings also when the phone is silent |
| High | 4 | 8 | `timeSensitive`: shows also in a focus mode |
| Medium, and a host that went offline | 3 | 5 | `active` |
| Low, alerts that are over, and a host that came online | 2 | 2 | `passive`: only listed |

### Email

The operator sets the mail server, then admins of projects can enter recipients:

| Setting | Meaning |
|---|---|
| `--smtp-address` | Host and port, such as `mail.example.com:587` |
| `--smtp-tls` | `starttls` (default), `implicit` for TLS from the start (usually port 465), or `none` |
| `--smtp-username`, `--smtp-password` or `--smtp-password-file` | The account, if the server asks for one |
| `--smtp-from` | The sender, such as `Platypus <alerts@example.com>` |
| `--smtp-hourly-limit` | Mails a project may send in an hour, 200 by default |

`none` is only for a relay in the same network, without an account: the mails can be read on the way. The certificate of the mail server is
always checked, and a server without STARTTLS gets no mail with `starttls`.

- A channel sends at most one mail in 5 minutes.
- The logo comes with the mail. Nothing is fetched when somebody opens it, so nobody learns of it.
- Each recipient counts as one mail, and tests count too. At the limit the channel shows until when it waits;
  the alerts come in the next mail.
- The channels of the server have one limit together. Their tests have one of their own, 30 mails an hour, and when the limit is reached each channel can still send one message
  [about accounts and rights](#accounts-and-rights) an hour, all of them together as many mails again as the limit, or 200 if the limit is lower.
- Recipients see each other and are not asked before.
- **The addresses do not follow the members of the project.** Somebody who leaves it keeps getting the mails, with the PDF of the
  weekly summary, until an admin removes the address from the channel.

### Addresses

The URL of a channel must be `https://` and lead to a public address. For a receiver in your own
network, the operator of the server allows its address with `--allow-internal-address 10.0.5.20` (or `10.0.5.0/24`;
`PLATYPUS_ALLOW_INTERNAL_ADDRESS`). Then `http://` works too.

**Allow the receiver only, not the whole network**: whoever manages alerts in any project can then make the server send
requests there.

### Through a proxy

`HTTPS_PROXY` is not used for channels. If the server needs a proxy for the internet, the operator sets one:

```bash
# for all channels
PLATYPUS_ALERT_CHANNEL_PROXY=socks5://10.0.0.5:1080
# for one kind; several are separated by commas
PLATYPUS_ALERT_CHANNEL_PROXY=slack=http://user:password@proxy.example.com:3128
```

`http://`, `https://` and `socks5://` work. To read it from a file, use `--alert-channel-proxy-file`. Email never
goes through it.

With a proxy, the server only sends to:

| Receiver | |
|---|---|
| The service of the channel, such as `hooks.slack.com` or `ntfy.sh` | through the proxy |
| A host name in `--allow-internal-address`, such as `chat.example.com`, without wildcards | through the proxy |
| An address in `--allow-internal-address` | directly |

So **name a webhook receiver on the internet in `--allow-internal-address`**, or it is refused. If the proxy fails, the server tries
again later and never sends directly. Without a proxy, a host name in that setting does nothing: allow the address.

**A proxy that decrypts TLS, with a certificate authority that the server trusts, sees the messages and the secrets in the URLs.**

## Permissions

| Permission | Allows | Held by |
|---|---|---|
| `hosts:read` | read alerts and rules | viewer, operator, admin |
| `alerts:ack` | acknowledge, take and mute alerts, comment on them | operator, admin |
| `alerts:manage` | change rules and channels, send a test, send a failed message again, delete comments of others | admin |
| `admin:settings` | the [channels for all projects](#for-all-projects) (server permission) | global admin |

You see only alerts about data that you may read: keys, health, services, backups, vulnerabilities, new things and
watched files need `inventory:read`, the two login rules `inventory:history`. The activity log has who
acknowledged, took, gave back or muted an alert, commented on it, or changed a rule or channel.

Scripts can use the [REST API](api.md), and AI agents can read alerts and rules ([MCP](mcp.md#tools)).
