# 告警

告警规则检查服务端采集到的数据，出现新的、值得看一眼的情况就产生一条告警。告警在网页界面的
*Alerts* 里，标签上的数字是未处理的条数；也可以用 REST API 和 MCP 工具读取（见[下文](#api)）。
点开一行能看到详情，里面有一个链接，指向
[那段时间主机上发生的事情](../host-timeline.md#on-the-host-page)。

## 规则

每个项目都有十二条内置规则：

| 规则 | 什么时候告警 | 严重程度 | 默认开启 |
|---|---|---|---|
| 新的 SSH 密钥（New SSH key，`ssh_key_added`） | 某个账号开始接受一个以前不接受的 SSH 密钥 | 高 | 是 |
| 多次失败后登录成功（Login after failed attempts，`login_after_failures`） | 某个地址登录成功，而它在之前 60 分钟内在这台主机上失败过 10 次或更多 | 严重 | 是 |
| 新的安全问题（New security finding，`finding_new`） | 安全扫描、SSH 审计，或者对[自启动项](../host-inventory.md#autostart)、[容器](../host-inventory.md#containers)、[凭据文件](../host-inventory.md#credential-files)、[网络安全](../host-inventory.md#network-security)、[更新和软件包信任](../host-inventory.md#updates-and-package-trust)、[Git 仓库](../host-inventory.md#git-repositories)的采集，发现了以前没有的严重或高危问题，或者已有的问题升到了这个程度 | 与问题相同 | 是 |
| 大量登录失败（Many failed logins，`login_failures`） | 一台主机在 10 分钟内有 50 次或更多登录失败，所有来源地址合计 | 中 | 否 |
| 主机离线（Host offline，`host_offline`） | 已批准的主机 15 分钟没有联系服务端 | 中 | 否 |
| 用量过高（High usage，`usage_high`） | 主机的某个磁盘用量达到或超过 90 %，并持续 15 分钟 | 中 | 否 |
| 主机健康（Host health，`host_health`） | 采集[硬件](../host-inventory.md#hardware)时发现以前没有的、严重程度为高或以上的[故障](../host-inventory.md#problems)，比如磁盘将要损坏、RAID 缺了一块盘，或者内存出错 | 与故障相同 | 是 |
| 服务失败（Failed service，`service_failed`） | Linux 主机上的[服务或定时任务](../host-inventory.md#services)运行失败，或者在 15 分钟内自动重启 3 次或更多 | 高；反复重启为中 | 是 |
| 备份故障（Backup problem，`backup_problem`） | [备份检查](../host-inventory.md#backups)发现备份缺失、太旧、为空，或者比之前小很多 | 高；变小为中 | 是 |
| 内存耗尽（Out of memory，`oom_kill`） | Linux 主机的内核因为内存不足[结束了一个进程](hosts.md#用量) | 中 | 是 |
| 主机上的新内容（New on a host，`item_new`） | 采集时发现了新的[自启动项、容器或端口](../host-inventory.md#changes) | 中 | 否 |
| 受监控的文件有变化（Watched file changed，`file_changed`） | 严重程度为高或以上的[受监控的文件](../host-inventory.md#file-integrity)变了，而且变化后的内容不是软件包自带的 | 与文件相同 | 是 |

有四条默认关闭，原因是：能从互联网访问的主机整天都有登录失败；笔记本和夜里关机的机器每天都会离线；
磁盘用到多少算满，每台主机不一样；而每次部署都会带来新的东西。

`host_health`、`service_failed` 和 `backup_problem` 为每个出故障的对象各发一条告警：两个 RAID 各缺一块盘，就是两条；
一次采集发现超过 10 个新故障时，合成一条。对象恢复正常，或者有人在 *Inventory → Problems* 里把故障标记为预期内，告警就结束。
规则开启时或主机第一次采集时已有的故障不告警；只有新的备份检查在第一次运行时就可能告警。主机无法读取时，它的告警保持不变。

`item_new` 的告警标题会原样包含主机上的名字和路径。所以，如果文件名或容器名里有密钥，它会被发到这条规则的渠道里。

`usage_high` 可以监控主机的每个磁盘、内存或 CPU，也可以监控程序等待内存的时间占比
（`memory_pressure`，仅 Linux），依据的是[记录下来的用量](hosts.md#用量)。每一项要各加一条规则。
磁盘按每个盘分别告警。规定的时间内，每一条记录都达到或超过上限才会告警；缺少的记录超过五分之一就不告警。
用量降到比上限低 2 个百分点以上时，告警结束，比如上限是 90 %，就要低于 88 %；磁盘不在了，告警也会结束。
主机离线或没有记录期间，告警状态不变。

**等待内存的时间**比内存占用更能说明内存够不够：一台主机的内存用了 90 %，也可能完全正常。
这一项的初始值是 10 %，持续 5 分钟。在一次测试中，内存放得下全部数据的数据库一直是 0 %，内存不够的那个在
11 % 到 23 % 之间。如果内存缺得非常多，这个数字反而可能下降，那次测试里降到了 5 %，因为这时所有程序都在等磁盘。

`oom_kill` 按主机和服务合并，每个服务一条告警，并记录次数。容器里的程序按程序合并：一个程序不断重启，
每次都在新容器里，也只有一条告警，告警里写的是最近的那个容器。24 小时没有再发生，告警就结束。
如果 agent 没有权限读内核日志，就每台主机一条。24 小时内，一台主机最多为 50 个服务和程序告警。
进程被结束 24 小时以后服务端才得知的，或者发生在添加这台主机之前的，不告警。

`item_new` 也可以报告新的程序，不过每次更新都会带来新程序。第一次采集时主机上已有的东西不算新。
一次采集中同一类超过 10 个，合成一条告警。告警会写明新增了什么；变化前后的内容在主机的
[Changes](../host-inventory.md#changes) 里。这种告警不会自己结束，需要你确认。

`file_changed` 每个文件一条告警；一次扫描中变化的文件超过 10 个时，合成一条。变化被接受或者被还原后，告警结束。
告警里只有路径，没有文件内容。如果对 `sudoers` 或 SSH 配置的改动有危险，审计还可能再产生一条告警，说明为什么危险。

### 修改和添加规则

管理员可以修改每条规则的名称、上限、严重程度和适用的主机，也可以添加同类规则，每个项目最多 50 条。
比如给 `env=prod` 的主机加一条离线 5 分钟就告警的规则。内置规则可以关闭，不能删除。

- **主机：** 可以是项目里的全部主机，也可以只包含有某个标签的主机，还可以排除有另一个标签的主机。
  标签是一个键，或者 `key=value`。如果不想让某一台主机告警，给它加上 `alerts=off` 标签，再在规则里排除这个标签。
- **修改规则不影响已有的告警**，即使按新规则它们不会产生。它们照原来的方式结束；用量告警则在用量低于新上限时结束。
- **Preview**（预览）用服务端已有的数据运行规则，不保存任何结果。登录类规则会检查最近 7 天，最多 200,000
  条登录记录，超过时会提示。内存耗尽的规则也检查最近 7 天，每个服务或程序只算一次。对于安全问题和 SSH 密钥，
  它统计现在已有的数量，这些是基线，不会产生告警。
- 每个安全问题有自己的严重程度，所以针对安全问题的规则不能设置严重程度。

### 哪些情况不告警

- **主机的第一次结果只作为基线。** 新主机不会为它本来就有的密钥和安全问题告警，这些内容可以在主机页面和 *Security* 里看到。
  服务端升级到有告警功能的版本时，每台主机也是这样处理。
- **升级后新增的检查不告警。** 服务端或插件开始检查新的内容时，第一次发现的问题会并入基线，否则所有主机会同时告警。
  **如果恰好在这一次采集时真的出现了问题，也不会告警**，只能在 *Security* 里看到。已有的检查因为规则更新而改变评级时，也是这样。
- **规则开启之前发生的事。** 开启规则不会补报旧数据。不过，如果开启时磁盘已经满了，并且在规则规定的时间内一直是满的，就会告警。
- **采集到时已经超过 30 天的登录记录。**
- **主机上已有的问题又多了一处。** 每台主机上的同一个问题只记一条，涉及的各个位置写在证据里。
  比如已经有一个容器以特权模式运行，又多了一个；或者又有一条 cron 任务会下载脚本。这些都还是同一个问题，
  不会再次告警，除非它变得更严重。

如果审计没能读到全部内容，比如读不到某个账号的密钥，那么没读到的部分不算已删除，以后重新读到时也不算新增。
如果一个账号的密钥以前从来没有读到过，第一次读到时会告警："SSH key of bob seen for the first time"。
在一次不完整的结果之后才出现的安全问题也会告警，告警里会注明它可能早就存在。

**如果结果一直不完整，相关安全问题的告警不会自己结束**，处理完以后请手动确认。各个容器运行时分开判断：
一个从来没有响应过的运行时，比如没有容器服务的 `crictl`，不妨碍其他运行时的告警自己结束。只有当一个运行时从有响应变成没有响应时，
此前在它上面发现的问题才会保留，直到它恢复响应。

### 多久会收到告警

数据到达服务端后，大约 10 秒内产生告警。主机离线和用量在一分钟内；内存耗尽还要等 agent 上报，最多再加一分钟。
数据到达时有多旧，取决于[采集频率](../host-inventory.md#scheduled-collection)：

登录、SSH 审计、受监控的文件、网络安全和硬件，在 agent 连接时、手动触发时和每小时各采集一次
（`inventory.access_interval_hours`），所以告警最多可能晚一小时，主机很多时再晚几分钟。
自启动项、容器、凭据文件、更新和 Git 仓库随环境信息每天采集一次（`inventory.schedule_interval_hours`），
所以告警最多可能晚一天。服务每 5 分钟检查一次（`inventory.services_interval_minutes`）。
完整的安全扫描只在有人启动时才运行。

服务端启动后，或者由另一个副本接管后，`host_offline` 会先等 5 分钟，让 agent 重新连接。

### 提前采集

多次失败后登录成功时，重要的是登录之后改了什么。所以服务端会**自动**多采集这台主机的数据：自启动项、容器和命令历史，
先在一两分钟内采集一次，之后每小时一次，而不是每天一次。从最后一次这样的登录算起，24 小时后停止；有人确认了告警也会停止。
告警里会写明采集哪些内容、到什么时候为止。

- 它只读取数据，而且读的都是平时每天也会读的内容。发现的变化在 [Changes](../host-inventory.md#changes) 和
  *Security* 里，也可能产生新的告警，但那些告警不会再触发提前采集。
- 规则适用的每台主机都开启了提前采集。关闭规则就会停止；关闭定时采集也会停止，比如在项目、主机或某类数据的
  [策略](../host-inventory.md#scheduled-collection)里关闭。这时告警里不会列出那一类数据。
- 同时最多有 100 台主机提前采集，优先选登录时间最近的。两次采集至少间隔 5 分钟，所以如果登录之前刚采集过，
  下一次可能要等 5 分钟。它不占用其他主机的采集机会。

除此以外，Platypus 不会因为告警自动做任何事，因为攻击者可以故意触发告警。需要更多自动处理时，
请[使用 webhook](../alert-webhook.md)。

## 在网页界面里

- *Alerts* 默认显示项目中未处理的告警，去掉筛选条件就能看到以前的。点开一行可以看到详情，里面有主机页面的链接。
  Operator 可以确认一条告警，也可以勾选多条一起确认。
- *Alerts → Rules* 显示每条规则监控什么、它的数据多久采集一次、上次告警是什么时候。管理员在这里[修改规则](#修改和添加规则)。
  关闭一条规则会同时结束它的告警，所以会先询问。
- *Alerts → Channels* 由管理员设置告警[发到哪里](#渠道)。如果有渠道的消息发不出去，告警列表上方会出现红色提示，所有人都能看到。
- *Overview* 页面的 *Needs attention* 最上面是未处理的告警。

## 告警的状态

| 状态 | 含义 |
|---|---|
| `open` | 还没有人处理 |
| `acknowledged` | 有人确认过；会记录是谁、什么时候 |
| `resolved` | 自己结束了，或者规则被关闭，或者主机被归档或删除；会记录原因 |

- 主机恢复在线、用量回到上限以下、一天内没有再出现内存耗尽、之后的结果里不再有那个安全问题时，对应的告警自己结束。
  已确认的告警在此之前不再提醒，除非安全问题变得更严重。
- 新密钥和登录是已经发生的事，所以这类告警会一直保留到有人确认，密钥被删除后也一样：入侵者也可能删掉它。
- 同样的事情再次发生时，原来那条告警的次数加一。如果在告警结束后一小时内再次发生，会重新打开那条告警。
  所以一台反复上线离线的主机只有一条告警，带有次数。
- 告警里不会出现命令、环境变量的值、安全问题的证据、密钥注释，也不会出现登录失败时输入的用户名，因为那可能是密码。

告警永久保留。`alerts.retention_days`（Admin → Settings，默认 0）可以在指定天数后删除已经处理完的告警，
包括已结束的，以及已确认的密钥和登录告警。相关消息的发送记录也会一起删除。

## 渠道

管理员可以把告警发到 Slack、飞书 / Lark、Telegram、企业微信、钉钉或 Discord，也可以推送到手机、发邮件，或者发给自己的服务。
先在 *Alerts → Channels* 里添加渠道，发一条测试消息，然后在需要的规则里选择它。
**规则里没有选择渠道，就不会发送任何消息。** 在选择之前产生的告警也不会补发，除非它们重新打开。
一个项目最多有 20 个渠道。

![一个项目的渠道：Slack；一个接收 JSON 的服务，最近一条消息失败，返回 HTTP 503；还有一个已关闭的飞书机器人](../screenshots/alert-channels.png)

（[手机上的样子](../screenshots/alert-channels-phone.png)）

**消息里有主机名、账号、IP 地址和密钥指纹**，和告警里一样。告警里不显示的内容，消息里也没有。

### 发送哪些消息

- 告警产生时发一次，结束时再发一次。
- **告警结束满 10 分钟，才发送“已结束”。** 如果在此期间又重新打开，就什么也不发，所以反复上线离线的主机不会刷屏。
  如果在那之后重新打开，会作为重新打开的告警再发一次。*Alerts* 里的状态是即时的。
- 如果接收方出过故障，消息到得晚，而告警那时已经结束，消息里会写明。
- 确认告警不发送消息。
- 每个渠道 30 秒内最多发一条消息，包含上一条之后发生的所有事情。一条消息最多列出 50 条告警，并且总会写明总数，
  比如 "1200 new alerts"。聊天软件限制消息长度，所以可能列得更少，这时结尾会写明还有多少条。
- 因为网络问题、超时（10 秒）或状态码 408、429、5xx 没有送达的消息，会在大约 12 小时内尝试 8 次。
  对方返回其他状态码时直接算失败，重定向也算。告警详情里能看到每条消息有没有送达，管理员可以在那里重发失败的消息。
- 如果服务端恰好在发送时停止，同一条消息可能到达两次。JSON 消息带有 id，可以用来去重。
- 关闭渠道后，还没有发出的消息会作废。删除渠道时，发送记录也会一起删除。

### 主机上线和离线

渠道也可以在主机上线或离线时发消息：在渠道里打开 *Tell when a host goes online or offline*。每个渠道默认都是关闭的。
它不需要规则，对项目里所有已批准的主机生效。

- 主机一分钟没有联系服务端，就通知离线；上线几秒内就通知。如果主机离线的规则也发到同一个渠道，
  一次离线会通知两次：先马上通知，等离线时间达到规则规定的分钟数，再作为告警通知。
- 上线和离线的通知与渠道的告警合在同一条消息里，发送频率和重试次数也一样。一条消息最多列出 50 台主机，并写明总数。
- **反复上线离线的主机不会刷屏。** 还在等待发送的通知，会换成主机的最新状态。10 分钟内已经有两条消息提到同一台主机时，
  再有变化要等 10 分钟才发。
- 如果消息到得晚，而主机的状态那时已经变了，消息里会写明。
- 服务端重启后不会重复发送。重启后主机有 5 分钟时间重新连接，之后才会通知离线。
- 渠道的详情里列出了它的消息，失败的可以在那里重发。

另外还有一个[整个服务端共用的机器人](notifications.md)，它通知所有项目的主机，和这里的设置无关。
如果渠道的 URL 和那个机器人相同，就不能打开上线和离线通知，否则每条都会到达两次。
如果只是同一个群里的另一个机器人，服务端识别不出来，仍会通知两次。

### 其他事件

在渠道的 *Tell also when* 下面，可以逐个选择更多事件。默认都是关闭的，每种渠道都可以用。

| 事件 | 什么时候 |
|---|---|
| `host.pending` | 有新主机等待批准 |
| `host.approved` | 主机被批准，不管是有人批准的，还是注册令牌自动批准的 |
| `bulk_task.ended` | 批量任务完成或被取消 |
| `terminal.opened` | 有人在已连接的主机上打开终端 |
| `plugin.installed`、`plugin.upgraded` | 有人把插件发到主机，主机确认安装或升级 |
| `enrollment_token.created` | 有人创建注册令牌或安装命令 |
| `inspection.ended` | [巡检](../inspections.md)的一次运行完成或被放弃。可以在巡检里设置：没有新的失败就不通知 |

- 消息里会写明是谁做的，但不会包含命令、输出、令牌、操作者的 IP 地址，以及他们填写的理由和说明。
  含有 `@` 的用户名可能是邮箱地址，所以会省略，只保留用户的 id。
- 被拒绝或失败的调用只记在活动日志里。
- 一次给很多主机安装插件是一个批量任务，所以通知的是 `bulk_task.ended`。服务端自动装到每台主机上的插件不通知。
- 个人访问令牌属于用户，不属于项目，所以不会通知任何渠道。
- 一条消息最多包含 50 个这类事件。**剩下的在下一条消息里，不会遗漏。**
- 如果服务端崩溃，崩溃前一刻的事件可能丢失，活动日志里也不会有它们的记录。
- 要给渠道添加事件，还需要 `activity:read` 权限；`enrollment_token.created` 需要的是 `hosts:enroll`，
  `inspection.ended` 需要的是 `inventory:read`。

### 种类

| 种类 | |
|---|---|
| Slack（`slack`） | 向 incoming webhook 发送 `{"text": "..."}`。以前用这种方式发到 Discord 的渠道仍然可以使用 |
| 飞书 / Lark（`feishu`） | 通过自定义机器人发送卡片。如果机器人开启了签名校验，在渠道的签名密钥里填写它的密钥。它不是[整个服务端共用的机器人](notifications.md) |
| Telegram（`telegram`） | 由你自己的机器人发消息，见 [Telegram](#telegram) |
| 企业微信（`wecom`） | 通过群机器人的 webhook URL 发送文本。企业微信最多接收 2 KB，所以长列表会被截短，消息里会写明省略了多少条 |
| 钉钉（`dingtalk`） | 通过群机器人的 webhook URL 发送文本，见[钉钉](#钉钉) |
| Discord（`discord`） | 通过 Discord 频道的 webhook 发消息，不会 @ 任何人 |
| ntfy、Gotify、Bark（`ntfy`、`gotify`、`bark`） | 推送到手机，见[手机推送](#手机推送) |
| 邮件（`email`） | 最多发给 10 个人，见[邮件](#邮件) |
| JSON（`json`） | 用 POST 发送下面的 JSON |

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

告警里还可能有 `detail`；已经结束的告警还有 `resolved_at` 和 `resolved_reason`。测试消息里是
`"event": "test"`，没有告警。`total` 可能大于列表中的条数。链接使用 `--web-url`。

主机上线和离线的消息带有 `hosts_online`、`hosts_offline` 和 `hosts`。如果同时有告警，也在同一条消息里；
没有告警时，`event` 是 `hosts`：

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

`since` 是离线主机最后一次联系服务端的时间。如果发送时主机的状态已经变了，还会有 `changed_at`。

[其他事件](#其他事件)在 `events` 里，同一条消息里也可能有告警和主机。只有其他事件时，消息的 `event` 是 `events`。
所以要判断消息里有什么，请看各个列表，不要只看 `event`：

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

| 字段 | 出现在 |
|---|---|
| `actor` | 所有事件。`type` 是 `user`（使用访问令牌时也是）、`agent` 或 `system`；可能没有 `name` |
| `host`（`id`、`name`） | `host.*`、`terminal.opened`、`plugin.*`。如果主机在此期间被删除，就没有这个字段 |
| `conflict` | `host.pending`，值为 `true` 表示这台主机看起来和已有的某台是同一台 |
| `automatic` | `host.approved`，值为 `true` 表示由令牌自动批准 |
| `task` | `bulk_task.ended`。`result` 是 `succeeded`（全部主机成功）、`partial`（部分成功）、`failed`（全部失败）或 `cancelled`；`hosts` 是各种状态的主机数 |
| `plugin`（`id`、`version`、`from_version`） | `plugin.*` |
| `token`（`id`、`type`） | `enrollment_token.created`。`type` 是 `enrollment_token` 或 `install_command` |
| `inspection`（`id`、`run_id`、`name`、`result`、`hosts`、`hosts_failed`、`newly_failed`、`fixed`） | `inspection.ended`。`result` 是 `finished`；如果没等到最后一台主机完成就放弃了，则是 `failed`。`newly_failed` 和 `fixed` 是和上一次运行相比，新失败和已修复的检查数，每台主机上的每个检查项算一个 |

**遇到不认识的字段和事件，请忽略：以后随时可能增加。** 只有删除字段或改变字段含义时，`version` 才会增加。

**一条消息可能到达两次**，比如第一次发送的响应丢失了。请记住处理过的消息的 `delivery_id`（也在
`X-Platypus-Delivery` 里），至少保留一天，再次收到时跳过。每个事件也有自己的 `id`，不管重试多少次、发到哪个渠道，都不变。

每个请求都带有 `X-Platypus-Timestamp`（Unix 时间，单位为秒）和 `X-Platypus-Delivery`，后者的值就是
`delivery_id`，重试时不变。设置了签名密钥时还有 `X-Platypus-Signature`：内容是 `sha256=` 加上十六进制的
HMAC-SHA256，计算对象是时间戳、一个点和原始请求体。用 Python 验证：

```python
expected = "sha256=" + hmac.new(key, timestamp.encode() + b"." + body, "sha256").hexdigest()
ok = hmac.compare_digest(expected, signature) and abs(time.time() - int(timestamp)) < 300
```

[用 webhook 处理告警](../alert-webhook.md)里有一个完整的程序，它接收这些消息并调用 API。

### Telegram

1. 在 Telegram 里向 @BotFather 发送 `/newbot`，它会回复新机器人的令牌。
2. 把机器人加入群组，或者作为管理员加入频道。如果想自己直接收消息，就向机器人发送 `/start`。
3. 对于公开的群组或频道，chat id 就是它的 `@name`。其他情况下，先在群里发一条以 `/` 开头的消息，再打开
   `https://api.telegram.org/bot<token>/getUpdates`：chat id 是 `chat` 下面 `id` 的数字，群组的是负数。
4. 如果群组开启了话题，topic id 是话题内消息链接里的倒数第二个数字。

令牌加密保存。Telegram 的请求地址里包含令牌，但它不会出现在 Platypus 的日志、错误或响应里。
拿到令牌的人就能控制这个机器人，所以请专门为此创建一个机器人。

来自主机的名字原样显示在代码块里，Telegram 不会把它们变成链接或 @。如果 Telegram 要求暂停发送，
在暂停结束之前，这个渠道不会发送任何消息。其他接收方返回 429 或 503 并带有 `Retry-After` 时也是这样，最长等一天。

如果访问不了 Telegram，服务端的运维人员可以设置[代理](#通过代理发送)，也可以用
`--telegram-api-url http://telegram-bot-api:8081` 指定自己搭建的 Bot API 服务器。
服务端会直接连接那台服务器，它可以在内网，并且会收到所有项目的机器人令牌。

### 钉钉

钉钉群的自定义机器人要求选择一种安全设置。请选择“加签”，在渠道的签名密钥里填写它给出的、以 `SEC` 开头的密钥。另外两种也可以用：

- “自定义关键词”：填写 `Platypus`，因为每条消息都以它开头。不填它，钉钉会拒收消息。
- “IP地址”：填写服务端的公网地址；如果使用[代理](#通过代理发送)，填写代理的公网地址。

钉钉和企业微信的每个机器人一分钟最多接收 20 条消息。一个渠道每分钟最多发两条，所以最多十个渠道可以共用一个机器人。
超过限制后，钉钉在十分钟内拒收所有消息；渠道会等这段时间过去，再发送这些告警。发送出错时会显示对方返回的错误码。

### 手机推送

这三种都可以自己搭建。如果服务器在内网，要先由服务端的运维人员允许它的地址，见[地址](#地址)。点击推送会打开告警页面。

| 种类 | 设置 |
|---|---|
| ntfy | 不含主题的服务器地址（`https://ntfy.sh`）、主题；如果服务器需要，再填访问令牌 |
| Gotify | 服务器地址，以及应用（application）的令牌，不是客户端（client）的 |
| Bark | 服务器地址（`https://api.day.app`），以及 App 里的设备 key |

**公共 ntfy 服务器上的主题，任何知道名字的人都能读**，而消息里有主机名、账号和 IP 地址。请使用很长的随机名字，
最好用自己搭建的、需要令牌的服务器。主题名加密保存，之后不再显示。

推送的紧急程度由消息里最严重的新告警决定：

| 严重程度 | ntfy | Gotify | Bark |
|---|---|---|---|
| 严重 | 5 | 10 | `critical`：手机静音时也会响 |
| 高 | 4 | 8 | `timeSensitive`：专注模式下也会显示 |
| 中，以及主机离线 | 3 | 5 | `active` |
| 低、已结束的告警，以及主机上线 | 2 | 2 | `passive`：只出现在列表里 |

### 邮件

邮件服务器由服务端的运维人员设置；没有设置时，不能使用这种渠道。项目管理员只需要填写收件人。

| 设置 | 含义 |
|---|---|
| `--smtp-address` | 主机和端口，比如 `mail.example.com:587` |
| `--smtp-tls` | `starttls`（默认）、`implicit`（从一开始就使用 TLS，通常是 465 端口）或 `none` |
| `--smtp-username`、`--smtp-password` 或 `--smtp-password-file` | 账号，邮件服务器需要时才填 |
| `--smtp-from` | 发件人，比如 `Platypus <alerts@example.com>` |
| `--smtp-hourly-limit` | 一个项目每小时最多发多少封邮件，默认 200 |

服务端总会检查邮件服务器的证书；使用 `starttls` 时，如果邮件服务器不支持 STARTTLS，就不会向它发邮件。
`none` 用于同一网络里的中继服务器：邮件在途中能被读到，所以不能和账号一起使用，服务端启动时也会在日志里给出警告。
服务端总是直接连接邮件服务器，设置了 `--alert-channel-proxy` 也一样。

- **延迟。** 一个渠道每 5 分钟最多发一封邮件，所以如果刚发过一封，下一条告警最多要等 5 分钟。这期间发生的事情合在一封邮件里。
- **每小时的限额。** 每个收件人算一封，测试邮件也算，每到整点重新计数。达到限额后，渠道上会显示从什么时候起暂停、什么时候恢复。
  告警不会丢失，会在下一封邮件里发出，邮件里会注明它发晚了。
- **收件人**能看到彼此的地址，添加时也不需要他们确认。每封邮件的结尾写明来自哪个渠道和项目，活动日志会记录添加和删除了哪些地址。
  如果邮件服务器拒收其中一部分，其他人仍会收到邮件，渠道上会显示谁没有收到。
- **邮件会话。** 告警结束的邮件会引用告警产生时的那些邮件，所以邮件软件会把它们显示在一起。Gmail 可能分开显示，因为它们的主题不同。

### 地址

URL 由项目管理员填写，而请求从服务端所在的网络发出。所以 URL 必须是 `https://`，并且指向公网地址。
环回地址、私有地址、链路本地地址（云主机的元数据服务）和保留地址都会被拒绝，保存渠道时检查一次，每次发消息时再检查一次。

如果接收方在你自己的网络里，由服务端的运维人员用 `--allow-internal-address 10.0.5.20` 允许它的地址
（也可以是一个网段，`10.0.5.0/24`；环境变量是 `PLATYPUS_ALLOW_INTERNAL_ADDRESS`）。只有这些地址可以用 `http://`。
允许以后，任何项目里能管理告警的人都能让服务端向它发请求，所以请只允许接收方的地址，不要允许整个网络。

### 通过代理发送

服务端直接连接接收方，不使用 `HTTPS_PROXY`，因为经过代理时，它看不到实际连接的地址，也就无法检查。
如果服务端只能通过代理访问互联网，由运维人员专门为渠道设置一个代理：

```bash
# for all channels
PLATYPUS_ALERT_CHANNEL_PROXY=socks5://10.0.0.5:1080
# for one kind; several are separated by commas
PLATYPUS_ALERT_CHANNEL_PROXY=slack=http://user:password@proxy.example.com:3128
```

第一种写法用于所有渠道；第二种只用于一种渠道，多种之间用逗号分隔。可以使用 `http://`、`https://` 和 `socks5://`，
也可以用 `--alert-channel-proxy-file` 从文件读取。设置了代理的渠道这样连接：

| 接收方 | |
|---|---|
| 渠道对应服务的主机名：`hooks.slack.com`、`hooks.slack-gov.com`、`open.feishu.cn`、`open.larksuite.com`（飞书 / Lark）、`api.telegram.org`、`qyapi.weixin.qq.com`（企业微信）、`oapi.dingtalk.com`、`discord.com`、`ntfy.sh`、`api.day.app`（Bark） | 通过代理 |
| `--allow-internal-address` 里的主机名，比如 `chat.example.com`。必须写完整，不能用通配符 | 通过代理 |
| `--allow-internal-address` 里的地址，或者只解析到这些地址的域名 | 直接连接 |
| 其他所有地址，包括运维人员没有列出的、互联网上的 JSON 接收方 | 拒绝 |

- 通过代理时只使用 `https://`，而且证书必须对该域名有效。所以项目管理员不能借代理访问内网地址。
- **如果代理会解开 TLS，而服务端又信任它的证书颁发机构，它就能看到消息内容和 URL 里的密钥。**
- 代理出故障时，消息会稍后重试，不会改成直接发送。
- 没有设置代理时，`--allow-internal-address` 里的主机名不起作用，启动时的日志会说明这一点：这时请改填地址。

渠道的设置，比如 URL 和签名密钥，都加密保存。谁也不能再读出来，日志里也没有；界面只显示 URL 的主机名、chat id 或邮件的收件人。

## 权限

| 权限 | 可以做什么 | 哪些角色有 |
|---|---|---|
| `hosts:read` | 查看告警和规则 | Viewer、Operator、Admin |
| `alerts:ack` | 确认告警 | Operator、Admin |
| `alerts:manage` | 修改规则和渠道、发送测试消息、重发失败的消息 | Admin |

每个人只能看到自己有权读取数据来源的那几类告警。`ssh_key_added`、`host_health`、`service_failed`、
`backup_problem`、`item_new` 和 `file_changed` 需要 `inventory:read`，两条登录规则需要 `inventory:history`。
其他告警和规则不会出现在列表和计数里，直接访问返回 404。
能看到一条规则或告警的人，也能看到它发到哪些渠道（只有名称），以及有多少个渠道发送失败。
确认告警、修改规则和渠道、发送测试和重发消息，都会记入活动日志。

## API

都在 `/api/v1/projects/{pid}` 下面。列表分页返回（`limit` 默认 50，最大 200，配合 `cursor`）。

| 路由 | |
|---|---|
| `GET /alerts` | 最近发生的在前。筛选条件：`state`、`severity`、`kind`（可以有多个，用逗号分隔）、`host_id`、`rule_id`、`seen_from_ms`、`seen_before_ms` |
| `GET /alerts/{id}` | 还包括 `deliveries`：每个渠道已经发送或将要发送什么，以及是否送达。只有最近 50 条；`deliveries_total` 是总数 |
| `GET /alerts/summary` | 按严重程度统计未处理的告警，以及 `failing_channels` |
| `POST /alerts/acknowledge` | `{"ids": [...]}`，1 到 200 个，要么全部成功，要么全部不变 |
| `GET /alert_rules` | 还包括 `collection_interval_sec`：登录和 SSH 审计每隔多少秒采集一次，0 表示没有开启定时采集 |
| `POST /alert_rules` | 必须有 `kind`；可选 `name`、`enabled`、`severity`、`params`（`failures`、`window_min`、`min_severity`、`offline_min`、`metric`、`limit_percent`、`high_min`、`items`）、`scope`（`tag`、`not_tag`）和 `channel_ids`。没有填的与同类内置规则相同 |
| `PATCH /alert_rules/{id}` | 除 `kind` 外，字段相同。`params` 和 `scope` 会整个替换。关闭规则会结束它的告警 |
| `DELETE /alert_rules/{id}` | 不能删除内置规则。它的告警会结束，但仍留在列表里 |
| `POST /alert_rules/preview` | `kind`、`params` 和 `scope`：返回规则现在能找到什么 |
| `GET /alert_channels` | 包括已保存的设置的名称，不包括值。`server_bot` 表示是否有整个服务端共用的机器人，`unavailable` 列出服务端不能发送的种类和原因 |
| `POST /alert_channels` | `kind`、`name`、`settings`（`url`，有些种类还有 `signing_key`；Telegram 是 `bot_token`、`chat_id` 和可选的 `topic_id`；ntfy 还有 `topic` 和可选的 `token`；Gotify 还有 `token`；Bark 还有 `device_key`；邮件是 `recipients`），以及可选的 `enabled`、`host_events` 和 `events`（[这些事件](#其他事件)的列表） |
| `PATCH /alert_channels/{id}` | 除 `kind` 外，字段相同。没有填的设置保持不变，填空值则删除 |
| `DELETE /alert_channels/{id}` | 它的消息记录也会一起删除 |
| `GET /alert_channels/{id}/deliveries` | 消息列表，最新的在前，包括每条消息有多少告警、主机和其他事件，以及是否送达 |
| `POST /alert_channels/{id}/test` | 发送一条测试消息并等待结果：`ok`、`error` |
| `POST /alert_deliveries/{id}/retry` | 重发一条失败的消息 |

项目的告警或规则有变化时，WebSocket `/notify` 会发送带有 `project_id` 的 `alerts_changed`。
规则每 10 秒检查一轮，每轮最多发一次；另外，每个做了修改的请求发一次。

在 [MCP](mcp.md#工具) 里可以用 `list_alerts`、`get_alert` 和 `list_alert_rules`，它们都是只读的。渠道不能通过 MCP 管理。

内部实现见[设计文档](../design/alerts.md)。
