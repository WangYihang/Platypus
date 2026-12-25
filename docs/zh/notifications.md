# 外部通知

已批准且没有归档的主机上线或离线时，Platypus 可以向飞书 / Lark 群发一条消息。
部署了多个副本时，只由选举出的主副本检查和发送。

机器人会保存上次通知的状态，所以重启或更新服务端后，既不会重复通知，也不会漏掉变化：

- 启动后的 5 分钟内不会通知主机离线，让 agent 有时间重新连接。在这段时间内恢复连接的主机不会发消息。
- 没有恢复连接的主机，之后通知一次离线。
- 重启前已经通知过离线、现在恢复连接的主机，通知一次上线。
- 机器人第一次运行时，只记录主机当前的状态，不发消息。
- 停用一段时间后再启用，机器人会通知这段时间里发生的变化。

这是整个服务端共用的一个机器人。[用于所有项目的渠道](alerts.md#用于所有项目的渠道)可以做到同样的事，而且不限于飞书。
如果想把某个项目的[告警](alerts.md#渠道)，或者主机的
[上线和离线](alerts.md#主机上线和离线)发到 Slack、飞书或自己的服务，请在项目里添加渠道。
如果渠道和这个机器人在同一个群里，每次离线会通知两次。

主机在项目里[静音](alerts.md#静音)期间，这个机器人也不会发送它的消息。

同一个项目有三台或更多主机一起离线或上线时，只发一条消息，写明台数和前三台的名称。机器人每 30 秒最多发送一次，
所以第一条消息之后发生的变化会合在一起。如果设置了自己的[模板](#模板字段)，仍然每台主机一条消息，因为模板只针对一台主机。

设置了 `HTTPS_PROXY` 时，这个机器人会使用它，而不使用 `--alert-channel-proxy`。

## 配置

| 设置 | 环境变量 | 说明 |
|---|---|---|
| `--feishu-webhook` | `PLATYPUS_FEISHU_WEBHOOK` | 飞书自定义机器人的 webhook URL。留空则不发通知。 |
| `--feishu-webhook-file` | `PLATYPUS_FEISHU_WEBHOOK_FILE` | 从文件读取 webhook URL（Docker/K8s secret）。 |
| `--feishu-webhook-secret` | `PLATYPUS_FEISHU_WEBHOOK_SECRET` | 可选，机器人开启“签名校验”时的签名密钥。 |
| `--feishu-webhook-secret-file` | `PLATYPUS_FEISHU_WEBHOOK_SECRET_FILE` | 从文件读取签名密钥。 |
| `--web-url` | `PLATYPUS_WEB_URL` | 网页界面对外的地址，用来生成主机链接。留空则使用 `https://<external-addr>`。如果前面有反向代理，或者浏览器访问的地址和 `--external-addr` 不同，请明确设置。 |
| `--notify-language` | `PLATYPUS_NOTIFY_LANGUAGE` | 内置消息的语言：`zh-CN`（默认）或 `en-US`。 |
| `--notify-title-template` | `PLATYPUS_NOTIFY_TITLE_TEMPLATE` | 通知标题的 Go `text/template` 模板。留空则使用内置标题，语言由 `--notify-language` 决定。 |
| `--notify-body-template` | `PLATYPUS_NOTIFY_BODY_TEMPLATE` | 通知正文的 Go `text/template` 模板。留空则使用内置正文，语言由 `--notify-language` 决定。 |

webhook URL 和签名密钥都需要保密，生产环境请优先使用带 `_FILE` 的变量。
消息模板就是普通的 Go 模板，没有自定义函数，所以 `if`、`else`、`and`、`ne`、`not` 和字段访问都可以用。
如果模板解析失败、用到不存在的字段，或者对在线或离线的主机渲染失败，服务端会拒绝启动。

## 飞书消息的样子

每条通知是一张带按钮的卡片：

- 标题：由 `--notify-title-template` 生成，上线时是绿色，离线时是红色；
- 正文：由 `--notify-body-template` 生成，格式是飞书的 `lark_md` markdown。默认正文用粗体标出各项名称，
  包括主机、项目、系统、CPU、内存、磁盘、资源快照时间、agent、用户、IP、地理位置和运营商、运行时长和时间，
  还有由 10 个方块组成的彩色用量条，达到 70% 时变红；
- 分隔线和按钮：**查看主机**（英文为 *Open host*），点击后打开主机页面
  `<web-url>/projects/<project-slug>/hosts/<host-id>/files`。

CPU、内存和磁盘用量是主机最近一次刷新 SysInfo 时的快照，不是实时数据。上线通知一般显示刚刷新的快照；
离线通知显示服务端最后收到的快照，如果从来没有收到过，就不显示用量。
磁盘的数字是 agent 所在主机上真实文件系统的合计；如果 agent 不能运行 `df`/statfs，就不显示。

`PLATYPUS_WEB_URL` 可以是任何 `http://` 或 `https://` 地址，结尾的斜杠会被忽略。
留空时，链接使用 `https://<external-addr>`，和启动时打印的地址以及安装链接一致。

IP 的地理位置和运营商来自 ip2region 的 v4/v6 数据，和网页界面用的是同一份（放在服务端程序旁边，
或者下载到 `<data-dir>/geo`）。私有、环回、链路本地和 CGNAT 地址没有地理位置；如果缺少 xdb 文件，通知里只显示 IP 地址。
数据里的地名是中文，所以两种语言的消息里都是中文地名。

## 模板字段

| 字段 | 含义 |
|---|---|
| `.Event` | `host.online` 或 `host.offline` |
| `.Online` | 上线为 `true`，离线为 `false` |
| `.Host` | 显示名称，按这个顺序取第一个有的：别名（主机名）、主机名、别名、主机 ID |
| `.HostID`、`.Hostname`、`.PrimaryAlias` | 主机标识的原始值 |
| `.Project` | 显示名称，按这个顺序取第一个有的：名称（slug）、slug、名称、项目 ID |
| `.ProjectID`、`.ProjectName`、`.ProjectSlug` | 项目标识的原始值 |
| `.System`、`.SystemText` | 合并后的系统信息原始字符串；带 emoji、操作系统和架构的摘要 |
| `.OS`、`.OSEmoji`、`.OSText`、`.Arch`、`.ArchText` | 操作系统名称、emoji 图标、整理后的系统名称、架构的原始值和易读的写法 |
| `.Platform`、`.PlatformVersion`、`.KernelVersion` | 系统信息的原始值 |
| `.CPUModel`、`.NumCPU`、`.CPUText` | CPU 型号、核心数、整理后的 CPU 摘要 |
| `.MemTotalBytes`、`.MemoryText`、`.BootTimeUnix`、`.UptimeText` | 内存总量和主机运行时长（在线时才有） |
| `.CPUPercent`、`.MemUsedBytes`、`.DiskUsedBytes`、`.DiskTotalBytes`、`.MetricsSampledAtUnix` | agent 刷新 SysInfo 后保存的最近一次资源快照 |
| `.CPUUsageText`、`.MemoryUsageText`、`.DiskUsageText`、`.MetricsTimeText` | 整理后的快照百分比、用量和采样时间 |
| `.CPUUsageBar`、`.MemoryUsageBar`、`.DiskUsageBar` | 飞书富文本的用量条（`lark_md` 的彩色 `█`/`░` 方块） |
| `.CPUSummary`、`.MemorySummary`、`.DiskSummary` | 默认正文里的 CPU、内存和磁盘行，已经包含彩色用量条 |
| `.BuildVersion`、`.BuildCommit`、`.BuildDate`、`.AgentText` | agent 的构建信息；`.AgentText` 是整理后的版本号，带有短提交号 |
| `.CurrentUser` | 最近一次上报的登录用户 |
| `.PrimaryIP`、`.EgressIP` | 主 IP 和出口 IP 的原始值 |
| `.PublicIP`、`.PublicIPv4`、`.PublicIPv6` | 公网 IP 的原始值 |
| `.PublicAddress` | 能得到的最合适的公网地址（依次为 IPv4、IPv6、出口 IP）；都是私有地址时为空 |
| `.PrimaryIPLocation`、`.PrimaryIPISP` | `.PrimaryIP` 是公网地址时，它的地理位置（`国家 · 省份 · 城市`）和运营商 |
| `.PublicAddressLocation`、`.PublicAddressISP` | `.PublicAddress` 的地理位置和运营商 |
| `.Location`、`.ISP` | 公网地址的地理位置和运营商；没有时用主 IP 的 |
| `.PrimaryIPText`、`.PublicAddressText` | IP；有地理位置数据时后面加上 `(location · ISP)` |
| `.At`、`.AtText` | 发现状态变化的时间；文本格式为 `YYYY-MM-DD HH:MM:SS UTC` |
| `.LastSeenAt`、`.LastSeenText` | 主机最后一次心跳的时间；从来没有收到过时，文本为空 |
| `.URL` | 主机页面的链接，由 `--web-url` 生成 |

原始值里的文本字段，如果服务端没有记录，就是空的。

## 示例

使用内置的消息，这里是英文；不写 `notify-language` 就是中文：

```yaml
external-addr: platypus.example.com:9443
web-url: https://platypus.example.com
feishu-webhook-file: /run/secrets/feishu_webhook
notify-language: en-US
```

用模板写更短的消息：

```bash
PLATYPUS_NOTIFY_TITLE_TEMPLATE='{{if .Online}}[Platypus] Host online{{else}}[Platypus] Host offline{{end}}'
PLATYPUS_NOTIFY_BODY_TEMPLATE='{{.Host}} ({{.Project}})
{{if .PrimaryIP}}IP: {{.PrimaryIPText}}{{end}}
{{if .PublicAddress}}Public: {{.PublicAddressText}}{{end}}
{{if .Location}}Location: {{.Location}}{{if .ISP}} ({{.ISP}}){{end}}{{end}}
{{if not .Online}}Last seen: {{.LastSeenText}}{{end}}'
```

除了卡片上的按钮，在正文里也放上链接：

```bash
PLATYPUS_NOTIFY_BODY_TEMPLATE='{{.Host}} is {{if .Online}}online{{else}}offline{{end}} ({{.Project}})
{{.URL}}'
```

多行模板最好写在 YAML 配置文件的 `notify-title-template` / `notify-body-template` 里，
也可以写在 Compose 的环境变量里，用引号括起来以保留换行。
