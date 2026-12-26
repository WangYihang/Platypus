# 巡检

巡检是一组检查项，有自己的名称，用来检查项目中的一部分主机（#470）。每次运行都会保存每台主机上每个检查项的结果，
因此可以查看主机在过去某个时间（例如三月份）的状况，以及与上一次运行相比新出现的问题。
[告警](alerts.md)则是在单个事件发生时通知你。

巡检在 **安全 → 巡检** 中，也可以通过 [API](#api) 使用。新建的巡检默认包含所有检查项，只有两个除外：
`allowed_ports` 需要先填写端口列表，`changed_files` 需要先执行过文件检查。点击 **立即运行** 会开始一次运行，并打开它的页面。
页面上有每个检查项各种结果的主机数，点击数字即可筛选下面的结果。**导出 CSV** 会导出所有符合筛选条件的结果。

运行时只看服务端已经保存的数据，不采集任何内容，也不向主机请求。所以离线的主机也会检查，整个过程只要几秒钟。
检查的范围是已批准、没有归档的主机：可以是全部，也可以只包含或排除带有某个[标签](hosts.md#备注和标签)的主机，和告警规则一样。

## 结果

| 结果 | 含义 |
|---|---|
| `passed` | 数据未过期且完整，未发现问题 |
| `failed` | 发现的问题达到或超过检查项设定的严重程度，或者超过了上限 |
| `warning` | 只有低于这个严重程度的问题 |
| `unknown` | 根据现有数据无法判断。原因是下面之一：从未采集过、数据早于 `max_age_hours`、上次采集不完整。**这不等于通过** |
| `not_applicable` | 主机的操作系统上没有采集这项数据的程序 |

即使数据过旧或不完整，已发现的问题仍然有效：该主机的结果为未通过，旁边注明数据的情况。
每个结果保留前 5 个问题，并写明一共有多少个；证据和处理方法在主机的页面上。

## 检查项

| 检查项 | 未通过的条件 | 参数 |
|---|---|---|
| `ssh_logins` | 可以用 root 登录、用密码登录或用空密码登录 | `severity` |
| `ssh_keys` | SSH 密钥强度弱、没有限制、多处共用或保护不当 | `severity` |
| `ssh_server` | SSH 审计发现的其他问题，例如弱加密算法 | `severity` |
| `sudo` | sudo 规则不需要密码，或对所有人生效 | `severity` |
| `persistence` | 自启动项的其他问题 | `severity` |
| `containers` | 容器的问题，例如以特权模式运行 | `severity` |
| `credential_files` | 其他用户可以读写的凭据文件 | `severity` |
| `exposed_services` | 外部可以访问的数据库和明文服务，没有防火墙 | `severity` |
| `certificates` | 证书已过期、即将过期或强度弱 | `severity` |
| `allowed_ports` | 有外部可以访问、但不在 `ports` 中的端口 | `ports`，例如 `22`、`8000-8100`、`53/udp` |
| `disk` | 最近一次测量时，有文件系统的使用率达到或超过 `percent` | `percent`，默认 90 |
| `hardware` | 硬件和内核的问题，例如 RAID 降级或内存错误 | `severity` |
| `updates` | 有未安装的安全更新、软件包列表过旧，或更新后需要重启 | `severity` |
| `package_sources` | 软件源不验证软件包的发布者、root 以外的用户可以修改，或者使用明文 HTTP | `severity` |
| `changed_files` | 程序或库与其软件包中的内容不一致 | `severity` |

`severity` 不填时是 `medium`。每个检查项还可以设置 `max_age_hours`，默认 48；`changed_files` 默认 720（30 天）。

只有确定没有待安装的安全更新时，`updates` 才算通过。下面这些情况的结果是 `unknown`：软件包管理器不说明哪些更新修复安全漏洞（pacman）；
其他软件源有待安装的更新，但未标明是否为安全更新；无法得知软件包列表的更新时间。该检查项不查询已知漏洞（CVE）。
无法判断是否需要重启时（例如在容器中），不视为问题。

`changed_files` 依据的是上一次[检查文件](inventory/software.md#被改动的程序和库)的结果，而文件检查只能在主机页面上手动启动。
数据的时间以文件检查的时间为准，而非采集的时间。从未检查、上次检查时间过早，或当时有部分程序无法读取时，结果均为 `unknown`。

**不包括：** 没有违反任何规则的自启动项变化、内核设置、SUID 文件，以及 Git 仓库的安全问题。

## 与上次运行相比

每个结果都有 `change`，说明和上一次完成的运行相比有什么变化：`newly_failed`、`still_failing`、`fixed`、`no_longer_known`；
如果那次运行没有这个检查项或这台主机，则是 `first`。运行的页面还会列出上次有、这次没有的检查项和主机，主机最多列 20 台。

每次运行都保留当时的检查项、参数和主机。修改巡检不会改变以前的结果。

## 定时运行

设置了 `schedule`，巡检就会自动运行；没有设置时只能手动运行。

| 字段 | |
|---|---|
| `every` | `day` 或 `week` |
| `weekday` | `every` 是 `week` 时填写：`monday` 到 `sunday` |
| `at` | 一天中的时间，例如 `03:00` |
| `time_zone` | 时区名称，例如 `Europe/Berlin`；留空则为 `UTC` |

- 要关闭定时运行，请发送 `"schedule": {}`。`next_run_at_ms` 是下次运行的时间。
- 服务端停机期间错过的运行，无论次数多少，之后只补运行一次。
- 到了下次运行的时间，如果上一次还没有结束，就跳过这一次。
- 切换夏令时的那天，如果设定的时间不存在，就按调整的时长顺延；如果出现两次，只运行一次。
- 运行时不会让主机重新采集，使用上一次采集的数据。如果设置了夜间采集，建议将巡检安排在采集之后。

## 通知渠道

巡检结束时可以通知[渠道](alerts.md#其他事件)（`inspection.ended`）。消息中有检查了多少台主机、多少台未通过，以及新增未通过和已修复的检查数，没有主机名。
设置 `"only_new_failures": true` 后，只有下面两种情况才通知：

- 有新的未通过：上次运行时通过了，或者上次没有检查；
- 本次运行已中止。

## 权限

| 操作 | 需要的权限 |
|---|---|
| 查看巡检、运行和结果 | `hosts:read`；`allowed_ports`、`hardware`、`updates`、`package_sources` 和 `changed_files` 还需要 `inventory:read` |
| 开始一次运行 | `hosts:scan` |
| 创建、修改和删除 | `alerts:manage`，以及查看其中每个检查项的结果所需的权限 |

你无权查看的检查项不会出现在运行和结果中，`hidden_checks` 是它们的数量。以上操作都会记入活动日志。

## 运行记录的保留时间

默认永久保留，可在 *管理 → 服务端设置 → 巡检运行保留时间*（`inspections.retention_days`）中修改。
每次运行，每台主机存一行，每个没有通过的检查项再存一行：1,000 台主机每天运行一次，每台有两个这样的检查项，一年大约增加 110 万行。
删除巡检会同时删除它的所有运行。一个项目最多有 20 个巡检。

## API

所有路径均以 `/api/v1/projects/{project_id}` 开头，完整说明见 [swagger.yaml](../swagger.yaml)：

| 请求 | |
|---|---|
| `GET /inspections` | 包括每个巡检的上一次运行 |
| `POST /inspections` | `name`、`checks`，以及可选的 `scope`（`tag`、`not_tag`）、`schedule` 和 `only_new_failures` |
| `PATCH /inspections/{id}` | 字段相同。`checks`、`scope` 和 `schedule` 会整个替换 |
| `DELETE /inspections/{id}` | 连同它的运行一起删除 |
| `POST /inspections/{id}/run` | 开始一次运行，频率限制和采集相同。已经有一次正在运行时返回 409 |
| `GET /inspections/{id}/runs` | 最新的在前，包括每种结果的主机数 |
| `GET /inspection_runs/{id}` | 一次运行，以及上次有、这次没有的内容 |
| `GET /inspection_runs/{id}/results` | 按主机和检查项列出；可以按 `result`、`check`、`change`、`host_id` 和 `q`（主机名）筛选 |
| `GET /inspection_runs/{id}/results/export` | 所有符合条件的结果，CSV 格式，保留的每个问题一行 |

```sh
api -X POST "$SERVER/api/v1/projects/$PROJECT/inspections" -d '{
  "name": "Baseline",
  "checks": [{"check": "ssh_logins"}, {"check": "sudo", "severity": "high"},
             {"check": "allowed_ports", "ports": ["22", "443"]}, {"check": "disk"}]}'
```

`api` 是[使用 REST API](api.md#第一次调用) 中定义的函数。

巡检有修改、运行开始或结束时，`/notify` 这个 WebSocket 会发送 `inspections_changed`，其中带有 `project_id`。

通过 [MCP](mcp.md#工具) 可以使用 `list_inspections`、`list_inspection_runs` 和 `list_inspection_results`，都是只读的。

内部实现见[设计文档](../design/inspections.md)。
