# One way out for messages (#673)

**Status: proposed for v2.3.0, nothing is built.** Today a bot for the whole server (`--feishu-webhook`) and the channels of projects tell of the
same hosts, with separate code. The bot has three things that channels lack: it covers all projects, its card says a lot about a host, and
its text can be changed. Channels get these three, then the bot goes.

| Picture | 1440 | 390 |
|---|---|---|
| Channels for the whole server, under *Admin* | ![](unified-messages/1-server-1440.webp) | ![](unified-messages/1-server-390.webp) |
| What a message about a host has | ![](unified-messages/2-message-1440.webp) | ![](unified-messages/2-message-390.webp) |
| A template of one's own | ![](unified-messages/3-template-1440.webp) | ![](unified-messages/3-template-390.webp) |
| What a project sees of them | ![](unified-messages/4-project-1440.webp) | ![](unified-messages/4-project-390.webp) |
| The message in each service (a sketch, not their real look) | ![](unified-messages/5-services-1440.webp) | ![](unified-messages/5-services-390.webp) |

## 1. A channel for the whole server

- **Who:** somebody with `admin:settings` adds it once, on a page of its own. It is for all projects, also those made later. Up to 20.
- **The same as in a project:** kinds, events, language, test, retries, list of messages, 30 seconds between two messages (mail: 5 minutes).
- **Alerts:** rules belong to projects, so it cannot be chosen in them. It has a least severity instead: none, critical, high, medium, all.
- **Mutes** of a project hold for it too. A channel of the server has no mutes of its own.
- **One message can be about several projects**, with a line for each. One message per project would take 20 minutes for an outage of 40 projects.
  Its button opens the host, the page of the one project, or the list of projects.
- **What a project sees:** whoever manages its alerts sees the name, kind and events of these channels, not where they send to, and cannot
  change them. So nobody is surprised that messages leave the project.
- **The same address in a project's channel:** both send. Saving the second one shows a warning with the name of the first, and allows it. Today
  it is refused, but with several events and severities the two can differ on purpose.
- **Access by tag (#612):** a channel always tells of all hosts. So a member who is limited to some hosts can neither manage channels nor see
  this list.
- **Stored** in `alert_channels` with an empty project, so sending, retries and lists stay one piece of code. The table has to be rebuilt in SQLite.
- Not in the first version: the weekly summary over all projects, leaving out single projects.

## 2. A message that says enough about a host

One model, made once: title, state, project, a list of facts (label, value, whether it is bad) and a link. Each service shows what it can.

- **Facts:** system, agent, CPU, memory, disk, last contact or time online. IP addresses with their place **only when the channel has them switched
  on**, as host details for JSON today. Usage is the last known, and is left out when it is older than a day. 90% and more is bad.
- **One or two hosts** have their facts. From three on, or together with alerts, there are lines as today: `12 hosts offline: a, b, c and 9 more`.
- Names and values come from hosts, so they are escaped for each service as today, and mention nobody.

| Service | Form | Link to the host | Checked in its documentation |
|---|---|---|---|
| Feishu / Lark | card: coloured title, two columns | button | buttons with a URL, 20 KB: yes. Two columns: try it with a real bot |
| Slack | section with fields, 10 at most | link in the text, as a button expects an answer from us | yes. `text` stays, for services that only look like Slack |
| Discord | embed with a coloured edge | the title | yes, 25 fields, 6,000 characters |
| WeCom | template card, **6 rows**: system, usage, last contact, IP address | whole card | yes, 26 characters a value are advised |
| DingTalk | text with a button (`actionCard`) | button | **no**, the page could not be read. Else text as today |
| Telegram | bold title, a line for each fact | button | yes. An address that is not public may be refused, then a link |
| Mail | the look of the weekly summary | button | is ours |
| ntfy, Gotify, Bark | title and four facts, as a phone shows little | tap | yes |
| JSON | `details` gets usage and system in one text; nothing goes away | `url` | is ours |

## 3. A template of one's own

- **For** the message about one host that went online or offline, in each channel but JSON. Alerts come later, if somebody asks: they have over 15 kinds with
  other facts each.
- **Title and text**, 200 and 4,000 characters, as plain text. Project and link are always added. The old bot also took bold and colours of Feishu;
  that goes away, as one template must do for each service.
- **Language:** a template has one, the author's. Values such as "3 days" are in the language of the channel.
- **Three or more hosts** get the built-in message. With a template the old bot sends one for each host, 40 in an outage of 40 hosts.
- **Fields** keep their old names, so old templates can be pasted: 23 of the 66, such as `.Host`, `.Project`, `.Online`, `.SystemText`, `.DiskSummary`,
  `.AgentText`, `.LastSeenText`, `.URL`, and 6 on addresses. Raw numbers, coloured bars and doubles go away.
- **Safe:** only text, fields and `if`/`else` with `and`, `or`, `not`, `eq`, `ne` are allowed, which is checked on the parsed template. No loops, no functions, so
  a project's admin cannot make the server work or allocate without end.
- **Not more than the channel may show:** the fields on addresses do not exist while addresses are off. Saving says so with the name of the field, also
  when addresses are switched off later.
- **Preview** is made by the server from a host that the reader may see, online or offline, with the error and its line. *Back to the built-in one* fills in the
  built-in text; without the tick nothing is stored, and later versions can improve the message.

## 4. The old bot goes

| | A warning at the start | One import into a channel for the server |
|---|---|---|
| Work for the operator | adds a channel once, pastes the address and the template | none |
| Until then | no messages; the log and the page *Channels* of *Admin* say so | nothing is missed |
| Code | about 30 lines | about 120 lines with tests, and six settings that stay for one more release |
| Risk | the warning is not read | a channel that was deleted comes back, or templates with old fields fail |

**Recommended: the warning**, as there are few users. An unknown key in the config file stops the server today, so the six old names
have to stay known: they are ignored, named in the log without their value, and point to the page. `--web-url` stays, channels use it.

## 5. Size and order

Lines with tests and texts, estimated from the code that is there. Each part can be released alone.

| Order | Part | New lines | Removed | Why there |
|---|---|---|---|---|
| 1 | Message about a host (2.) | 900 | 50 | every project gains at once, and 1. and 3. build on it |
| 2 | Channel for the server (1.) | 1,100 | 50 | the largest: storage, API, engine, page. One migration |
| 3 | Templates (3.) | 800 | 0 | two columns, a call for the preview |
| 4 | The bot goes (4.) | 60 | 2,000 | only when 1 to 3 are there |

## 6. Questions for the owner

1. **Which alerts does a channel for the server get at first?** Recommended: none, only hosts that go online or offline, as the old bot. The pictures show
   "high and above" chosen.
2. **Are templates for hosts online and offline enough for v2.3.0?** Recommended: yes, alerts later if they are missed.
3. **Warning or import for the old bot?** Recommended: the warning.
