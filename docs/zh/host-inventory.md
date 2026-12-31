# 主机资产

Platypus 采集每台 Linux 主机的信息并保存在服务端，因此主机离线时也可以查看。agent 连接时、[按计划](#定时采集)，
以及你点击 *立即采集* 时，都会采集。

| 内容 | 主机页面上的视图 | 采集频率 |
|---|---|---|
| <a id="what-is-collected"></a>进程和文件中的[环境变量](inventory/environment.md#环境变量) | 系统 → 环境变量 | 每天 |
| shell 和其他程序的[命令历史](inventory/environment.md#命令历史) | 日志和插件 → 命令历史 | 每天 |
| <a id="ssh-audit"></a>[SSH](inventory/access.md#ssh-审计)：sshd 的设置，以及可以登录的用户及其密钥 | 安全和网络 → SSH | 每小时 |
| <a id="login-timeline"></a>[登录](inventory/access.md#登录时间线)、登录失败、sudo 和 su | 安全和网络 → 登录记录 | 每小时 |
| <a id="credential-files"></a>[凭据文件](inventory/access.md#凭据文件)：可以读取或修改这些文件的用户 | 安全和网络 → 凭据文件 | 每天 |
| <a id="autostart"></a>[自启动项](inventory/software.md#自启动项)：会自动启动的内容，以及 sudo 允许的操作 | 安全和网络 → 自启动项 | 每天 |
| <a id="containers"></a>[容器](inventory/software.md#容器)和镜像；<a id="what-the-collector-may-run"></a>[采集程序可以执行的命令](inventory/software.md#采集程序可以执行的命令) | 系统 → 容器 | 每天 |
| <a id="updates-and-package-trust"></a>[更新](inventory/software.md#更新和软件包信任)和软件源；<a id="changed-programs-and-libraries"></a>[被改动的程序](inventory/software.md#被改动的程序和库) | 系统 → 更新和软件源 | 每天 |
| 软件包的[已知漏洞](inventory/software.md#已知漏洞)；默认关闭 | 安全和网络 → 漏洞 | 每天 |
| <a id="developer-tools"></a>[开发工具](inventory/software.md#开发工具)和它们的版本 | 系统 → 开发工具 | 每天 |
| <a id="git-repositories"></a>[Git 仓库](inventory/software.md#git-仓库) | 系统 → 代码仓库 | 每天 |
| <a id="network"></a>[网络](inventory/network.md#网络)：开放的端口及其对应的进程 | 安全和网络 → 网络 | 实时读取，不保存 |
| <a id="network-security"></a>[网络安全](inventory/network.md#网络安全)：可被访问的端口、防火墙、DNS、证书 | 安全和网络 → 网络安全 | 每小时 |
| <a id="machines-on-the-networks"></a>[网络中的机器](inventory/network.md#网络中的机器)，哪些没有 agent；默认关闭 | 安全和网络 → 网络邻居 | 每天 |
| <a id="hardware"></a>[硬件](inventory/health.md#硬件)、内核和<a id="disk-health"></a>[磁盘健康](inventory/health.md#磁盘健康) | 系统 → 硬件 | 每小时 |
| <a id="services"></a>失败或不断重启的[服务](inventory/health.md#服务) | 系统 → 服务 | 5 分钟 |
| <a id="backups"></a>[备份](inventory/health.md#备份)是否存在 | 系统 → 备份 | 每小时 |
| <a id="file-integrity"></a>[文件完整性](inventory/changes.md#文件完整性)：重要文件的变化 | 安全和网络 → 文件完整性 | 每小时 |

项目导航的 *主机资产* 中，有所有主机的[搜索和导出](#跨主机搜索和导出)、[漏洞](inventory/software.md#已知漏洞)、<a id="problems"></a>[故障](inventory/health.md#故障)、
<a id="comparing-hosts"></a>[对比](inventory/changes.md#对比主机)、文件变化和网络中的机器。
<a id="changes"></a>[变化](inventory/changes.md#变化)列出两次采集之间新增、消失或改变的内容。

## 前提条件

- **Linux。** 环境变量和命令历史还有 [macOS 和 Windows](inventory/environment.md#macos-和-windows) 的采集程序，需要你自己安装。[更新](inventory/software.md#windows-的更新)也支持 Windows。
- **root。** 采集程序通过 agent 读取。agent 不以 root 运行时，只能读取运行 agent 的用户有权读取的内容。
- **较新的 agent。** 版本过低的 agent 无法获得采集程序；视图中会给出提示，并提供 *升级* 按钮。

## 权限

| 权限 | 允许的操作 | 拥有该权限的内置角色 |
|---|---|---|
| `inventory:read` | 打开除命令历史和登录记录以外的所有视图，值、命令和序列号已脱敏；还有变化、故障、网络中的机器和对比，以及搜索环境变量和 SSH 密钥 | Viewer、Operator、Admin |
| `inventory:secrets` | 查看脱敏的内容：环境变量的值；SSH 审计、自启动项和容器中的命令；序列号、内核模块参数和内核命令行；[登录失败记录中可能是密码的用户名](inventory/access.md#可能是密码的用户名) | Operator、Admin |
| `inventory:history` | 查看和搜索命令历史、登录记录 | Operator、Admin |
| `inventory:refresh` | *立即采集* | Operator、Admin |
| `inventory:accept` | 接受[受监控的文件的变化](inventory/changes.md#文件完整性)；把[故障](inventory/health.md#故障)和[漏洞](inventory/software.md#已知漏洞)标记为预期内 | Operator、Admin |
| `inventory:policy` | 修改策略、监控哪些文件，以及[备份检查](inventory/health.md#备份) | Admin |

*网络* 视图、对比中的 *立即读取*，以及内核的日志，需要 `rpc:invoke`。查看受监控的文件的内容需要 `files:read`。
所有权限见[权限和角色](permissions.md)。

## 策略

策略在项目的 *设置 → 数据采集* 中。主机可以有自己的策略，用 [API](api.md) 设置
（`PUT /api/v1/projects/{pid}/hosts/{hid}/inventory/policy`；`{"inherit": true}` 会删除它）。

- **`full`**（默认）：采集，并向有 `inventory:secrets` 的人显示值。
- **`masked`**：采集，但对所有人脱敏机密信息。变量名符合策略中的模式（不区分大小写；留空则使用内置列表：
  `*TOKEN*`、`*SECRET*`、`*PASSWORD*`、`*_KEY` 等），或值具有机密信息的特征时，视为机密信息：
  私钥，AWS、GitHub、GitLab、Slack 和 Platypus 的令牌，JWT，URL 中的密码。
  命令中的 `NAME=value`、`--flag=value` 和 `--flag value` 按同样的规则脱敏，日志中 JSON 形式的 `"name": "value"` 也一样。
  不含 `_` 的模式也匹配带有 `_` 或 `-` 的名称：`*APIKEY*` 可以匹配 `api_key` 和 `apiKey`。
  内置列表不包括 `author`、`authority`，也不包括值为数字的计数（例如 `max_tokens`），以及值不超过 4 位数字的 `pass`。
- **`disabled`**：不采集，*立即采集* 也不可用，并且不记录[用量](hosts.md#用量)。已经保存的数据仍然可以查看。

读取时才脱敏，所以修改策略对已经保存的数据也有效。

策略也可以只关闭某一类。这时 *立即采集* 仍然可用，只有网络中的机器例外。

## 数据和隐私

- **数据库中有采集到的所有机密信息**，没有脱敏，数据库的备份中也有。请像保护主机的凭据一样保护它们。
- 命令历史、自启动项、容器、sudo 和 sshd 中的命令原样保存，包括其中的密码。
- 不采集的有：私钥、凭据文件的内容、脚本和启动文件的内容、容器的环境变量。
- 名称、注释、路径和命令由主机的用户书写；任何能够连接 sshd 的人都可以发送任意文本作为用户名。请勿将这些内容视为可信。
- 登录记录会反映人员的工作时间和地点，未设置限制时会永久保存。网络中的机器可能是个人的手机。
- 归档主机会保留它的资产，删除主机会一起删除。模式 `disabled` 不删除任何内容。

<a id="audit"></a>每次查看、搜索、导出、采集和修改策略都记入[活动日志](api.md)，名称以 `inventory.` 开头；被拒绝的调用记为 `denied`。
五分钟内相同的查看合成一条，并写明次数。搜索变量值或登录用户时输入的文本不会记录。[AI 客户端](mcp.md)的调用带有 `origin: mcp`。

## 定时采集

| 设置（*管理 → 服务端设置 → 主机资产*） | 默认值 | 采集的内容 |
|---|---|---|
| `inventory.schedule_interval_hours` | 24 | 上表中标为 *每天* 的；`0` 会关闭**所有**类型的定时采集 |
| `inventory.access_interval_hours` | 1 | 标为 *每小时* 的；大多数[告警](alerts.md)以它们为依据；`0` 只关闭这些 |
| `inventory.services_interval_minutes` | 5 | 服务；`0` 只关闭它 |

- 各台主机的采集时间在间隔内分散开，同一分钟内的采集依次开始。离线的主机会跳过。
- 失败后 5 分钟重试，之后重试间隔逐次延长，最长为采集间隔。
- 主机重新连接时，只采集已经超过间隔（设为 `0` 时按默认间隔）的数据。主机重启过、上次采集失败，或者采集用的插件更新过时，会马上采集。
- 很多主机同时连接时，采集会排队：1,000 台主机需要一到四分钟（[性能](performance.md)）。
- 出现[多次失败后登录成功](alerts.md#提前采集)时，会立刻采集这台主机的自启动项、容器和命令历史，之后每小时一次，最多持续一天。

## 跨主机搜索和导出

*主机资产 → 搜索* 可以搜索项目中所有没有归档的主机：环境变量、命令历史、SSH 密钥（按指纹，或按注释的一部分）和登录记录。
输入的文本、日期和 *完全匹配* 要点击 **搜索** 才生效。输入的内容不保存在 URL 中。

- 一次搜索或导出最多返回 10,000 行，还有更多时会说明。可以导出 CSV 或 JSON。CSV 单元格的内容会被电子表格当作公式时，前面会加上 `'`。
- 先脱敏，再搜索：对你脱敏的内容，搜索不到。
- 不能按主机标签搜索，也不支持正则表达式。
- 主机很多时，搜索环境变量请用主机或名称缩小范围。1,000 台主机翻完所有页，SQLite 用了 9 秒，PostgreSQL 用了 31 秒。

## 存储和清理

大多数类型，服务端只保存最近一次采集。命令、登录、变化和文件的版本会持续累积。服务端每小时清理一次：

| 设置（管理 → 服务端设置 → 主机资产） | 默认值 | 删除的内容 |
|---|---|---|
| `inventory.history_retention_days` | 180 | 超过这么多天没有在采集中出现的命令 |
| `inventory.history_max_entries_per_host` | 100000 | 每台主机超过这个数量时，最久没有出现的命令 |
| `inventory.auth_events_retention_days` | 0（关闭） | 超过这么多天的登录事件 |
| `inventory.auth_events_max_per_host` | 0（关闭） | 每台主机超过这个数量时，最旧的登录事件 |
| `inventory.neighbours_retention_days` | 0（关闭） | 超过这么多天没有出现的[网络中的机器](inventory/network.md#网络中的机器)及其地址，已标记的除外；以及主机在同一期限之前采集到的相关内容 |
| `inventory.changes_retention_days` | 180 | 超过这么多天的[变化](inventory/changes.md#变化) |
| `inventory.changes_max_per_host` | 20000 | 每台主机超过这个数量时，最旧的变化 |
| `inventory.file_versions_retention_days` | 0（关闭） | 超过这么多天的[受监控的文件](inventory/changes.md#文件完整性)的版本，已接受的和当前的除外 |
| `inventory.backup_history_retention_days` | 0（关闭） | 超过这么多天的[备份检查](inventory/health.md#备份)结果，每个检查在每台主机上的最后一次除外 |

`0` 表示不限制。每台主机的命令数量上限，要大于它的历史文件中的命令数：仍在文件中的命令，下次采集时会再次出现。
占用了多少空间，见[指标](observability.md#服务端指标) `platypus_inventory_*`。

## 安全问题

大多数视图会显示安全问题，包括严重程度、位置、处理方法，以及可信度（`high`、`medium` 或 `low`）。
它们也在 *安全* 中，新的严重问题可以产生[告警](alerts.md)。硬件、服务和备份与安全无关，在[故障](inventory/health.md#故障)中。

- 只有策略自动采集这一类时，它的安全问题才算在 *安全* 中。
- 采集主机时才检查。升级服务端以后，新的检查项要到下次采集后才会显示结果。
- 位置中从不包含命令。

**没有发现安全问题，不能证明主机没有问题。** 各节均列出了不检查的内容。

## 上限和扩展

点击 *立即采集* 后可以离开页面，采集会继续，视图中显示开始时间。采集期间，同一台主机上不会开始第二次同类采集。如果服务端在此期间重启，请重新点击。
服务端非常繁忙时，采集会[先等待](hosts.md#任务)，之后自动开始，重启后也会继续等待。

一次采集最多两分钟，75 秒以后不再开始新的部分。因为上限而没有采集的内容，会在视图中写明（*未采集到* 或 *不完整*）。

| 类型 | 每次采集最多 |
|---|---|
| 环境变量 | 4,096 个进程，2,048 个文件，16 MiB |
| 命令历史 | 50,000 条；一条命令超过 64 KiB 会截断；超过 4 MiB 的文件会跳过 |
| SSH | 一个账号 2,000 个密钥，一台主机 20,000 个，16 MiB |
| 登录记录 | 每份日志 50,000 个事件；其余的由以后的采集补上 |
| 凭据文件 | 20,000 个；一个账号 500 个；一个目录 1,000 个条目 |
| 自启动项 | 20,000 条；来自一个用户自己文件的 2,000 条 |
| 容器 | 5,000 个容器和 5,000 个镜像；一条命令 10 秒、8 MiB |
| 更新 | 2,000 个更新（总数会全部统计），500 个软件源，500 个密钥，合计 5,000 项 |
| 开发工具 | 20,000 个版本；一个主目录 1,000 个，一个版本管理器 200 个 |
| Git 仓库 | 20,000 个；一个主目录 500 个；一个仓库 20 个远程仓库 |
| 网络安全 | 5,000 项，2,000 个端口，一个文件 50 个 DNS 服务器，一个目录 1,000 个条目，一个文件 256 KiB，50,000 个打开的文件 |
| 受监控的文件 | 2,000 个文件，8 层目录，一个文件 16 MiB，合计 64 MiB |
| 网络邻居 | 一台主机 4,096 个地址，一个项目 10,000 台机器 |

自启动项、容器、凭据文件、网络安全和更新的采集，达到 32 MiB 或 2,000 条警告时也会停止。

查看一页环境变量，占用的内存大约是快照的五倍。对比 10 台达到上限的主机，最多占用 290 MiB；一个服务端同时进行两个对比，
第三个等待 10 秒，之后返回 `503`。

## 故障排查

| 现象 | 处理方法 |
|---|---|
| `409` “… is held back from this agent” | <a id="older-agents"></a>agent 版本过低，不支持该采集程序。升级 agent 后，会自动获得采集程序并开始采集。 |
| `409` 和 `plugin_not_installed` 或 `plugin_disabled` | 不是 Linux 主机，或者采集程序已在主机的 *插件* 中被卸载或停用。在 [macOS 和 Windows](inventory/environment.md#macos-和-windows) 上需要自行安装。 |
| `409` “inventory collection is disabled by policy” | 项目或主机的[策略](#策略)是 `disabled`。 |
| 只有 *立即采集* 才会采集 | 策略关闭了这一类。 |
| `404` “agent not connected” | 主机离线。已经保存的数据仍然可以查看。 |
| 进程或文件很少，或者缺少某个用户的命令历史 | agent 不是以 root 运行，或者文件不在采集程序查找的位置。请看视图中的 *未采集到*。 |
| 不完整 | 达到了某个[上限](#上限和扩展)，或者进程在读取时发生了变化。请重新采集。 |
| *插件缺少权限* | 安装采集程序时没有授予它需要的某个权限，例如通过 API 安装时没有填 `granted_capabilities`。重新安装它并授予权限。 |
| 值已脱敏 | 你没有 `inventory:secrets`，或者策略是 `masked`。 |

## API 和 AI 客户端

<a id="per-host-api"></a>视图和列表都有 [API](api.md) 路由，说明见 [API 参考](https://platypus.overflow.host/zh/docs/api-reference/inventory/)（接口说明为英文）。
<a id="ai-agents-mcp"></a>AI 客户端用 [MCP 工具](mcp.md#工具)读取同样的数据。除非服务端允许，它们得不到机密的值
（[详细说明](mcp.md#环境变量的值和机密信息)）。
