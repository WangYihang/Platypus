# 与其他工具的区别

Platypus 由一个服务端和安装在各主机上的 agent 组成，用于在浏览器中管理一组主机。

**适合**以下情况：

- 主机位于 NAT 或防火墙之后，且不希望为其开放入站端口；
- 希望在自行部署的服务端上集中使用终端、文件传输、远程桌面、主机资产和告警；
- 多人共同管理主机，且各人的权限不同。

**不适合**以下情况：

- 需要用文件描述大量主机的目标状态并统一下发：请使用 Ansible；
- 不允许在主机上安装通常以 root 运行的程序；
- 需要单点登录、为每个人签发证书，或对数据库和 Kubernetes 的访问进行控制和审计；
- 需要经过长期使用检验或提供付费支持的产品。

本页关于其他产品的内容均来自其官方文档或代码仓库，核对日期为 2026 年 12 月 27 日至 28 日，[来源](#来源)列于页末。
Platypus 部分以 2.9.0 版为准。

## 概览

| | Platypus | SSH | Ansible | Teleport | MeshCentral | JumpServer |
|---|---|---|---|---|---|---|
| 主机上安装 | agent | SSH 服务 | Python | agent 或 OpenSSH | 通常为 agent | 无 agent |
| 主要用途 | 管理主机 | 远程登录 | 批量配置 | 访问控制 | 远程控制 | 访问审计 |

## 功能对比

Teleport 和 JumpServer 以免费的社区版为准，Ansible 仅指命令行工具，
不包括提供网页界面的 AWX 和红帽平台。

- **✓ 支持**：提供该功能。
- **◐ 部分**：仅部分支持，或需要自行配置，说明见各表下方。
- **◇ 付费版**：仅付费版提供。
- **– 无**：不属于该工具的用途，或其文档未提及。

### 连接主机

| | Platypus | SSH | Ansible | Teleport | MeshCentral | JumpServer |
|---|---|---|---|---|---|---|
| 主机无需开放入站端口 | ✓ 支持 | – 无 | ◐ 部分 | ✓ 支持 | ✓ 支持 | – 无 |
| 经由其他主机连接 | ✓ 支持 | ◐ 部分 | ◐ 部分 | ◐ 部分 | ◐ 部分 | ◐ 部分 |
| 不依赖操作系统的开机 | – 无 | – 无 | ◐ 部分 | – 无 | ✓ 支持 | – 无 |

- **入站端口**：Teleport 和 MeshCentral 使用 agent 时无需开放；两者也可连接未安装 agent 的主机。Ansible 可用 `ansible-pull` 由各主机自行获取 playbook。JumpServer 或其网关必须能访问主机。
- **经由其他主机**：无法直接连接服务端的 Platypus 主机会[通过其他主机连接](hosts-behind-hosts.md)，路径失效时自动切换；此功能默认关闭。SSH 和 Ansible 需配置跳板机，JumpServer 需配置网关，Teleport 需在该网络中另行部署集群，MeshCentral 需指定用于中继的 agent。
- **开机**：MeshCentral 使用 Intel AMT，Ansible 提供 IPMI 模块。

### 操作主机

| | Platypus | SSH | Ansible | Teleport | MeshCentral | JumpServer |
|---|---|---|---|---|---|---|
| 网页终端 | ✓ 支持 | – 无 | – 无 | ✓ 支持 | ✓ 支持 | ✓ 支持 |
| 使用自己的 `ssh` 客户端 | ✓ 支持 | ✓ 支持 | – 无 | ✓ 支持 | ◐ 部分 | ✓ 支持 |
| 远程桌面 | ✓ 支持 | ◐ 部分 | – 无 | ✓ 支持 | ✓ 支持 | ✓ 支持 |
| 文件传输 | ✓ 支持 | ✓ 支持 | ✓ 支持 | ✓ 支持 | ✓ 支持 | ✓ 支持 |
| 在多台主机上执行同一条命令 | ✓ 支持 | – 无 | ✓ 支持 | ✓ 支持 | ✓ 支持 | ✓ 支持 |
| 通过 MCP 接入 AI 客户端 | ✓ 支持 | – 无 | ◐ 部分 | ◐ 部分 | – 无 | ◐ 部分 |

- **自己的 `ssh` 客户端**：[使用 Platypus 时](ssh-tools.md)，主机无需 SSH 服务。MeshCentral Router 将端口转发到主机的 SSH 服务。
- **远程桌面**：[Platypus](remote-desktop.md) 默认关闭此功能，且主机上须已有 RDP 或 VNC。SSH 可通过 X11 转发显示单个窗口。
- **MCP**：[Platypus](mcp.md) 提供主机、文件和主机资产，授权后还可执行命令。Ansible 开发工具的 MCP 服务可运行 playbook，目前为技术预览。Teleport 可代理 MCP 服务、数据库和 Kubernetes。JumpServer 另有用于其 API 的 MCP 服务。

### 了解主机状态

| | Platypus | SSH | Ansible | Teleport | MeshCentral | JumpServer |
|---|---|---|---|---|---|---|
| 软件、服务和容器清单 | ✓ 支持 | – 无 | ◐ 部分 | – 无 | ◐ 部分 | ◐ 部分 |
| 已知漏洞检查 | ✓ 支持 | – 无 | – 无 | – 无 | – 无 | – 无 |
| 告警：主机离线、磁盘将满 | ✓ 支持 | – 无 | – 无 | – 无 | ◐ 部分 | – 无 |
| 搜索多台主机的日志 | ✓ 支持 | – 无 | – 无 | – 无 | – 无 | – 无 |

- **清单**：Ansible 的模块可在运行时读取软件包、服务和 Docker 容器，但不保存清单。MeshCentral 可显示单台设备的硬件和已安装的程序。JumpServer 可读取硬件和系统信息。
- **漏洞**：Platypus 将[部分 Linux 发行版](inventory/software.md#已知漏洞)的软件包与其漏洞数据比对，默认关闭。
- **告警**：Platypus 可[预计磁盘写满的时间](hosts.md#预计磁盘写满时间)；主机离线的[规则](alerts.md#规则)默认关闭。MeshCentral 可在设备连接或断开时发送通知。
- **日志**：Platypus 一次最多[搜索 100 台 Linux 主机](hosts.md#搜索日志)，不保存日志，不能替代日志平台。

### 控制和审计

| | Platypus | SSH | Ansible | Teleport | MeshCentral | JumpServer |
|---|---|---|---|---|---|---|
| 终端和桌面的录制 | ✓ 支持 | – 无 | – 无 | ✓ 支持 | ✓ 支持 | ✓ 支持 |
| 限定可访问的主机 | ✓ 支持 | ◐ 部分 | – 无 | ✓ 支持 | ✓ 支持 | ✓ 支持 |
| 自定义角色 | ✓ 支持 | – 无 | – 无 | ✓ 支持 | ◐ 部分 | ◇ 付费版 |
| 单点登录 | – 无 | ◐ 部分 | – 无 | ◐ 部分 | ✓ 支持 | ◐ 部分 |
| 访问数据库和 Kubernetes | ◐ 部分 | ◐ 部分 | – 无 | ✓ 支持 | ◐ 部分 | ✓ 支持 |
| 目标状态管理 | – 无 | – 无 | ✓ 支持 | – 无 | – 无 | ◐ 部分 |

- **录制**：Platypus 录制[终端](terminal.md#录像)（包括自己的 `ssh` 客户端打开的终端）和[桌面](remote-desktop.md#录像)，不录制 `scp`、VS Code 和[不带终端的命令](ssh-tools.md#录像范围)。
- **限定主机**：[Platypus](permissions.md#只访问项目中的部分主机) 和 Teleport 按标签限定，MeshCentral 按设备组限定，JumpServer 按资产和节点限定。SSH 取决于各主机上的账号和密钥。
- **角色**：MeshCentral 可向用户或用户组逐项授予权限。JumpServer 的自定义角色需企业版。
- **单点登录**：SSH 可使用 Kerberos。Teleport 社区版支持 GitHub，JumpServer 社区版支持 LDAP 和 CAS；OIDC、SAML 等其他方式需付费版。Platypus 使用密码和[第二步验证](hardening.md#第二步验证)登录。
- **数据库和 Kubernetes**：Teleport 和 JumpServer 可控制并记录访问本身。Platypus、SSH 和 MeshCentral 仅提供[端口转发](port-forwarding.md)。
- **目标状态**：JumpServer 可将 Ansible playbook 作为作业运行。

## 许可证和版本

| | 许可证 | 维护 | 免费版的限制 |
|---|---|---|---|
| Platypus | LGPL-3.0 | 一名维护者；2.x 版本始于 2026 年 12 月 | 无付费版 |
| SSH（OpenSSH） | BSD 类许可证 | OpenBSD 项目，始于 1999 年 | 无付费版 |
| Ansible | GPL-3.0 | 红帽赞助；1.0 版发布于 2013 年 | 命令行工具无限制；红帽另有付费平台。网页界面 AWX 已暂停发布新版本 |
| Teleport | 源代码为 AGPL-3.0，官方编译的程序为商业许可证 | 由公司维护，2015 年开源 | 官方编译的社区版仅供员工少于 100 人且年收入低于 1000 万美元的公司免费使用 |
| MeshCentral | Apache-2.0 | 社区维护，2017 年发布到 npm | 无付费版 |
| JumpServer | GPL-3.0 | 飞致云，始于 2014 年 | 最多管理 5,000 个资产，部分功能需企业版 |

## 性能

本页不比较速度，因为尚未测量其他产品。以下数据仅针对 Platypus，来自[项目自行进行的测量](performance.md)：

- **一个服务端管理 5,000 台主机**：使用 PostgreSQL。主机为模拟主机，与服务端和数据库共用一台 4 核机器；仅测量一次，
  不含一年的历史数据。服务端内存最高 [2.3 GB](performance.md#5000-台主机)。
- **在 500 台主机上执行一条命令：3.3 秒**，来自同一次测量。
- **单个 agent 的内存：通常 32 至 33 MB**，在繁忙的主机上[最高 99 MB](performance.md#一个-agent)。

## SSH

配合密钥、`tmux` 和少量脚本使用时，SSH 无需另外部署服务端，也不会增加需要保护的系统。

- **适合使用 SSH**：主机数量少且可以直接访问，登录的人也不多。
- **适合使用 Platypus**：主机无法从外部访问，或需要了解主机上的内容、操作者及其操作，以及发生的变化。自己的 `ssh`、`scp` 和
  VS Code [同样可以连接这些主机](ssh-tools.md)。
- **同时使用**：保留 SSH 作为服务端或 agent 停止运行时的备用途径。Platypus 可列出各主机的
  [SSH 密钥和配置](inventory/access.md#ssh-审计)。

## Ansible

playbook 描述主机应有的状态，重复执行时不会改动已符合要求的部分；还可分批处理主机，并在失败过多时停止。
Platypus 提供[脚本](scripts.md)和[批量命令](hosts.md#批量操作)，执行后显示每台主机的输出，但不描述目标状态。

- **适合使用 Ansible**：反复将多台主机配置成一致的状态，或发布新版本。Ansible 更擅长这类工作。
- **适合使用 Platypus**：查看主机、排查故障、打开终端，或在出现问题时接收告警。
- **同时使用**：由 Ansible 配置主机，在 Platypus 中查看主机状态和[变化](inventory/changes.md)。

## Teleport

Teleport 为每个人签发短期证书，并对 SSH、Kubernetes、数据库、Web 应用和桌面的访问进行控制和记录。
Platypus 使用密码和[第二步验证](hardening.md#第二步验证)登录，不支持单点登录。Platypus 可[录制终端和桌面](terminal.md#录像)；
对数据库仅提供[端口转发](port-forwarding.md)，不记录查询内容。

- **适合使用 Teleport**：以访问控制为重点，需要身份管理、短期授权、审计和多种协议。
- **适合使用 Platypus**：以主机管理为重点，需要了解主机上运行着什么、哪些出现故障、哪些需要更新。
- **同时使用**：通过 Teleport 登录主机；在 Platypus 中分配只能查看主机资产和告警、不能打开终端的[角色](permissions.md#内置角色)。

## MeshCentral

MeshCentral 同样采用由 agent 连接自建服务端的方式，主要用于远程控制计算机。对支持 Intel AMT 的设备，
可以在操作系统未运行时开机和关机。Platypus 也可显示[主机的桌面](remote-desktop.md)，并支持与同事[共享桌面](remote-desktop.md#共享桌面)，
但不会安装桌面，主机上须已有 RDP 或 VNC 服务。

- **适合使用 MeshCentral**：为 Windows、macOS 或 Linux 计算机的使用者提供远程协助。
- **适合使用 Platypus**：主机以 Linux 服务器为主，主机资产、安全检查和告警比远程桌面更重要。
- **同时使用**：用 MeshCentral 管理办公计算机，用 Platypus 管理服务器。

## JumpServer

JumpServer 是堡垒机：用户经由它访问主机、网络设备、数据库和 Kubernetes，会话由它记录。
它还可以托管这些系统的账号，并拦截指定的命令。Platypus 没有这两项功能，但可录制终端和桌面，
并可限定成员只访问[带有指定标签的主机](permissions.md#只访问项目中的部分主机)。

- **适合使用 JumpServer**：所有访问都必须经过统一的入口并接受审计，或有大量网络设备和数据库。
- **适合使用 Platypus**：服务端无法访问主机，或除登录记录外还需要了解主机的更多信息。
- **同时使用**：与 Teleport 类似，通过 JumpServer 访问主机，在 Platypus 中查看主机资产和告警。

## 监控系统

Prometheus（配合 Grafana）和 Zabbix 可以采集多种系统以及自有应用的指标，并对任意指标设置告警规则。日志平台可以集中保存各系统的日志。
Platypus 只记录主机的 CPU、内存、磁盘和网络用量，[告警规则的种类](alerts.md#规则)是固定的；
[日志搜索](hosts.md#搜索日志)直接在主机上进行，不保存日志。Platypus 不能替代监控系统和日志平台。
Platypus 也不执行备份，只[检查备份是否存在](inventory/health.md#备份)。

## Platypus 的局限

- **项目较新**：2.x 版本是全新的程序，2026 年 12 月发布，由一名维护者维护。
  仅[最新的次版本](../../SECURITY.md#supported-versions)会收到修复。
- **服务端可以在所有主机上执行命令**：控制了服务端，就控制了所有主机。请像保护跳板机一样保护服务端，参见[安全加固](hardening.md)。
- **访问依赖服务端**：服务端停止运行时，无法通过 Platypus 访问主机。重要的主机请保留其他访问途径。
- **主机资产大多仅限 Linux**：Windows 和 macOS 支持的功能参见[兼容性](https://platypus.overflow.host/zh/platforms/)。
- **部分功能默认关闭**：远程桌面、端口转发、经由其他主机连接和漏洞检查，需由管理员开启。
- **并非所有操作都会录制**：用 `scp` 复制的文件、VS Code 中的操作和不带终端的命令的输出[不会录制](ssh-tools.md#录像范围)。
- **主机数量**：超过 5,000 台主机的情况[尚未测量](performance.md)；5,000 台主机仅使用 PostgreSQL 和模拟主机测量过一次。
  从 500 台主机起，建议使用 [PostgreSQL](performance.md#sqlite-还是-postgresql)。

## 来源

以下页面除特别注明外均为英文。

- SSH：[ssh(1)](https://man.openbsd.org/ssh.1)、[OpenSSH](https://www.openssh.org/)、[历史](https://www.openssh.org/history.html)、[ssh_config(5)](https://man.openbsd.org/ssh_config.5)
- Ansible：[简介](https://docs.ansible.com/projects/ansible/latest/getting_started/introduction.html)、[安装要求](https://docs.ansible.com/projects/ansible/latest/installation_guide/intro_installation.html)、[分批执行](https://docs.ansible.com/projects/ansible/latest/playbook_guide/playbooks_strategies.html)、[代码仓库](https://github.com/ansible/ansible)、[AWX](https://github.com/ansible/awx)、[红帽的平台](https://www.redhat.com/en/technologies/management/ansible/pricing)、[版本](https://pypi.org/project/ansible/#history)、[`ansible-pull`](https://docs.ansible.com/projects/ansible/latest/cli/ansible-pull.html)、[跳板机](https://docs.ansible.com/projects/ansible/latest/reference_appendices/faq.html)、[临时命令](https://docs.ansible.com/projects/ansible/latest/command_guide/intro_adhoc.html)、[复制文件](https://docs.ansible.com/projects/ansible/latest/collections/ansible/builtin/copy_module.html)、[取回文件](https://docs.ansible.com/projects/ansible/latest/collections/ansible/builtin/fetch_module.html)、[软件包](https://docs.ansible.com/projects/ansible/latest/collections/ansible/builtin/package_facts_module.html)、[服务](https://docs.ansible.com/projects/ansible/latest/collections/ansible/builtin/service_facts_module.html)、[容器](https://docs.ansible.com/projects/ansible/latest/collections/community/docker/docker_host_info_module.html)、[IPMI](https://docs.ansible.com/projects/ansible/latest/collections/community/general/ipmi_power_module.html)、[MCP](https://docs.ansible.com/projects/vscode-ansible/mcp/)
- Teleport：[各版本的功能](https://goteleport.com/docs/feature-matrix/)、[agent](https://goteleport.com/docs/reference/architecture/agents/)、[无 agent 模式](https://goteleport.com/docs/enroll-resources/server-access/openssh/openssh-agentless/)、[会话录制](https://goteleport.com/docs/reference/architecture/session-recording/)、[桌面](https://goteleport.com/docs/enroll-resources/desktop-access/)、[许可证](https://goteleport.com/blog/teleport-community-license/)、[代码仓库](https://github.com/gravitational/teleport)、[受信任集群](https://goteleport.com/docs/reference/architecture/trustedclusters/)、[网页界面](https://goteleport.com/docs/connect-your-client/teleport-clients/web-ui/)、[`tsh`](https://goteleport.com/docs/connect-your-client/teleport-clients/tsh/)、[自己的 SSH 客户端](https://goteleport.com/docs/connect-your-client/third-party/vscode/)、[按标签授权](https://goteleport.com/docs/enroll-resources/server-access/rbac/)、[桌面录制](https://goteleport.com/docs/enroll-resources/desktop-access/reference/sessions/)、[MCP](https://goteleport.com/docs/enroll-resources/mcp-access/)
- MeshCentral：[文档](https://docs.meshcentral.com/)、[使用指南](https://docs.meshcentral.com/meshcentral/)、[设计](https://docs.meshcentral.com/design/)、[配置项](https://github.com/Ylianst/MeshCentral/blob/master/meshcentral-config-schema.json)、[版本](https://www.npmjs.com/package/meshcentral)、[设备页面](https://docs.meshcentral.com/meshcentral/devicetabs/)、[MeshCentral Router](https://docs.meshcentral.com/meshrouter/)、[MeshCtrl](https://docs.meshcentral.com/meshctrl/)、[Intel AMT](https://docs.meshcentral.com/intelamt/)、[在多台设备上执行命令](https://github.com/Ylianst/MeshCentral/blob/master/meshuser.js)、[已安装的程序](https://github.com/Ylianst/MeshCentral/blob/master/agents/meshcore.js)
- JumpServer：[代码仓库](https://github.com/jumpserver/jumpserver)、[架构](https://www.jumpserver.com/docs/operations/architecture)、[网域和网关](https://www.jumpserver.com/docs/features/console/assets/zones)、[连接方式](https://www.jumpserver.com/docs/features/workbench/web-terminal/asset-connection)、[角色](https://www.jumpserver.com/docs/features/system-settings/general/roles)、[账号](https://www.jumpserver.com/docs/features/console/accounts)、[命令过滤](https://www.jumpserver.com/docs/features/console/policies/acls/command-filter)、[版本对比](https://www.jumpserver.com/docs/reference/compare-editions)、[产品介绍（中文）](https://docs.fit2cloud.com/jumpserver/v4/)、[会话和录像](https://www.jumpserver.com/docs/features/audits/sessions/asset-sessions)、[授权](https://www.jumpserver.com/docs/features/console/policies/authorizations)、[批量命令](https://www.jumpserver.com/docs/features/workbench/job-center/adhoc)、[playbook](https://www.jumpserver.com/docs/features/workbench/job-center/jobs)、[平台](https://www.jumpserver.com/docs/features/system-settings/general/platforms)、[MCP 服务](https://github.com/jumpserver/mcp)
- 监控系统：[Prometheus](https://prometheus.io/docs/introduction/overview/)、[配合 Grafana](https://prometheus.io/docs/visualization/grafana/)、[Zabbix](https://www.zabbix.com/documentation/current/en/manual/introduction/about)
