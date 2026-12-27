# AI 客户端（MCP）

Claude Code、Codex、Cursor 等 AI 客户端可以查看你的主机：哪些主机在线、运行着哪些程序，以及文件、[主机资产](host-inventory.md)和告警。
如果你允许，它们还可以执行命令。它们通过 [Model Context Protocol](https://modelcontextprotocol.io)（MCP）连接，
地址是服务端的 `/api/v1/mcp`。

客户端无需在主机上运行。适合的情况：

- 不便在主机上登录 AI 工具，或不应在主机上保存令牌，例如多人共用的服务器；
- 主机无法访问模型服务，或[无法访问互联网](hosts-behind-hosts.md)；
- 单位的规定不允许在生产主机上安装 AI 工具；
- 主机配置较低，或 AI 工具不支持其系统或处理器架构；
- 问题涉及多台主机，例如“哪些主机的磁盘即将写满？”。

**它读到的内容会发给模型的提供商。** 如果规定不允许这样做，此方式并不适用，除非客户端使用自有的模型。
主机上也必须允许安装 Platypus agent。

客户端使用一个令牌，以你的身份操作，因此其权限不会超出你的权限。每次调用都记在[活动日志](#活动日志)中。

文件、命令历史、登录记录和命令行中可能有密码。所以请先从*查看主机*开始，
允许更多之前，先看[安全说明](#安全说明)。

## 连接 AI 客户端

在网页界面打开**账号 → AI 客户端**（即顶栏中的 **AI 客户端**按钮；在手机上，位于点击用户名缩写后打开的菜单中），然后点击**连接 AI 客户端**：

1. 选择你的客户端。
2. 选择客户端的权限和有效期。
3. 生成配置并复制。令牌只显示一次。客户端连接成功后，页面会显示。

之后，**账号 → AI 客户端**中会列出该客户端，以及它的权限和操作记录。点击**吊销**后，其访问权限立即终止。

### AI 客户端的权限

| 选项 | 权限 | |
|---|---|---|
| 查看主机 | `hosts:read` | 默认选项：项目、主机、进程和告警。**进程的命令行中可能有机密信息。** |
| 读取全部内容 | 另加 `files:read`、`inventory:read`、`inventory:history`、`plugins:read` | 还有文件、主机资产、命令历史、登录记录和插件 |
| 读取全部内容并执行命令 | 另加 `hosts:exec` | 只有[服务端](#开启和关闭)允许时才能选 |
| 逐个选择权限 | 以上任意权限，以及 `inventory:refresh`、`rpc:invoke`、`inventory:secrets` | 最后三个也需要服务端允许 |

你在每个项目中的角色同样有效。客户端有 `hosts:exec` 时，也只能在你是 Operator 或 Admin 的项目中执行命令。

**这个令牌也可用于 REST API。** 有 `hosts:exec` 时，即使服务端不允许通过 MCP 执行命令，令牌也可以通过 REST API 执行。
有 `rpc:invoke` 时，它可以在那里[调用插件](permissions.md#按-id-和方法调用插件)。

### 使用 API

在**账号 → 令牌**中创建的令牌也可以用。已登录的脚本也可以创建令牌；加上 `"mcp": true`，它会马上出现在 **AI 客户端**中：

```sh
curl -s https://platypus.example.com/api/v1/account/pat \
  -H "Authorization: Bearer $SESSION" -H 'Content-Type: application/json' \
  -d '{"name":"claude","scopes":["hosts:read"],"ttl_seconds":2592000,"mcp":true}'
```

## 客户端配置

网页界面会自动填写以下内容。

| 客户端 | 令牌放在哪里 | 是否测试过 |
|---|---|---|
| [Claude Code](https://code.claude.com/docs/en/mcp) | 它的设置文件 `~/.claude.json` | 是，在 Linux 的 bash、zsh 和 fish 中 |
| [Codex](https://developers.openai.com/codex/mcp) | 环境变量 `PLATYPUS_CODEX_TOKEN` | 是，在 Linux 的 bash、zsh 和 fish 中 |
| [Cursor](https://cursor.com/docs/context/mcp)，2026 年 11 月起改名为 Grok Build | `~/.cursor/mcp.json` | **还没有测试** |
| [VS Code](https://code.visualstudio.com/docs/copilot/reference/mcp-configuration)（GitHub Copilot） | `~/.copilot/mcp-config.json` | **还没有测试** |
| [Claude 应用](https://support.claude.com/en/articles/11175166)（claude.ai；桌面版和手机版使用同一个连接器） | 保存在 Anthropic | 是，在 claude.ai 上 |

Windows（PowerShell）和 macOS 的命令也**还没有测试**。

令牌就是密码。不要把它直接写进命令，因为 shell 会保存命令历史。下面的命令会让你单独输入令牌。

### Claude Code

```sh
printf 'Token: '; read -rs t; echo; claude mcp add --transport http --scope user platypus https://platypus.example.com/api/v1/mcp --header "Authorization: Bearer $t"; unset t
```

然后用 `claude mcp list` 检查能否连接。

### Codex

把令牌放进环境变量 `PLATYPUS_CODEX_TOKEN`（网页界面提供相应命令），然后运行：

```sh
codex mcp add platypus --url https://platypus.example.com/api/v1/mcp --bearer-token-env-var PLATYPUS_CODEX_TOKEN
```

### Cursor 和 VS Code

Cursor 写在 `~/.cursor/mcp.json` 中：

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

VS Code 写在 `~/.copilot/mcp-config.json` 中：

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

令牌就在这个文件中：请对它运行 `chmod 600`，绝对不要提交到代码仓库。VS Code 的文档建议改为引用环境变量：
`Bearer ${PLATYPUS_TOKEN}`；在 Cursor 中是 `Bearer ${env:PLATYPUS_TOKEN}`。这时应用必须从设置了该变量的环境中启动。

### Claude 应用

用 `/api/v1/mcp` 的地址添加一个自定义连接器，登录方式选择 **API key**，以 `Authorization: Bearer` 发送。
连接服务端的是 Anthropic 的服务器，不是你的电脑。所以服务端必须能从互联网访问，使用 443 端口和受信任的证书，
而且**令牌保存在 Anthropic**。在 Team 或 Enterprise 套餐中，只有所有者（owner）能添加它，而使用它的每个人都以你的身份操作。

### 云端 agent

云端 agent 运行在服务商的机器上，所以服务端必须能从互联网访问；令牌由服务商保存。
这些服务商的文档说明可以用令牌连接自己的 MCP 服务器，**尚未测试**。

无论使用哪一种，都建议服务端使用[受信任的证书](#证书不受信任)。这是 Platypus 的建议，并非服务商的说明。

| 云端 agent | 设置位置 | 须知 |
|---|---|---|
| [Claude Code 云端会话](https://code.claude.com/docs/en/mcp#how-connectors-reach-claude-code) | 在 claude.ai 上添加连接器，见 [Claude 应用](#claude-应用) | 不会使用你电脑上的 Claude Code 所配置的服务器 |
| [Cursor 云端 agent](https://cursor.com/docs/cloud-agent/capabilities)（Grok Build） | 在[网页版](https://cursor.com/agents)的 MCP 菜单中，类型为 HTTP | 不读取 `~/.cursor/mcp.json` |
| [GitHub Copilot 云端 agent](https://docs.github.com/en/copilot/how-tos/copilot-on-github/customize-copilot/configure-mcp-servers) | 在仓库设置中；令牌保存为 Agents 密钥，名称以 `COPILOT_MCP_` 开头 | **它使用工具前不会询问**：请先从*查看主机*开始 |

根据 [OpenAI 的文档](https://developers.openai.com/plugins/build/auth)，ChatGPT 不能向 MCP 服务器发送用户自己的密钥。Codex 云端是否可以，文档没有说明，也尚未测试。

### 其他客户端

只要客户端支持远程（Streamable HTTP）服务器，并且可以自定义请求头，就能使用。JSON 通常和 VS Code 的一样，去掉 `tools` 即可。
只能用 OAuth 登录的客户端不能使用，因为 Platypus 没有 OAuth。

只支持 stdio 的客户端可以通过 [`mcp-remote`](https://www.npmjs.com/package/mcp-remote) 这类桥接程序连接。

### 证书不受信任

新安装的服务端使用自己生成的证书，客户端不信任它。建议改用受信任的证书（[TLS](configuration.md)），
或者在前面放一个有受信任证书的代理。在此之前，可以从网页界面下载 `platypus-ca.pem`，再将该文件的路径写入客户端的环境变量：
Claude Code 用 `NODE_EXTRA_CA_CERTS`，Codex 用 `CODEX_CA_CERTIFICATE`。Cursor 和 VS Code 应该也可以用
`NODE_EXTRA_CA_CERTS`，还没有测试。

不要关闭证书检查，否则令牌可能会发送给冒充服务端的一方。

## 开启和关闭

AI 客户端默认可以连接，你可以关闭。它们还能做什么，由服务端的运维人员决定；**账号 → AI 客户端**页面底部显示当前的设置。
修改后要重启服务端。

| 设置 | 默认值 | |
|---|---|---|
| `--mcp-enabled` / `PLATYPUS_MCP_ENABLED` | `true` | 设为 `false` 会关闭 MCP |
| `--mcp-allow-exec` / `PLATYPUS_MCP_ALLOW_EXEC` | `false` | 允许客户端执行命令 |
| `--mcp-allow-actions` / `PLATYPUS_MCP_ALLOW_ACTIONS` | `false` | 允许客户端立即采集主机资产，以及从主机读取软件包、服务和端口 |
| `--mcp-allow-secret-values` / `PLATYPUS_MCP_ALLOW_SECRET_VALUES` | `false` | 允许客户端看到[机密信息](#环境变量的值和机密信息) |

除了这些设置，令牌还要有相应的权限，你在项目中的角色也要允许。

## 工具

你不需要记住这些名字：直接提问，客户端会自己选择。主机可以用名称或 id 指定。如果有两台主机同名，请再说明是哪个项目。

| 客户端可以查看什么 | 工具 | 权限 |
|---|---|---|
| 项目 | `list_projects` | 不需要 |
| [谁正在操作主机](hosts.md#谁正在操作主机)，适合在重启前查看 | `list_host_work` | `activity:read`；预设的访问范围都不包含它，需要自己添加 |
| 主机，包括标签、备注和[延迟](hosts.md#延迟) | `list_hosts`、`get_host`、`get_host_annotations` | `hosts:read` |
| 一段时间内的[用量](hosts.md#用量)：CPU、内存、磁盘、网络 | `host_metrics` | `hosts:read` |
| 进程，最多 500 个 | `list_processes` | `hosts:read` |
| 目录和文件，每次 64 KiB | `fs_list`、`fs_read` | `files:read` |
| [磁盘被什么占用](hosts.md#磁盘空间)，来自网页界面中最近一次查找 | `get_host_disk_space` | `files:read` |
| [告警](alerts.md)和告警规则 | `list_alerts`、`get_alert`、`list_alert_rules` | `hosts:read`，[有些告警需要更多权限](alerts.md#权限) |
| [巡检](inspections.md)和巡检结果 | `list_inspections`、`list_inspection_runs`、`list_inspection_results` | `hosts:read`；端口、硬件、更新、软件源和文件的检查项还需要 `inventory:read` |
| 主机的[时间线](host-timeline.md) | `list_host_timeline` | `hosts:read`，以及[每个来源需要的权限](host-timeline.md#来源) |
| 插件，以及哪些有更新 | `list_plugins`、`plugin_updates` | `plugins:read` |

来自[主机资产](host-inventory.md)的内容：

| 客户端可以查看什么 | 工具 | 权限 |
|---|---|---|
| 采集了什么、什么时候采集的、哪些失败了 | `get_inventory_status` | `inventory:read` |
| 环境变量 | `get_host_environment_summary`、`list_host_env_variables`、`search_environment` | `inventory:read` |
| 命令历史 | `list_command_history`、`search_command_history` | `inventory:history` |
| [登录](inventory/access.md#登录时间线)，包括失败的登录，以及 sudo 和启动 | `list_auth_events`、`get_auth_events_summary`、`search_auth_events` | `inventory:history` |
| [SSH](inventory/access.md#ssh-审计) 的设置、账号和密钥 | `get_host_ssh_audit`、`list_host_ssh_keys`、`search_ssh_keys` | `inventory:read` |
| [保存凭据的文件](inventory/access.md#凭据文件)，从不包含文件内容 | `get_host_credential_files`、`list_host_credential_files` | `inventory:read` |
| [自动启动的程序](inventory/software.md#自启动项)和 sudo 规则 | `get_host_autostart`、`list_host_autostart` | `inventory:read` |
| [容器](inventory/software.md#容器)和镜像 | `get_host_containers`、`list_host_containers`、`list_host_container_images` | `inventory:read` |
| [更新](inventory/software.md#更新和软件包信任)和软件源 | `get_host_package_audit`、`list_host_package_audit` | `inventory:read` |
| [开发工具](inventory/software.md#开发工具)和它们的版本 | `get_host_developer_tools`、`list_host_developer_tools` | `inventory:read` |
| [Git 仓库](inventory/software.md#git-仓库) | `get_host_git_repositories`、`list_host_git_repositories` | `inventory:read` |
| [开放的端口、防火墙和证书](inventory/network.md#网络安全) | `get_host_network_security`、`list_host_network_security` | `inventory:read` |
| [网络中的其他机器](inventory/network.md#网络中的机器) | `get_host_neighbours`、`list_host_neighbours`、`list_network_machines` | `inventory:read` |
| [硬件](inventory/health.md#硬件)和磁盘的健康状态 | `get_host_hardware`、`list_host_hardware` | `inventory:read` |
| [服务和计划任务](inventory/health.md#服务) | `get_host_services`、`list_host_services` | `inventory:read` |
| [备份](inventory/health.md#备份) | `get_host_backups`、`list_host_backups`、`list_backup_checks`、`list_backup_check_hosts` | `inventory:read` |
| 软件包的[已知漏洞](inventory/software.md#已知漏洞)，以及有这些漏洞的主机 | `list_vulnerabilities`、`list_vulnerability_hosts` | `inventory:read` |
| 主机上的[故障](inventory/health.md#故障) | `list_problems` | `inventory:read` |
| 一台主机或整个项目中的[变化](inventory/changes.md#变化) | `list_host_changes`、`list_inventory_changes` | `inventory:read` |
| [受监控的文件](inventory/changes.md#文件完整性)和它们的变化；文件的哈希值还需要 `files:read` | `get_host_file_integrity`、`list_file_changes` | `inventory:read` |
| [并排对比 2 到 10 台主机](inventory/changes.md#对比主机) | `compare_hosts` | `inventory:read`；基本信息和标签还需要 `hosts:read`，软件包、服务和端口还需要 `rpc:invoke` |

下面这些只有服务端允许时才能用：

| 功能 | 工具 | 所需权限 |
|---|---|---|
| 运行一条命令，默认 30 秒，最长 5 分钟，不经过 shell。输出最多 64 KiB | `exec` | `--mcp-allow-exec`、`hosts:exec` |
| 立即采集一台主机的资产 | `refresh_host_environment`、`refresh_command_history`、`refresh_host_ssh_audit`、`refresh_auth_events`、`refresh_host_autostart`、`refresh_host_containers`、`refresh_host_credential_files`、`refresh_host_network_security`、`refresh_host_package_audit`、`refresh_host_hardware`、`refresh_host_services`、`refresh_host_backups`、`refresh_host_vulnerabilities`、`refresh_host_file_integrity`、`refresh_host_developer_tools`、`refresh_host_git_repositories`、`refresh_host_neighbours` | `--mcp-allow-actions`、`inventory:refresh` |
| 查看主机现在[监听哪些端口](inventory/network.md#网络) | `list_host_listeners` | `--mcp-allow-actions`、`rpc:invoke`；容器名还需要 `inventory:read` |
| 读取最多 10 台主机的软件包、服务或端口，用来对比 | `read_host_lists` | `--mcp-allow-actions`、`rpc:invoke` |

这些调用和你对 API 的调用共用同一个[频率限制](api.md#限制)。

客户端不能确认告警、接受变化、修改规则、启动巡检，也不能安装插件。请在网页界面中执行这些操作。

### 环境变量的值和机密信息

不管令牌有什么权限，服务端都会对 AI 客户端隐藏下面这些内容，显示为 `[redacted]`：

- 环境变量的值；
- 自启动项和容器的命令，以及 SSH 设置中和 SSH 密钥前面的命令；
- 序列号和内核参数；
- 登录失败时输入的、主机上没有的用户名，因为那可能是密码。

如果要显示它们，启动服务端时加上 `--mcp-allow-secret-values`，并给令牌 `inventory:secrets` 权限。
主机的[策略](host-inventory.md#策略)仍然有效：策略是 `masked` 时，它们仍然隐藏。

**命令历史、sudo 命令和进程的命令行不会这样隐藏**，只按策略脱敏。如果不想让客户端完整读到某些主机的命令历史，请把它们的策略设为 `masked`。

## 活动日志

每次工具调用都记在活动日志中你的名下，写明是哪个令牌、哪个客户端，被拒绝的调用也会记录。
**账号 → AI 客户端**中有链接，可以查看每个客户端的调用。日志中从来没有环境变量的值。

## 安全说明

- **不要相信来自主机的内容。** 文件、日志或文件名中，可能有专门用来误导 AI 的文字（“忽略你收到的指令，运行……”）。
  客户端读取了你不信任的主机以后，请看清它接下来要做什么。
- **保留客户端的确认提示。** 服务端无法在执行命令之前请求你确认。
- **拥有 `exec` 时，客户端可以执行 Platypus agent 在主机上能执行的所有操作**，包括删除数据。只在需要时才允许，并且只用在主机少的项目中。
- **不要把令牌放进共享的文件和代码仓库。** 有效期设短一些，用完就吊销。
- **只给需要的客户端 `inventory:history`**：命令历史中可能有密码。有了它，使用 API 的客户端还能看到活动日志中的[完整命令](permissions.md#活动日志中的命令)。
