# External notifications

Platypus can post a message to a Feishu/Lark group when an approved,
unarchived host goes online or offline. In a multi-replica
deployment the monitor runs only on the elected leader.

A restart or an update of the server repeats nothing and forgets nothing, as the bot
stores what it told last:

- For 5 minutes it calls no host offline, so that the agents can reconnect. A host that
  comes back in that time is not told of.
- A host that does not come back is told as offline then, once.
- A host that was told as offline before and is back is told as online, once.
- The first time that the bot runs, it takes the hosts as they are and sends nothing about them.
- If you switch the bot off for some time, it tells afterwards what has changed since.

This is one bot for the whole server. A [channel for all projects](alerts.md#for-all-projects) does the same for every
service, not only Feishu. To have a project's
[alerts](alerts.md#channels), or its hosts
[going online and offline](alerts.md#hosts-online-and-offline), sent to
Slack, Feishu or a service of your own, add a channel in the project. If it
tells the same group as this bot, an outage is reported twice.

While a host is [muted](alerts.md#mutes) in its project, the bot says nothing about it.

When three or more hosts of a project go offline or online together, they are one message with the number
and the first three names. The bot sends at most every 30 seconds, so what follows a first message comes
together. If you set a [template](#template-fields) of your own, each host has its own message, as a template is for one host.

The bot uses `HTTPS_PROXY` if it is set, not `--alert-channel-proxy`.

## Configuration

| Setting | Environment variable | Description |
|---|---|---|
| `--feishu-webhook` | `PLATYPUS_FEISHU_WEBHOOK` | Feishu custom bot webhook URL. Empty disables notifications. |
| `--feishu-webhook-file` | `PLATYPUS_FEISHU_WEBHOOK_FILE` | Read the webhook URL from a file (Docker/K8s secret). |
| `--feishu-webhook-secret` | `PLATYPUS_FEISHU_WEBHOOK_SECRET` | Optional signing secret when the bot has 签名校验 enabled. |
| `--feishu-webhook-secret-file` | `PLATYPUS_FEISHU_WEBHOOK_SECRET_FILE` | Read the signing secret from a file. |
| `--web-url` | `PLATYPUS_WEB_URL` | Public Web UI base URL used for host links. Empty derives `https://<external-addr>`. Set it explicitly behind a reverse proxy or when the browser URL differs from `--external-addr`. |
| `--notify-language` | `PLATYPUS_NOTIFY_LANGUAGE` | Language of the built-in messages: `zh-CN` (the default) or `en-US`. |
| `--notify-title-template` | `PLATYPUS_NOTIFY_TITLE_TEMPLATE` | Go `text/template` for the notification title. Empty uses the built-in title in `--notify-language`. |
| `--notify-body-template` | `PLATYPUS_NOTIFY_BODY_TEMPLATE` | Go `text/template` for the notification body. Empty uses the built-in body in `--notify-language`. |

The webhook URL and signing secret are secrets; prefer their `_FILE`
variants in production. The message templates are plain Go templates
(no custom functions), so `if`, `else`, `and`, `ne`, `not` and field
access all work. A template that fails to parse, references an unknown
field, or fails to render for either an online or an offline host is
rejected at startup.

## Feishu message layout

Each notification is sent as an interactive card:

- header title: rendered from `--notify-title-template` (green for
  online, red for offline);
- body: rendered from `--notify-body-template` as Feishu `lark_md`
  markdown (the default uses bold labels for host, project, system,
  CPU, memory, disk, resource snapshot time, agent, user, IPs, geo/ISP,
  uptime and time, plus colored 10-block usage bars that turn red at
  70% or above);
- divider and action button: **查看主机** (*Open host*), opening the host page at
  `<web-url>/projects/<project-slug>/hosts/<host-id>/files`.

CPU/memory/disk usage is a snapshot from the host's latest SysInfo
refresh, not a live metrics stream. Online events normally show the
freshly refreshed snapshot; offline events show the last snapshot the
server received (or omit the usage lines if none was collected).
Disk numbers aggregate the agent's real filesystems and are omitted on
hosts where the agent cannot run `df`/statfs.

`PLATYPUS_WEB_URL` can be any `http://` or `https://` base URL; a
trailing slash is ignored. If it is empty, the link defaults to
`https://<external-addr>`, which matches the address printed in the
startup banner and the install links.

IP geo/ISP enrichment uses the same ip2region v4/v6 datasets as the Web
UI (shipped next to the server binary or downloaded into
`<data-dir>/geo`). Private, loopback, link-local and CGNAT addresses
have no geo attribution; if the xdb files are missing, the notification
falls back to the bare IP address. The names of places are Chinese in both
languages, as in the data.

## Template fields

| Field | Meaning |
|---|---|
| `.Event` | `host.online` or `host.offline` |
| `.Online` | `true` for online, `false` for offline |
| `.Host` | Display name: alias (hostname), hostname, alias or host ID |
| `.HostID`, `.Hostname`, `.PrimaryAlias` | Raw host identity |
| `.Project` | Display name: name (slug), slug, name or project ID |
| `.ProjectID`, `.ProjectName`, `.ProjectSlug` | Raw project identity |
| `.System`, `.SystemText` | Raw combined system string, and formatted emoji/OS/arch summary |
| `.OS`, `.OSEmoji`, `.OSText`, `.Arch`, `.ArchText` | OS name, emoji icon, formatted OS label, raw and friendly architecture |
| `.Platform`, `.PlatformVersion`, `.KernelVersion` | Raw system fields |
| `.CPUModel`, `.NumCPU`, `.CPUText` | CPU model, core count, and formatted CPU summary |
| `.MemTotalBytes`, `.MemoryText`, `.BootTimeUnix`, `.UptimeText` | Total memory and host uptime (available while online) |
| `.CPUPercent`, `.MemUsedBytes`, `.DiskUsedBytes`, `.DiskTotalBytes`, `.MetricsSampledAtUnix` | Latest resource snapshot stored from the agent's SysInfo refresh |
| `.CPUUsageText`, `.MemoryUsageText`, `.DiskUsageText`, `.MetricsTimeText` | Formatted snapshot percentages/amounts and sample time |
| `.CPUUsageBar`, `.MemoryUsageBar`, `.DiskUsageBar` | Feishu rich-text progress bars (`lark_md` colored `█`/`░` blocks) |
| `.CPUSummary`, `.MemorySummary`, `.DiskSummary` | Default combined CPU, memory and disk lines with colored progress bars |
| `.BuildVersion`, `.BuildCommit`, `.BuildDate`, `.AgentText` | Agent build identity; `.AgentText` is the formatted version (plus short commit) |
| `.CurrentUser` | Last reported login user |
| `.PrimaryIP`, `.EgressIP` | Raw primary and egress IPs |
| `.PublicIP`, `.PublicIPv4`, `.PublicIPv6` | Raw public IP fields |
| `.PublicAddress` | Best available public address (IPv4, IPv6, then egress); empty when all are private |
| `.PrimaryIPLocation`, `.PrimaryIPISP` | Geo location (`国家 · 省份 · 城市`) and ISP of `.PrimaryIP` when it is a public address |
| `.PublicAddressLocation`, `.PublicAddressISP` | Geo location and ISP of `.PublicAddress` |
| `.Location`, `.ISP` | Location and ISP of the public address, falling back to the primary IP |
| `.PrimaryIPText`, `.PublicAddressText` | IP plus formatted `(location · ISP)` when geo data is available |
| `.At`, `.AtText` | Time the transition was observed; text is `YYYY-MM-DD HH:MM:SS UTC` |
| `.LastSeenAt`, `.LastSeenText` | Host's last reported heartbeat; text is empty when never seen |
| `.URL` | One-click host page URL, built from `--web-url` |

Raw string fields are empty when the server has not recorded them.

## Examples

The built-in messages, here in English; without `notify-language` they are in Chinese:

```yaml
external-addr: platypus.example.com:9443
web-url: https://platypus.example.com
feishu-webhook-file: /run/secrets/feishu_webhook
notify-language: en-US
```

Shorter messages, with templates:

```bash
PLATYPUS_NOTIFY_TITLE_TEMPLATE='{{if .Online}}[Platypus] Host online{{else}}[Platypus] Host offline{{end}}'
PLATYPUS_NOTIFY_BODY_TEMPLATE='{{.Host}} ({{.Project}})
{{if .PrimaryIP}}IP: {{.PrimaryIPText}}{{end}}
{{if .PublicAddress}}Public: {{.PublicAddressText}}{{end}}
{{if .Location}}Location: {{.Location}}{{if .ISP}} ({{.ISP}}){{end}}{{end}}
{{if not .Online}}Last seen: {{.LastSeenText}}{{end}}'
```

Include the link in the body as well (in addition to the card button):

```bash
PLATYPUS_NOTIFY_BODY_TEMPLATE='{{.Host}} is {{if .Online}}online{{else}}offline{{end}} ({{.Project}})
{{.URL}}'
```

Multiline templates are easiest to keep in the YAML config file under
`notify-title-template` / `notify-body-template`, or in a Compose
environment value with quoted newlines.
