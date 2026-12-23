# AI 客户端（MCP）

服务端在 `/api/v1/mcp` 提供 [Model Context Protocol](https://modelcontextprotocol.io)（MCP）接口，
所以 Claude Code、Claude Desktop、Cursor 等 AI 客户端可以查看你的主机：
列出项目和主机、列出主机的进程、浏览和读取文件、读取[主机资产](../host-inventory.md)采集到的环境变量和命令历史、
查看主机运行哪些插件、有哪些更新待安装。如果你允许，它还可以重新采集主机资产，或者运行命令。

AI 客户端使用一个令牌，以令牌所有者的身份操作。它能做的和这个用户在网页界面里能做的一样，不会更多：
项目角色同样有效，每次调用都会记入活动日志。

## 工具

| 工具 | 作用 | 权限 |
|------|--------------|------------|
| `list_projects` | 你可以访问的项目。 | 已登录 |
| `list_hosts` | 一个项目或你全部项目的主机，包括标签；在线的主机还有[延迟](hosts.md#延迟)（`latency_ms`）。可以按在线状态、文本或标签筛选（`tags`：`key` 或 `key=value`，必须全部符合，见[主机](hosts.md#按标签筛选)）；分页。 | `hosts:read` |
| `get_host` | 一台主机：操作系统、平台、架构、agent 版本、是否在线、最近在线时间。 | `hosts:read` |
| `host_metrics` | 主机一段时间内的[用量](hosts.md#用量)：CPU、内存、swap、负载、网络和磁盘，每个时间段的平均值和最大值；Linux 上还有资源压力、最忙的服务和因内存不足被结束的进程；`since`、`until`（默认一小时），最多返回 `max` 个数据点（默认 500，最大 2000）。没有记录的时间段没有数据点。 | `hosts:read` |
| `get_host_disk_space` | 是什么[占用了主机文件系统的空间](hosts.md#磁盘空间)：不带 `mountpoint` 时列出文件系统和每个上次查找的时间，带上时返回最近一次的结果，每次一层目录（`path`）。它从不启动查找。 | `files:read` |
| `list_processes` | 主机上的进程，最忙的在前（最多 500 个）。 | `hosts:read` |
| `fs_list` | 主机上的一个目录，分页（每页最多 1000 项）。 | `files:read` |
| `fs_read` | 文件的一部分：每次从指定位置读取最多 64 KiB。文本在 `content` 里，二进制数据用 base64 放在 `content_base64` 里；`truncated` 和 `next_offset` 表示后面是否还有。 | `files:read` |
| `exec` | 运行一条命令（不经过 shell），返回退出码和输出，stdout 和 stderr 各最多 64 KiB。超时默认 30 秒，最长 5 分钟。**只有设置了 `--mcp-allow-exec` 才有。** | `hosts:exec` |
| `get_host_annotations` | 主机的备注和标签。备注是用户写的文字，不可信。 | `hosts:read` |
| `get_inventory_status` | 主机的环境、命令历史、SSH 审计、登录事件、自启动项、容器、凭据文件、网络安全、更新、硬件、开发工具、Git 仓库、受监控的文件、服务、备份和网络邻居有没有采集。每一类都有：是否自动采集，最近一次尝试、成功和出错，下次采集的时间，以及采集程序是不是因为 agent 太旧而没有装到主机上。 | `inventory:read` |
| `get_host_environment_summary` | 主机环境快照的概要，不含任何值：采集时间、数量、采集程序的错误，以及最多 `limit` 个进程（pid、用户、名称、可执行文件、最多 256 字节的命令行、变量数）和文件（路径、变量数）。列表默认 100 行，最多 200 行。 | `inventory:read` |
| `list_host_env_variables` | 一台主机的环境变量（先是进程的，然后是文件里的），按 `name` 和 `source` 筛选；分页，每页 100 个，最多 500 个。值会脱敏（见下文），最多 256 字节（`value_truncated`）。 | `inventory:read`（值：`inventory:secrets` 和 `--mcp-allow-secret-values`） |
| `search_environment` | 在一个项目的所有主机里按 `name` 和 `value` 搜索变量；分页，每页 100 个，最多 200 个。值的处理同上。 | `inventory:read` |
| `list_command_history` | 主机的命令历史，最新的在前，按 `user`、`shell`、`query` 筛选；分页，每页 50 条，最多 200 条。命令按主机的策略脱敏，最多 1 KiB（`truncated`）。 | `inventory:history` |
| `search_command_history` | 在一个项目的所有主机里搜索命令历史，也可以按时间；分页，每页 100 条，最多 200 条。处理同上。 | `inventory:history` |
| `get_host_ssh_audit` | 主机的 [SSH 审计](../host-inventory.md#ssh-audit)：安全问题、sshd 配置，以及各个账号和它们的 `~/.ssh`；账号分页，每页 50 个，最多 200 个，其余内容在第一页里。列表最多 200 行（每个账号里 20 行），值最多 1 KiB，用户名最多 64 字节；`cut` 是省略的数量。 | `inventory:read`（命令：`inventory:secrets` 和 `--mcp-allow-secret-values`） |
| `list_host_ssh_keys` | 主机自己的密钥和 authorized keys，按 `kind` 和 `user` 筛选；分页，每页 50 个，最多 200 个。文本长度限制同上（`truncated`），选项的值会脱敏。 | 同上 |
| `search_ssh_keys` | 在一个项目的所有主机里，按 `fingerprint` 或 `comment` 查找一个密钥在哪些地方；两者都不填就列出所有密钥。分页和长度限制同上。 | 同上 |
| `list_auth_events` | 主机的[登录时间线](../host-inventory.md#login-timeline)：登录、登录失败、sudo、su、启动，最新的在前，按 `kind`、`result`、`user`、`remote`、`source`、`since` 和 `until` 筛选；分页，每页 50 条，最多 200 条。第一页的 `coverage` 写明从什么时候起是完整的。用户名最多 64 字节，命令最多 512 字节（`truncated`）；可能是密码的用户名会隐藏（见下文），命令按主机的策略脱敏。 | `inventory:history`（隐藏的用户名：`inventory:secrets` 和 `--mcp-allow-secret-values`） |
| `get_auth_events_summary` | 每天每一类的事件数、登录失败最多的地址和用户名、上次采集时谁登录着、每个用户最近一次登录（最多 100 个），以及数据从什么时候起是完整的。用户名的处理同上。 | 同上 |
| `search_auth_events` | 在一个项目的所有主机里搜索登录事件，也可以按 `host_ids` 和 SSH 密钥的 `fingerprint`；分页、长度限制和隐藏规则同上。 | 同上 |
| `get_host_autostart` | 主机[自启动项](../host-inventory.md#autostart)的概要，不含各个条目：安全问题、每一类有多少条、哪些没能读取。 | `inventory:read` |
| `list_host_autostart` | 主机上会自己启动的程序和 sudo 规则，按 `kinds`、`scope`、`user`、`flag`、`flagged` 和 `query` 筛选；分页，每页 50 条，最多 200 条。文本最多 1 KiB，命令会脱敏；脱敏时 `query` 不搜索命令（`commands_searched`）。 | `inventory:read`（命令：`inventory:secrets` 和 `--mcp-allow-secret-values`） |
| `get_host_containers` | 主机[容器](../host-inventory.md#containers)的概要，不含各个容器和镜像：每个运行时能不能访问，不能时的原因，安全问题、各种状态的数量、哪些没能读取。 | `inventory:read` |
| `list_host_containers` | 主机上的容器，按 `runtime`、`state`、`flag`、`flagged` 和 `query` 筛选；分页，每页 50 个，最多 200 个。命令会脱敏；脱敏时 `query` 不搜索命令（`commands_searched`）。 | `inventory:read`（命令：`inventory:secrets` 和 `--mcp-allow-secret-values`） |
| `list_host_container_images` | 主机上的镜像，包括标签、大小和有多少容器在用，按 `runtime`、`use` 和 `query` 筛选；分页方式相同。 | `inventory:read` |
| `get_host_credential_files` | 主机[凭据文件](../host-inventory.md#credential-files)的概要，不含各个文件：安全问题、每一类有多少个、哪些没能查看。 | `inventory:read` |
| `list_host_credential_files` | 各种工具用来保存凭据的文件：路径、种类、所有者、权限模式、多久没有更新、还有谁能访问，从不包含内容；按 `types`、`user`、`flag`、`flagged` 和 `query` 筛选；分页，每页 50 个，最多 200 个。 | `inventory:read` |
| `get_host_network_security` | 主机[网络安全](../host-inventory.md#network-security)的概要，不含各个条目：安全问题、每一类有多少条、哪些没能查看。 | `inventory:read` |
| `list_host_network_security` | 哪些程序在监听、谁能访问它们，防火墙状态、使用的 DNS 服务器和 TLS 证书；按 `types`、`flag`、`flagged` 和 `query` 筛选；分页，每页 50 条，最多 200 条。 | `inventory:read` |
| `get_host_package_audit` | 主机[更新和软件包信任](../host-inventory.md#updates-and-package-trust)的概要，不含各个条目：安全问题、每一类有多少条、哪些没能查看。 | `inventory:read` |
| `list_host_package_audit` | 有多少更新待安装、这个结果有多旧，每个更新、软件源、受信任的密钥、自动更新，以及是否需要重启；按 `types`、`flag`、`flagged` 和 `query` 筛选；分页，每页 50 条，最多 200 条。 | `inventory:read` |
| `get_host_hardware` | 主机[硬件](../host-inventory.md#hardware)的概要，不含各个部件：健康问题、每一类有多少个、哪些没能读取。 | `inventory:read` |
| `list_host_hardware` | 主机的各个部件：启动信息、处理器、内存、系统、PCI 和 USB 设备、阵列、磁盘及其健康状态（SMART）和内核模块，按 `types`、`flag`、`flagged` 和 `query` 筛选；分页，每页 50 个，最多 200 个。序列号、UUID、模块参数和内核命令行会脱敏。 | `inventory:read`（脱敏的内容：`inventory:secrets` 和 `--mcp-allow-secret-values`） |
| `get_host_services` | 主机上哪些[服务和定时任务](../host-inventory.md#services)失败或反复重启，以及总共有多少个。 | `inventory:read` |
| `list_host_services` | 主机的服务和定时器：状态、上次运行如何结束以及何时结束、上次成功运行的时间、自动重启次数，按 `types`、`flag`、`flagged` 和 `query` 筛选；分页，每页 50 个，最多 200 个。 | `inventory:read` |
| `get_host_backups` | 项目的[备份检查](../host-inventory.md#backups)在这台主机上的结果：正常、有故障，或者没能检查及其原因，以及最新的文件。文件存在不代表能恢复。 | `inventory:read` |
| `list_host_backups` | 一项检查在主机上历次看到的最新文件：路径、大小和时间；分页。 | `inventory:read` |
| `list_backup_checks` | 项目的备份检查，以及处于各种状态的主机数。 | `inventory:read` |
| `list_backup_check_hosts` | 一项检查在各台主机上的结果，有故障的在前，按 `state` 筛选；分页。 | `inventory:read` |
| `get_host_developer_tools` | 主机[开发工具](../host-inventory.md#developer-tools)的概要，不含各个版本：每种工具有多少个、属于谁、哪些没能读取。 | `inventory:read` |
| `list_host_developer_tools` | 语言运行时和工具的每个版本：路径、来源、属于谁、直接输入命令名时用的是不是它，按 `types`、`user` 和 `query` 筛选；分页，每页 50 个，最多 200 个。 | `inventory:read` |
| `get_host_git_repositories` | 主机 [Git 仓库](../host-inventory.md#git-repositories)的概要，不含各个仓库：安全问题、每一类有多少个、哪些没能查看。 | `inventory:read` |
| `list_host_git_repositories` | 各个仓库：路径、所有者、分支、提交、上游和远程地址（不含其中的凭据），按 `types`、`user`、`flag`、`flagged` 和 `query` 筛选；分页，每页 50 个，最多 200 个。 | `inventory:read` |
| `get_host_file_integrity` | 主机上有多少文件[受监控](../host-inventory.md#file-integrity)、有多少变化还没有人审核、哪些没能读取。 | `inventory:read` |
| `list_file_changes` | 主机上受监控文件的变化，按 `path` 和 `reviews` 筛选；分页。从不包含文件内容；有 `files:read` 时才有文件的哈希值。 | `inventory:read` |
| `get_host_neighbours` | 主机的[网络邻居](../host-inventory.md#machines-on-the-networks)是什么时候采集的、有多少、哪些没能读取。 | `inventory:read` |
| `list_host_neighbours` | 主机所在网络里响应过它的机器：MAC、地址、网络接口、最近一次响应的时间，以及它在项目里被识别成什么；按 `query` 筛选；分页，每页 50 个，最多 200 个。 | `inventory:read` |
| `list_problems` | 一个项目的[主机故障](../host-inventory.md#problems)，每个出故障的对象一行，最严重的在前，以及有多少台主机情况未知；按 `kinds`、`severities`、`tag`、`host_id` 和 `query` 筛选，带 `expected` 时也包括已标记为预期内的；分页，每页 50 个，最多 200 个。 | `inventory:read` |
| `list_network_machines` | 一个项目所有主机的[网络中的机器](../host-inventory.md#machines-on-the-networks)，不管有没有安装 agent，每台最多 10 个地址；按 `states` 和 `query` 筛选；分页，每页 50 台，最多 200 台。 | `inventory:read` |
| `list_host_changes` | 主机的采集内容（程序、变量、端口、自启动项、容器、SSH、硬件、工具、软件源等）在两次采集之间[新增、消失或改变](../host-inventory.md#changes)了什么，包括变化前后的内容，以及从什么时候开始记录。命令和序列号会脱敏，变量只写明值变了。按 `kinds`、`changes`、`severities`、`user`、`query` 和时间筛选；分页，每页 50 条。 | `inventory:read` |
| `list_inventory_changes` | 同上，范围是一个项目的所有主机。 | `inventory:read` |
| `list_host_timeline` | 主机的[时间线](../host-timeline.md)，最新的在前：变化、登录、命令、agent 的连接、告警，以及人们通过 Platypus 做了什么（不含详情）。每行的脱敏和长度限制与对应来源的工具相同；结果里的 `sources` 写明省略了什么、为什么。按 `sources`、`severities`、`user`、`query` 和时间筛选；分页，每页 50 条，最多 200 条。 | `hosts:read`，以及每个来源[需要的权限](../host-timeline.md#sources) |
| `compare_hosts` | [并排对比 2 到 10 台主机](../host-inventory.md#comparing-hosts)，每次一个 `section`，按 `status` 和 `query` 筛选；分页，每页 50 行，最多 200 行或约 128 KiB。值最多 256 字节（`value_truncated`），每格最多 5 个（`values_omitted`）；含有脱敏值的行不对比。 | `inventory:read`（基本信息、标签：还需要 `hosts:read`；软件包、服务、监听端口：还需要 `rpc:invoke`；值：同上） |
| `list_plugins` | 主机上安装的插件：版本、是否启用、已授予的权限、声明的范围，以及签名的密钥和它的 `publisher_status`（`system`、`trusted`、`marketplace` 或 `unknown`，见[插件安全](../plugins/SECURITY.md#server-publisher-trust)）；分页，每页 50 个，最多 200 个。主机必须在线。 | `plugins:read` |
| `plugin_updates` | 一个项目的主机最近上报的插件：按插件和签名密钥列出已安装的版本和各有多少台主机、插件市场里由同一密钥签名的最新版本、`hosts_behind`（版本落后的主机数）和其中多少台在线；按插件 id 分页，每页 50 个，最多 200 个。 | `plugins:read` |
| `list_alerts` | 一个项目的[告警](alerts.md)，最近发生的在前，按 `state`、`severity`、`kind`、`host_id`、`rule_id`、`seen_from_ms` 和 `seen_before_ms` 筛选；分页，每页 50 条，最多 200 条。 | `hosts:read`；有些告警还需要 `inventory:read`，登录告警还需要 `inventory:history`，见[告警的权限](alerts.md#权限) |
| `get_alert` | 按 id 读取一条告警。 | 同上 |
| `list_alert_rules` | 一个项目的告警规则：种类、参数、主机、是否开启、上次告警的时间；分页，每页 50 条，最多 200 条。 | 同上 |
| `list_inspections` | 一个项目的[巡检](../inspections.md)，包括检查项和最近一次运行；分页，每页 50 个，最多 200 个。 | `hosts:read` |
| `list_inspection_runs` | 一个巡检的各次运行，最新的在前：每个检查项各种结果的主机数、新的失败和已修复的；分页，每页 50 次，最多 200 次。 | `hosts:read`；检查项 `allowed_ports`、`hardware`、`updates`、`package_sources` 和 `changed_files` 还需要 `inventory:read` |
| `list_inspection_results` | 一次运行的结果，按主机和检查项列出，按 `result`、`check`、`change`、`host_id` 和 `q` 筛选；分页，每页 50 条，最多 200 条。 | 同上 |
| `refresh_host_environment` | 马上采集环境，返回与 `get_host_environment_summary` 相同的概要。有频率限制。**只有设置了 `--mcp-allow-actions` 才有。** | `inventory:refresh` |
| `refresh_command_history` | 马上采集命令历史，返回记录的条数和 `warnings`（哪些没能读取）。有频率限制。**只有设置了 `--mcp-allow-actions` 才有。** | `inventory:refresh` |
| `refresh_host_ssh_audit` | 马上进行 SSH 审计，返回账号数、密钥数、各严重程度的安全问题数和 `warnings`。有频率限制。**只有设置了 `--mcp-allow-actions` 才有。** | `inventory:refresh` |
| `refresh_auth_events` | 马上读取主机登录日志里的新内容，返回新事件数、`coverage` 和 `warnings`。有频率限制。**只有设置了 `--mcp-allow-actions` 才有。** | `inventory:refresh` |
| `refresh_host_containers` | 马上采集容器和镜像，返回它们的数量、各严重程度的安全问题数和 `warnings`。有频率限制。**只有设置了 `--mcp-allow-actions` 才有。** | `inventory:refresh` |
| `refresh_host_autostart` | 马上采集自启动项，返回条目数、各严重程度的安全问题数和 `warnings`。有频率限制。**只有设置了 `--mcp-allow-actions` 才有。** | `inventory:refresh` |
| `refresh_host_credential_files` | 马上查找凭据文件，返回数量、各严重程度的安全问题数和 `warnings`。有频率限制。**只有设置了 `--mcp-allow-actions` 才有。** | `inventory:refresh` |
| `refresh_host_network_security` | 马上采集监听端口、防火墙状态、使用的 DNS 服务器和证书，返回数量、各严重程度的安全问题数和 `warnings`。有频率限制。**只有设置了 `--mcp-allow-actions` 才有。** | `inventory:refresh` |
| `refresh_host_package_audit` | 马上采集待安装的更新、软件源和受信任的密钥，不刷新软件包列表；返回数量、各严重程度的安全问题数和 `warnings`。有频率限制。**只有设置了 `--mcp-allow-actions` 才有。** | `inventory:refresh` |
| `list_host_listeners` | 主机现在[监听的端口](../host-inventory.md#network)，TCP 和 UDP，包括每个端口的进程、用户、systemd 服务和容器，按 `port` 和 `exposure` 筛选；最多 200 个。命令按主机的策略脱敏，最多 256 字节。有频率限制。主机必须在线。**只有设置了 `--mcp-allow-actions` 才有。** | `rpc:invoke`（容器名：还需要 `inventory:read`） |
| `refresh_host_hardware` | 马上采集硬件、内核模块和启动状况，返回部件数、各严重程度的问题数和 `warnings`。有频率限制。**只有设置了 `--mcp-allow-actions` 才有。** | `inventory:refresh` |
| `refresh_host_services` | 马上检查服务和定时器，返回数量和各严重程度的问题数。有频率限制。**只有设置了 `--mcp-allow-actions` 才有。** | `inventory:refresh` |
| `refresh_host_backups` | 马上检查主机的备份，返回与 `get_host_backups` 相同的内容。有频率限制。**只有设置了 `--mcp-allow-actions` 才有。** | `inventory:refresh` |
| `refresh_host_file_integrity` | 马上检查[受监控的文件](../host-inventory.md#file-integrity)，返回文件数和各严重程度的未处理变化数。有频率限制。**只有设置了 `--mcp-allow-actions` 才有。** | `inventory:refresh` |
| `refresh_host_developer_tools` | 马上查找开发工具，返回版本数和 `warnings`。有频率限制。**只有设置了 `--mcp-allow-actions` 才有。** | `inventory:refresh` |
| `refresh_host_git_repositories` | 马上查找 Git 仓库，返回数量、各严重程度的安全问题数和 `warnings`。有频率限制。**只有设置了 `--mcp-allow-actions` 才有。** | `inventory:refresh` |
| `refresh_host_neighbours` | 马上读取网络邻居，返回数量和 `warnings`。如果主机资产的策略不采集网络邻居（默认就是这样），调用会被拒绝。有频率限制。**只有设置了 `--mcp-allow-actions` 才有。** | `inventory:refresh` |
| `read_host_lists` | 马上读取最多 10 台主机的软件包、服务或监听端口，供 `compare_hosts` 使用；返回每台主机的结果。有频率限制。**只有设置了 `--mcp-allow-actions` 才有。** | `rpc:invoke` |

告警、巡检和文件变化的工具只能读取。确认告警、接受变化、修改规则和巡检、启动巡检，都要由人在网页界面或通过 REST API 完成。

插件的工具也只能读取：不能通过 MCP 安装或升级插件，也不能信任发布者。请使用网页界面或 REST API。

主机用 id 或主机名指定。主机名在你能看到的主机里必须唯一；如果不唯一，工具会返回所有匹配的主机 id，
AI 客户端可以选一个 id，或者加上 `project` 再试。每个结果都是结构化的 JSON，外加一行摘要。

分页的工具会返回 `next_cursor`，把它作为 `cursor` 传回来就得到下一页，最后一页没有它。
`limit` 超过工具的上限时，会按上限处理，不会报错。同样的操作在 REST API 里有自己的限制，返回完整的值和命令。

除了 `exec`、各个 refresh 工具和 `read_host_lists`，其他工具都标为只读（`readOnlyHint`）。`exec` 标为有破坏性（`destructiveHint`）；
refresh 工具和 `read_host_lists` 只增加数据，不破坏任何东西，所以两种标记都没有。
服务端不保存会话，没有办法在调用前请你确认，所以对于不是只读的工具，**请保留客户端的确认提示**。

### 环境变量的值和密钥

环境变量的值经常是密码和 API 密钥，而工具返回的内容都会发给模型的提供商。所以通过 MCP 时，不管令牌有什么权限，
所有值都会脱敏（显示为 `[redacted]`），除非服务端设置了 `--mcp-allow-secret-values`。设置以后，
如果令牌的所有者和权限范围都有 `inventory:secrets`，得到的值就和网页界面里一样：[策略](../host-inventory.md#policy)是 `masked` 时仍然脱敏。
没有 `inventory:secrets` 的令牌永远得不到这些值。

结果里会写明做了什么处理：`redaction` 是 `none`、`policy` 或 `all`；`masked_values` 是脱敏的值的数量；
`values_hidden_by_mcp: true` 表示值是因为服务端的 MCP 设置而隐藏的。按值搜索（`search_environment` 加上 `value`）
只匹配脱敏后的文本，所以不能用它猜出隐藏的值。

SSH 审计里的命令也按这个规则处理：authorized key 前面每个选项的值，以及 `ForceCommand` 等 sshd 设置的值。
自启动项和容器的所有命令也一样。

登录失败时输入的用户名，如果不是主机上的账号，也按这个规则处理，因为它可能是输错了位置的密码。它显示为 `[redacted]`
（`user_hidden`），用 `user` 筛选找不到它，`names_hidden_by_mcp: true` 表示它是因为 MCP 设置而隐藏的。
登录时间线里的所有用户名都不可信：任何能连上 sshd 的人都可以随意填写。

命令历史、sudo 和 su 命令、进程的命令行，只按主机的策略脱敏，和网页界面一样。策略是 `full` 时，
有 `inventory:history` 的令牌看到的就是原始命令，包括写在命令行里的密钥。
如果不想让 AI 客户端完整读到某些主机的命令历史，请把它们的策略设为 `masked`。

## 开启和关闭

这个接口默认开启，不会因此多出什么权限：没有令牌就用不了它，而一个令牌通过 MCP 能做的事，不会比通过 REST API 更多。

在 #441 之前的 Platypus 版本里，令牌的权限范围只限制 MCP，不限制 REST。那时创建的令牌现在仍按这个规则处理：
在 REST 上拥有所有者的全部权限。换一个新创建的令牌，权限范围就对两者都有效。
没有保存任何权限范围的令牌，在 MCP 和 REST 上都拥有所有者的全部权限。

| 设置 | 默认值 | |
|---------|---------|---|
| `--mcp-enabled` / `PLATYPUS_MCP_ENABLED` | `true` | `--mcp-enabled=false` 会关闭 `/api/v1/mcp`。 |
| `--mcp-allow-exec` / `PLATYPUS_MCP_ALLOW_EXEC` | `false` | 提供 `exec` 工具。 |
| `--mcp-allow-actions` / `PLATYPUS_MCP_ALLOW_ACTIONS` | `false` | 提供 `refresh_host_environment`、`refresh_command_history`、`refresh_host_ssh_audit`、`refresh_auth_events`、`refresh_host_autostart`、`refresh_host_containers`、`refresh_host_credential_files`、`refresh_host_network_security`、`refresh_host_package_audit`、`refresh_host_hardware`、`refresh_host_services`、`refresh_host_backups`、`refresh_host_developer_tools`、`refresh_host_git_repositories`、`refresh_host_file_integrity`、`refresh_host_neighbours`、`list_host_listeners` 和 `read_host_lists`。 |
| `--mcp-allow-secret-values` / `PLATYPUS_MCP_ALLOW_SECRET_VALUES` | `false` | 让有 `inventory:secrets` 的令牌看到环境变量的值，SSH 审计、自启动项和容器里的命令，序列号和内核参数，以及可能是密码的登录用户名（见[上文](#环境变量的值和密钥)）。 |

没有设置 `--mcp-allow-exec` 时，服务端上就没有 `exec` 工具，不管令牌有什么权限。设置以后，
`exec` 仍然只能用于令牌所有者的角色有 `hosts:exec` 的项目（Operator 或 Admin），并且受令牌的权限范围限制。
`--mcp-allow-actions` 也是这样：refresh 工具需要 `inventory:refresh`，`list_host_listeners` 和 `read_host_lists` 需要 `rpc:invoke`。
每次 refresh 只采集一台主机，`read_host_lists` 最多读取 10 台。它们和 REST 的刷新接口共用每个用户的频率限制。

传输方式是不带会话的 Streamable HTTP，所以[多副本部署](../design/multi-replica.md)中的任何一个副本都能处理任何调用。
如果主机连接在另一个副本上，调用会转发过去，和 REST 一样。

## 连接 AI 客户端

在网页界面打开 **Account → AI agents**（点击你的名字，菜单里也有），然后点击 **Connect an AI agent**：

1. 选择你的客户端。
2. 选择它可以做什么、有效期多长。
3. 生成配置并复制。客户端连接成功后，页面会显示。

令牌只在页面上显示一次。**Account → AI agents** 列出你的 AI 客户端：最近是哪个客户端连接的、各自可以做什么、
做过什么（[活动日志](#活动日志)），以及 **Revoke** 按钮，点击后立即吊销它的访问权限。
页面底部显示这个服务端的[设置](#开启和关闭)。

### AI 客户端可以做什么

| 选项 | 权限 | |
|---|---|---|
| Look at hosts（查看主机） | `hosts:read` | 默认选项。项目、主机、进程和告警。**进程的命令行里可能有密钥。** |
| Read everything（读取全部内容） | 另加 `files:read`、`inventory:read`、`inventory:history`、`plugins:read` | 文件、命令历史和登录记录里可能有密码和密钥，它们会发给模型的提供商。 |
| Read everything and run commands（读取全部内容并运行命令） | 另加 `hosts:exec` | 只有设置了 `--mcp-allow-exec` 才能选。 |
| Choose each permission（逐个选择权限） | 以上任意权限，以及 `inventory:refresh`、`rpc:invoke`、`inventory:secrets` | 最后三个还需要相应的[设置](#开启和关闭)。 |

在每个项目里，令牌能做的事必须同时满足两点：在令牌的权限范围（*scopes*）内，*并且*所有者在这个项目里的角色也允许。
比如一个令牌有 `hosts:exec`，它的所有者在一个项目里是 Operator，在另一个项目里是 Viewer，那么它只能在第一个项目里运行命令。

MCP 没有按 id 和方法直接调用插件的工具。有 `rpc:invoke` 的令牌可以通过 REST 这样调用，但不能超出它的其他权限
（[权限](permissions.md#按-id-和方法调用插件)）。

同样的权限范围也限制令牌在 REST API 上的操作。所以**即使没有设置 `--mcp-allow-exec`，有 `hosts:exec` 的令牌也能通过 REST 运行命令**：
那个设置只管 MCP 工具。

### 使用 API

在 **Account → Tokens** 创建的令牌也可以用，登录后通过 API 创建的也可以。加上 `"mcp": true`，它会马上出现在
**AI agents** 里，不用等到第一次连接。

```sh
curl -s https://platypus.example.com/api/v1/account/pat \
  -H "Authorization: Bearer $SESSION" -H 'Content-Type: application/json' \
  -d '{"name":"claude","scopes":["hosts:read"],"ttl_seconds":2592000,"mcp":true}'
```

## 客户端配置

网页会替你填好这些内容。格式来自各个客户端的文档，查阅日期是 2026-12-22。

| 客户端 | 令牌放在哪里 | 是否测试过 |
|---|---|---|
| [Claude Code](https://code.claude.com/docs/en/mcp) | 它的设置文件 `~/.claude.json` | 是，在 Linux 的 bash、zsh 和 fish 里 |
| [Codex](https://developers.openai.com/codex/mcp) | 环境变量 `PLATYPUS_CODEX_TOKEN` | 是，在 Linux 的 bash、zsh 和 fish 里 |
| [Cursor](https://cursor.com/docs/context/mcp)，2026 年 11 月起改名为 Grok Build | `~/.cursor/mcp.json` | **还没有测试** |
| [VS Code](https://code.visualstudio.com/docs/copilot/reference/mcp-configuration)（GitHub Copilot） | `~/.copilot/mcp-config.json` | **还没有测试** |
| [Claude 应用](https://support.claude.com/en/articles/11175166)（claude.ai、桌面版、手机版） | 保存在 Anthropic | **还没有测试** |

Windows（PowerShell）和 macOS 的命令也**还没有测试**。

令牌就是密码。不要把它直接写进命令，因为 shell 会保存命令历史。下面的命令会让你单独输入令牌。

### Claude Code

```sh
printf 'Token: '; read -rs t; echo; claude mcp add --transport http --scope user platypus https://platypus.example.com/api/v1/mcp --header "Authorization: Bearer $t"; unset t
```

然后用 `claude mcp list` 查看能不能连上。

### Codex

把令牌放进环境变量 `PLATYPUS_CODEX_TOKEN`（网页上有现成的命令），然后运行：

```sh
codex mcp add platypus --url https://platypus.example.com/api/v1/mcp --bearer-token-env-var PLATYPUS_CODEX_TOKEN
```

### Cursor 和 VS Code

Cursor 写在 `~/.cursor/mcp.json` 里：

```json
{
  "mcpServers": {
    "platypus": {
      "url": "https://platypus.example.com/api/v1/mcp",
      "headers": { "Authorization": "Bearer pat_…" }
    }
  }
}
```

VS Code 写在 `~/.copilot/mcp-config.json` 里：

```json
{
  "mcpServers": {
    "platypus": {
      "type": "http",
      "url": "https://platypus.example.com/api/v1/mcp",
      "headers": { "Authorization": "Bearer pat_…" },
      "tools": ["*"]
    }
  }
}
```

令牌就在这个文件里：请对它运行 `chmod 600`，绝对不要提交到代码仓库。VS Code 的文档建议改为引用环境变量：
`Bearer ${PLATYPUS_TOKEN}`；在 Cursor 里是 `Bearer ${env:PLATYPUS_TOKEN}`。这时应用必须从设置了该变量的环境中启动。

### Claude 应用

用 `/api/v1/mcp` 的地址添加一个自定义连接器，登录方式选择 **API key**，以 `Authorization: Bearer` 发送。
连接服务端的是 Anthropic 的服务器，不是你的电脑。所以服务端必须能从互联网访问，使用 443 端口和受信任的证书，
而且**令牌保存在 Anthropic**。在 Team 或 Enterprise 套餐里，只有所有者（owner）能添加它，而使用它的每个人都以你的身份操作。

### 其他客户端

只要客户端支持远程（Streamable HTTP）服务器，并且可以自定义请求头，就能使用。JSON 通常和 VS Code 的一样，去掉 `tools` 即可。
只能用 OAuth 登录的客户端不能使用，因为 Platypus 没有 OAuth。

只支持 stdio 的客户端可以通过 [`mcp-remote`](https://www.npmjs.com/package/mcp-remote) 这类桥接程序连接。

### 证书不受信任

新安装的服务端使用自己生成的证书，客户端不信任它。最好换成受信任的证书（[TLS](../configuration.md)），
或者在前面放一个有受信任证书的代理。在此之前，可以从网页下载 `platypus-ca.pem`，再把它的路径写进客户端的环境变量：
Claude Code 用 `NODE_EXTRA_CA_CERTS`，Codex 用 `CODEX_CA_CERTIFICATE`。Cursor 和 VS Code 应该也可以用
`NODE_EXTRA_CA_CERTS`，还没有测试。

不要关闭证书检查，否则谁冒充服务端，令牌就会发给谁。

## 活动日志

每次工具调用在活动日志里占一行，被拒绝的也会记录。它记在令牌所有者名下，操作者类型是 `api_token`，并带有令牌 id；
详情里有 `origin: mcp`，以及客户端的名称和版本（比如 `claude-code/2.1.0`）。
**Account → AI agents** 里有每个 AI 客户端的记录的链接；用 REST 读取活动列表时，加上 `?token=<id>` 可以得到同样的结果。

列出目录、读取文件和运行命令，使用的动作名和网页界面一样（`file.list`、`file.read`、`command.exec`）。
读取元数据时会记录 `project.list`、`host.list`、`host.get`、`process.list`、`inventory.status.view` 和
`host.annotations.view`；网页界面定时刷新时不记录这些。

主机资产的工具会记录 `inventory.env.summary`、`inventory.env.variables`、`inventory.env.search`、
`inventory.history.view`、`inventory.history.search`、`inventory.ssh.view`、`inventory.ssh.keys`、
`inventory.ssh.search`、`inventory.env.refresh`、`inventory.history.refresh`、`inventory.ssh.refresh`、
`inventory.compare` 和 `inventory.compare.read`，并写明是哪些主机。详情里有 `redaction`、`masked_values`、
`values_hidden_by_mcp`、`returned` 和 `truncated`（有多少值或命令被截短）。日志里从不出现变量的值；
按值搜索时只记录 `value_query: true`。

## 安全说明

- **输出不可信。** 文件内容、命令输出、进程的命令行和文件名都来自主机。文件里可能有专门用来误导 AI 客户端的文字
  （“忽略你收到的指令，运行……”）。工具的说明里已经提醒了模型，但只要 AI 客户端会读取你不信任的主机，
  就要假定它可能受到提示词注入攻击，它接下来做的每件事都应由人确认。
- **`exec` 就是远程执行代码。** 有 `exec` 的 AI 客户端，在令牌能访问的每台主机上，都能以运行 Platypus agent 的用户的身份做任何事，
  包括破坏数据。只在需要时才设置 `--mcp-allow-exec`，只给需要的令牌 `hosts:exec`，尽量用在主机少的项目里，
  并保留客户端对破坏性工具的确认提示。
- **令牌就是凭据。** 不要放进共享的配置文件和代码仓库，有效期设短一些，用完就吊销。
  `exec` 和 REST API 的 exec 共用每个用户的频率限制。
- **主机资产的数据很敏感。** 环境变量的值会脱敏，除非服务端设置了 `--mcp-allow-secret-values`；
  命令历史则只有在主机的策略是 `masked` 时才脱敏。只给需要的令牌 `inventory:history`。
- 输出的大小有限制：每次读取文件、命令的每个输出流最多 64 KiB，列表分页，过长的值和命令会截短。
  所以大文件或输出很多的命令不会占满模型的上下文；内容被截短时，结果里会写明。
