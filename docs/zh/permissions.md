# 权限和角色

API 调用、MCP 工具和网页上的操作，每一个都对应一个权限，有这个权限才能使用；
少数只要求已登录（`internal/authz`、`internal/operations`）。用户在项目里有哪些权限，取决于他在该项目里的角色。
内置的角色有三个。管理员可以在*管理 → 访问控制*里创建其他角色，也可以修改任何角色的权限。

- **全局管理员**（自身角色是 `admin` 的用户）在所有项目里都能通过权限检查。
- **服务端权限**（`admin:*`、`projects:create`、`projects:delete`）看的是用户自身的（全局）角色，不是项目里的角色。
- 任何人都不能授予、修改或删除**超出自己权限的东西**。要改动一个角色、一个用户或用户的密码，
  必须在涉及的每个项目里，都拥有相关角色的全部权限。只有全局管理员能创建或修改全局管理员。
- **改动谁是管理员，或者改动管理员的账号**，必须在浏览器里登录，再次输入你的账号密码；如果你设置了[第二步验证](hardening.md#第二步验证)，还要输入验证码。
  这里的管理员是指自身角色为 `admin`，或者自身角色带有 `admin:` 权限的用户。需要这样确认的操作有：授予或收回这样的角色、
  设置管理员的密码、移除管理员的第二步验证、删除管理员，以及给服务端上已经有人使用的角色添加或去掉 `admin:` 权限。
  添加管理员和设置密码时，脚本可以使用[服务端上的命令](hardening.md#用脚本添加管理员)。
- **最后一个管理员不能去掉。** 最后一个全局管理员不能被删除，也不能换成其他角色。每个项目至少保留一个拥有
  `projects:settings` 的成员：最后一个不能被移出项目、换成其他角色或删除，他的角色也不能去掉这个权限。
- **个人访问令牌**只能做它的权限范围里列出的事，而且只限于令牌所有者的角色允许的地方。
  它不能改动所有者的账号，包括密码、会话、令牌和角色，也不能改动任何人的第二步验证，或改动谁必须使用它，也不能改动任何管理员；
  这些要在浏览器里登录后才能做（返回 403，`session_required`）。它只能让自己失效。
- **[在网页里备份服务端](backup.md#在网页里备份)**不是可以授予角色的权限：只有在浏览器里登录的全局管理员才能做，而且要再次输入密码和验证码，
  因为文件里有服务端的所有密钥。
- 被拒绝的调用返回 403，并给出缺少的权限
  （`{"error": "...", "code": "forbidden", "permission": "hosts:annotate"}`）。调用者根本不在这个项目里时，不会说明缺少什么。

## 内置角色

下表是新服务端的初始设置（`internal/storage/migrations`）。升级时新增的权限，会给原来就能做同样事情的角色，
所以已有的角色不会因此少了什么。有三处是有意的例外：Viewer 这一级不再能看环境变量的值和命令历史
（见[主机资产](host-inventory.md#权限)），Viewer 角色也不再能[读取文件](#读取文件)，
录像里[输入的内容](terminal.md#输入的内容)只有 Admin 能看。

| 权限 | 允许做什么 | viewer | operator | admin |
|---|---|:-:|:-:|:-:|
| `projects:read` | 查看项目和成员 | ✓ | ✓ | ✓ |
| `hosts:read` | 列出主机，查看主机的详情、备注和标签、进程、会话、扫描结果和升级概况；按标签筛选；列出批量任务（只有自己有权运行的种类）、[告警](alerts.md#权限)和告警规则（只有自己有权读取其数据的）、[巡检](inspections.md#权限)及其结果；查看主机的[时间线](host-timeline.md#来源)，限于自己有权读取的来源；用自己能看到的内容生成[主机报告](host-report.md)，查看别人的报告（[只限自己有权看的内容](host-report.md#谁可以看报告)），删除自己的报告 | ✓ | ✓ | ✓ |
| `files:read` | 列出、读取、预览和下载主机上的文件，包括通过 MCP 和 [`sz`](terminal.md#用-rz-和-sz-传文件)；查看[是什么占用了磁盘空间](hosts.md#磁盘空间)；查看[容器的日志](inventory/software.md#container-logs)；查看传输列表 | | ✓ | ✓ |
| `activity:read` | 查看项目的活动日志，[较长的命令只显示一部分](#活动日志里的命令) | ✓ | ✓ | ✓ |
| `activity:export` | 下载活动日志 | ✓ | ✓ | ✓ |
| `recordings:read` | 列出和播放终端和[远程桌面](remote-desktop.md#录像)的录像，内容是屏幕上显示过的；下载终端录像 | ✓ | ✓ | ✓ |
| `inventory:read` | 查看环境变量（值已脱敏），在所有主机上搜索环境变量；查看 SSH 审计、自启动项和容器（命令已脱敏）；查看凭据文件、网络安全、更新、开发工具、Git 仓库、服务、备份和[已知漏洞](inventory/software.md#已知漏洞)；查看[网络中的机器](inventory/network.md#网络中的机器)；查看硬件（序列号已脱敏）；搜索 SSH 密钥；[对比主机](inventory/changes.md#对比主机) | ✓ | ✓ | ✓ |
| `hosts:exec` | 打开终端，包括[容器里的终端](inventory/software.md#container-terminal)，运行命令，启动和停止服务和[容器](inventory/software.md#container-actions)，更换主机的控制权证明令牌，**批量运行命令**，检查连接，[安装软件包更新](inventory/software.md#安装更新)，在多台主机上[添加和移除 SSH 公钥](inventory/access.md#添加和移除公钥)；查看、编写、运行、定时和删除[脚本](scripts.md)；查看项目里所有的批量命令及其输出（不管是谁运行的），并取消和重试 | | ✓ | ✓ |
| `files:write` | 上传、编辑、重命名文件，修改文件权限，包括用 [`rz`](terminal.md#用-rz-和-sz-传文件) 上传 | | ✓ | ✓ |
| `files:delete` | 删除文件 | | ✓ | ✓ |
| `rpc:invoke` | 批量读取系统信息，[按 ID 和方法调用插件](#按-id-和方法调用插件)；取消可续传的任务；读取软件包、服务和监听的端口用于对比主机，并查看对比结果；查看主机监听了哪些端口 | | ✓ | ✓ |
| `hosts:scan` | 运行安全扫描和配置审计；启动[巡检](inspections.md) | | ✓ | ✓ |
| `recordings:manage` | 重命名和删除录像 | | ✓ | ✓ |
| `inventory:secrets` | 查看环境变量的值；查看 SSH 审计、自启动项和容器里的命令，以及 SSH 密钥选项的值；查看硬件信息里的序列号、UUID、内核模块参数和内核命令行；查看主机[变化](inventory/changes.md#变化)里的命令、密钥选项、序列号和内核命令行；查看登录失败记录中可能是密码的用户名 | | ✓ | ✓ |
| `inventory:history` | 查看和搜索命令历史和登录时间线；查看 SSH 密钥最近一次使用的时间；查看活动日志里的[完整命令](#活动日志里的命令) | | ✓ | ✓ |
| `inventory:refresh` | 随时重新采集主机资产 | | ✓ | ✓ |
| `inventory:accept` | 接受[受监控的文件](inventory/changes.md#文件完整性)的变化，之后的扫描以接受后的内容为准；把[故障](inventory/health.md#故障)和[漏洞](inventory/software.md#已知漏洞)标记为预期内 | | ✓ | ✓ |
| `alerts:ack` | 确认告警 | | ✓ | ✓ |
| `tunnels:open` | 通过项目的任何主机，把[端口转发](port-forwarding.md)到项目允许的目标；升级时，你自己创建的角色只有在拥有 admin 的其他所有权限时才会得到它；令牌的权限范围里必须明确写有它（[旧令牌](#旧令牌)除外） | | ✓ | ✓ |
| `recordings:read-input` | 和 `recordings:read` 一起，查看录像里[输入的内容](terminal.md#输入的内容)，其中可能有密码；升级时，你自己创建的角色不会得到它；令牌的权限范围里必须明确写有它（[旧令牌](#旧令牌)除外） | | | ✓ |
| `desktops:open` | 打开项目里任何主机的[远程桌面](remote-desktop.md)，并用鼠标和键盘操作；升级时，你自己创建的角色只有在拥有 Admin 的其他所有权限时才会得到它；令牌必须写明这个权限范围，[旧令牌](#旧令牌)除外 | | | ✓ |
| `alerts:manage` | 修改告警规则和[巡检](inspections.md) | | | ✓ |
| `hosts:annotate` | **编辑主机的备注和标签**；把网络中的机器标记为预期内 | | | ✓ |
| `hosts:manage` | 批准、拒绝、归档、恢复、替换和移除主机，停止 agent | | | ✓ |
| `hosts:upgrade` | **升级 agent**，单个或批量；查看项目里所有的批量升级（不管是谁启动的），并取消和重试 | | | ✓ |
| `hosts:enroll` | 签发和吊销注册令牌和安装链接；管理注册预设 | | | ✓ |
| `hosts:logs` | 查看主机转发来的 agent 和插件日志 | | | ✓ |
| `plugins:read` | 列出主机上的插件，查看插件的日志和兼容情况 | | | ✓ |
| `plugins:manage` | **安装**（单台主机、从文件或批量）、升级、删除、启用和停用插件；查看项目里所有的批量安装和升级（不管是谁启动的），并取消和重试；刷新插件市场的索引 | | | ✓ |
| `inventory:policy` | 修改主机资产的策略，以及[监控哪些文件](inventory/changes.md#文件完整性)和[备份检查](inventory/health.md#备份) | | | ✓ |
| `projects:settings` | 修改项目的设置和成员，也包括远程桌面和端口转发的开关，以及允许的端口和目标（所有成员都能查看）；查看和结束其他人的隧道 | | | ✓ |
| `projects:secrets` | 项目的机密信息 | | | ✓ |
| `projects:pki` | 项目 CA、已签发的证书（可吊销）、CRL | | | ✓ |
| `projects:create` | 创建项目（服务端权限） | | | ✓ |
| `projects:delete` | 删除项目（服务端权限） | | | ✓ |
| `admin:users` | 管理用户（服务端权限） | | | ✓ |
| `admin:roles` | 管理角色（服务端权限） | | | ✓ |
| `admin:settings` | 整个服务端的设置（服务端权限） | | | ✓ |

有了 `inventory:refresh`，就能让容器采集程序在主机上运行 `docker`、`podman` 和 `crictl`。参数是固定的，只会读取，
调用者不能更改。Docker 停止时，它不会启动 Docker。agent 以 root 运行或属于 `docker` 组时，
这个插件相当于拿到了多大的权限，见[主机资产](inventory/software.md#采集程序可以运行什么)。

`enrollment:issue` 和 `enrollment:revoke` 仍会创建（Operator 和 Admin 拥有），但没有任何操作检查它们；
注册需要的是 `hosts:enroll`。

## 旧令牌

v2.0.0 之前创建的令牌，权限范围可能只在 MCP 里起作用：在 REST API 里，它能做所有者能做的所有事，
直到你在*账号 → 令牌*里保存一次它的权限。它的页面会说明这是旧令牌。

## 读取文件

从 Operator 起才能读取主机上的文件。agent 常常以 root 运行，所以能读文件的人，可能也能读到密钥和密码。
Viewer 仍能查看主机详情、告警和报告，但看不到*文件*和*传输*。

升级到这个版本时，内置的 Viewer 角色会失去 `files:read`，其他都不变：

- **你自己创建的角色**如果包含 `files:read`，就会保留，从 Viewer 复制来的角色也一样。请在*管理 → 访问控制*里逐个检查。
- **令牌**的权限范围不变，但能做的事仍受所有者角色的限制。所以 Viewer 的令牌即使写了 `files:read`，也不能再读文件；
  Operator 的令牌可以。
- 如果要让 Viewer 重新能读文件，在*管理 → 访问控制*里把 `files:read` 加回这个角色。
  更好的做法是给需要的人单独创建一个角色。

## 按 ID 和方法调用插件

`POST .../agents/bulk/plugin_call`，以及[可续传的任务](../plugins/RESUMABLE_JOBS.md)（英文）和它们的定时计划，都会指明一个插件和一个方法。
它们需要 `rpc:invoke`；调用你自己的插件，有这个权限就够了。调用系统插件（`com.platypus.sys-*`）的方法，
还需要对应操作的权限：

| 方法 | 除 `rpc:invoke` 外还需要 |
|---|---|
| `sys-process`：`exec` | `hosts:exec` |
| `sys-systemd-linux`、`sys-services-*`：`unit_action` | `hosts:exec` |
| `sys-files-read`：`list_dir`、`stat` | `files:read` |
| `sys-files-write`：`mkdir`、`chmod`、`rename` | `files:write` |
| `sys-files-write`：`delete` | `files:delete` |
| `sys-security`、`sys-security-windows`：`security_scan`；`sys-config-audit`：`config_audit` | `hosts:scan` |
| `sys-pkg-linux`：`pending_updates` | `inventory:read` |
| `sys-info`、`sys-procs-*`；`list_security_checks`、`list_config_auditors` | `hosts:read` |
| 服务、软件包、监听的端口、连接、磁盘、挂载点、防火墙规则、文件 capability 和用户的列表，cron 任务，计划任务，系统日志 | 不需要其他权限 |
| 主机资产的采集方法（`collect_*`）、`show_unit`；`sys-files-read`：`hash_files`、`file_contents`、`newest_files`；`sys-pkg-linux`：`changed_files` | 拒绝：它们返回的内容要由服务端判断，并按主机资产的策略脱敏；请使用对应的主机资产操作 |
| `sys-home-proof`、`sys-cron-reboot-linux` | 拒绝：只有服务端能调用 |
| 服务端不认识的任何方法 | 拒绝 |

返回结果里，cron 任务、计划任务和 sudo 规则中的命令，按[自启动项](inventory/software.md#自启动项)的规则脱敏：
没有 `inventory:secrets` 时整条隐藏；策略为 `masked` 时对所有人脱敏。策略为 `masked` 时，
系统日志消息和监听端口的进程参数里的机密信息，也会脱敏。这些方法都不能作为任务运行，
因为任务会把未脱敏的结果保存下来。

活动日志会记下插件和方法。如果方法会运行命令、控制服务或改动文件，就按那种操作记录，例如
`command.exec.bulk`、`service.control.bulk` 或 `file.delete.bulk`（任务的记录没有 `.bulk`）。

## 活动日志里的命令

通过 Platypus 运行的命令会完整地记入活动日志，最多 64 KiB；超过时保留开头，并注明缺少多少字节。
命令里可能有密码，所以查看完整命令需要 `inventory:history` 权限，和查看命令历史一样。默认情况下，Operator 和 Admin 有这个权限。

没有这个权限时，只显示命令的前 256 字节、前 16 个参数和每个参数的前 64 字节。
Web 界面、API、导出的文件和主机时间线都是这样，搜索也找不到没有显示的内容。
运行命令的可续传任务和定时任务也只显示命令的一部分。使用令牌时，令牌也要有这个权限。

- 在 API 里，如果 `meta` 里的命令不完整，`full_command` 是完整的命令。`full_command_hidden` 表示有完整的命令，但你没有权限查看。
- v2.0.0 之前的事件只有缩短后的命令。
- [批量命令](hosts.md#批量任务)和[脚本](scripts.md)的页面会向所有有 `hosts:exec` 权限的人显示完整命令。

## 让某人只使用一个项目

新用户：

1. 打开*管理 → 用户*，点击**新建用户**。
2. 填写用户名和初始密码（至少 8 个字符）。全局角色保持 **Viewer**：只有这个角色时，看不到任何项目。
3. 在*项目*下点击**添加项目**，选择项目和在该项目里的角色。需要更多项目就重复这一步。
4. 点击**创建**。用户和他的所有项目一起保存；只要有一项失败，就什么都不保存。

他登录以后，只能看到这个项目。以后要修改，在同一页的*项目*列里点击该用户的那一项。

已经有账号的人：能修改项目设置（`projects:settings`）的人，在项目里打开*设置 → 成员*，点击
**添加成员**，输入完整准确的用户名。项目的管理员看不到服务端的用户列表，所以如果没有加到人，
也不会说明原因。按用户名添加或尝试 20 次以后，每分钟只能再试一次；每次尝试都会记入项目的活动日志。

这两种方式都会列出所有标记为可用于项目的角色，包括自定义的，但不会列出权限超过你自己的角色。没有项目的用户可以登录，但看不到任何项目。

## 用 JSON 描述角色

角色可以写成一份 JSON 文档，方便放进 Git，或复制到另一个服务端。角色页面的 *JSON* 视图会显示它，也可以在那里粘贴：

```json
{
  "version": 1,
  "kind": "role",
  "slug": "deployer",
  "name": "Deployer",
  "is_global": false,
  "is_project": true,
  "permissions": ["files:*", "hosts:read", "projects:read"]
}
```

`POST /api/v1/admin/roles` 用它创建角色，`PUT /api/v1/admin/roles/{slug}` 用它修改角色。
规则与网页界面相同：需要 `admin:roles`，而且不能给出你自己没有的权限。怎样先检查文档，以及 `files:*` 的含义，
见 [API 说明](api.md#只用于指定项目的令牌)。文档只能写允许什么；要禁止某件事，不写它就行。

## 相关说明

- 主机的备注、标签和批量操作：[主机](hosts.md)；谁可以查看、取消和重试：[批量任务](hosts.md#批量任务)。
- `inventory:*` 权限、主机资产的策略和脱敏：[主机资产](host-inventory.md#权限)。
- 告警和告警规则：[告警](alerts.md#权限)。
- 安装插件：[plugins/USERS.md](plugins/USERS.md)。
- 令牌在 MCP 里的权限范围：[MCP](mcp.md#ai-客户端可以做什么)。
