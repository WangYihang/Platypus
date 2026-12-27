# 与其他工具的区别

Platypus 由一个服务端和安装在各主机上的 agent 组成，用于在浏览器中管理一组主机。

**适合**以下情况：

- 主机位于 NAT 或防火墙之后，且不希望为其开放入站端口；
- 希望在自行部署的服务端上集中使用终端、文件传输、主机资产和告警；
- 多人共同管理主机，且各人的权限不同。

**不适合**以下情况：

- 需要用文件描述大量主机的目标状态并统一下发：请使用 Ansible；
- 不允许在主机上安装通常以 root 运行的程序；
- 需要单点登录、为每个人签发证书，或对数据库和 Kubernetes 的访问进行控制和审计；
- 需要经过长期使用检验或提供付费支持的产品。

本页关于其他产品的内容均来自其官方文档或代码仓库，核对日期为 2026 年 12 月 27 日，[来源](#来源)列于页末。
Platypus 部分以 2.2.0 版为准。

## 概览

| | Platypus | SSH | Ansible | Teleport | MeshCentral | JumpServer |
|---|---|---|---|---|---|---|
| 主机是否需要接受入站连接 | 不需要，由 agent 连接服务端 | 需要，可经由跳板机 | 需要，通常为 SSH | 不需要，由其 agent 连接代理服务 | 不需要，由其 agent 连接服务端 | 需要，来自服务端或主机附近的网关 |
| 主机上需要安装 | agent，通常以 root 运行 | SSH 服务 | 无需 agent，多数模块需要 Python | agent，或经过配置的 OpenSSH | agent；同一网络内使用 SSH、RDP、VNC 时可不安装 | 无需 agent，使用 SSH、RDP、VNC 等协议 |
| 重复性配置 | 手动或定时执行脚本，不描述目标状态 | 自行编写脚本 | 主要用途：用 playbook 描述目标状态 | 主要用于访问控制 | 主要用于远程控制 | 脚本和 playbook，可定时执行 |
| 浏览器终端和会话录制 | 均支持 | 在本地终端中运行 | 命令行工具；AWX 提供网页界面，但已暂停发布新版本 | 均支持 | 均支持 | 均支持 |
| 远程桌面 | RDP 和 VNC，默认关闭 | – | – | Windows 和 Linux | 支持 | RDP 和 VNC |
| 主机资产、告警、资源用量 | 均支持，主机资产大多仅限 Linux | 取决于自行编写的脚本 | 执行 playbook 时收集主机信息 | 资源列表和审计事件 | 硬件和网络信息；设备上线或离线时发送邮件 | 资产列表（含硬件信息）和审计记录 |
| 权限管理 | 按项目分配角色，可限定部分主机或主机上的某个用户 | 各主机上的账号和密钥 | 取决于登录主机所用的账号 | 角色，以及临时权限申请 | 按用户和设备组分配权限 | 角色和资产授权；自定义角色需企业版 |
| 许可证 | LGPL-3.0，无付费版 | BSD 类许可证（OpenSSH） | GPL-3.0；红帽提供基于它的付费平台 | 源代码为 AGPL-3.0；官方编译的社区版仅限员工少于 100 人且年收入低于 1000 万美元的公司使用；有付费版 | Apache-2.0 | GPL-3.0，社区版最多管理 5000 个资产；有付费版 |
| 起始时间和维护者 | 第 2 版始于 2026 年 12 月，一名维护者 | 1999 年，OpenBSD 项目 | 1.0 版发布于 2013 年；贡献者超过 5000 人，由红帽赞助 | 2015 年，公司维护 | 2017 年发布到 npm，社区维护 | 2014 年，公司维护（飞致云） |

## SSH

配合密钥、`tmux` 和少量脚本使用时，SSH 无需另外部署服务端，也不会增加需要保护的系统。

- **适合使用 SSH**：主机数量少且可以直接访问，登录的人也不多。
- **适合使用 Platypus**：主机无法从外部访问，或需要了解主机上有什么、谁执行过什么操作、发生了哪些变化。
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
Platypus 使用密码和[第二步验证](hardening.md#第二步验证)登录，不支持单点登录；对数据库仅提供[端口转发](port-forwarding.md)，不记录查询内容。

- **适合使用 Teleport**：以访问控制为重点，需要身份管理、短期授权、审计和多种协议。
- **适合使用 Platypus**：以主机管理为重点，需要了解主机上运行着什么、哪些出现故障、哪些需要更新。
- **同时使用**：通过 Teleport 登录主机；在 Platypus 中分配只能查看主机资产和告警、不能打开终端的[角色](permissions.md#内置角色)。

## MeshCentral

MeshCentral 同样采用由 agent 连接自建服务端的方式，主要用于远程控制计算机。对支持 Intel AMT 的设备，
可以在操作系统未运行时开机和关机。

- **适合使用 MeshCentral**：为 Windows、macOS 或 Linux 计算机的使用者提供远程协助。
- **适合使用 Platypus**：主机以 Linux 服务器为主，主机资产、安全检查和告警比远程桌面更重要。
- **同时使用**：用 MeshCentral 管理办公计算机，用 Platypus 管理服务器。

## JumpServer

JumpServer 是堡垒机：用户经由它访问主机、网络设备、数据库和 Kubernetes，会话由它记录。
它还可以托管这些系统的账号，并拦截指定的命令。Platypus 没有这两项功能。

- **适合使用 JumpServer**：所有访问都必须经过统一的入口并接受审计，或有大量网络设备和数据库。
- **适合使用 Platypus**：服务端无法访问主机，或除登录记录外还需要了解主机的更多信息。
- **同时使用**：与 Teleport 类似，通过 JumpServer 访问主机，在 Platypus 中查看主机资产和告警。

## 监控系统

Prometheus（配合 Grafana）和 Zabbix 可以采集多种系统以及自有应用的指标，并对任意指标设置告警规则。
Platypus 只记录主机的 CPU、内存、磁盘和网络用量，[告警规则的种类](alerts.md#规则)是固定的，不能替代监控系统。
Platypus 也不执行备份，只[检查备份是否存在](inventory/health.md#备份)。

## Platypus 的局限

- **项目较新**：第 2 版是全新的程序，2026 年 12 月发布，由一名维护者维护。
  仅[最新的次版本](../../SECURITY.md#supported-versions)会收到修复。
- **服务端可以在所有主机上执行命令**：控制了服务端，就控制了所有主机。请像保护跳板机一样保护服务端，参见[安全加固](hardening.md)。
- **访问依赖服务端**：服务端停止运行时，无法通过 Platypus 访问主机。重要的主机请保留其他访问途径。
- **主机资产大多仅限 Linux**：Windows 和 macOS 支持的功能参见[兼容性](https://platypus.overflow.host/zh/platforms/)。
- **主机数量**：超过 1000 台主机的情况[尚未测量](performance.md)。

## 来源

以下页面除特别注明外均为英文。

- SSH：[ssh(1)](https://man.openbsd.org/ssh.1)、[OpenSSH](https://www.openssh.org/)、[历史](https://www.openssh.org/history.html)
- Ansible：[简介](https://docs.ansible.com/projects/ansible/latest/getting_started/introduction.html)、[安装要求](https://docs.ansible.com/projects/ansible/latest/installation_guide/intro_installation.html)、[分批执行](https://docs.ansible.com/projects/ansible/latest/playbook_guide/playbooks_strategies.html)、[主机信息](https://docs.ansible.com/projects/ansible/latest/playbook_guide/playbooks_vars_facts.html)、[代码仓库](https://github.com/ansible/ansible)、[AWX](https://github.com/ansible/awx)、[红帽的平台](https://www.redhat.com/en/technologies/management/ansible/pricing)、[版本](https://pypi.org/project/ansible/#history)
- Teleport：[各版本的功能](https://goteleport.com/docs/feature-matrix/)、[agent](https://goteleport.com/docs/reference/architecture/agents/)、[无 agent 模式](https://goteleport.com/docs/enroll-resources/server-access/openssh/openssh-agentless/)、[会话录制](https://goteleport.com/docs/reference/architecture/session-recording/)、[桌面](https://goteleport.com/docs/enroll-resources/desktop-access/)、[许可证](https://goteleport.com/blog/teleport-community-license/)、[代码仓库](https://github.com/gravitational/teleport)
- MeshCentral：[文档](https://docs.meshcentral.com/)、[使用指南](https://docs.meshcentral.com/meshcentral/)、[设计](https://docs.meshcentral.com/design/)、[设备页面](https://docs.meshcentral.com/meshcentral/devicetabs/)、[权限](https://docs.meshcentral.com/meshctrl/)、[配置项](https://github.com/Ylianst/MeshCentral/blob/master/meshcentral-config-schema.json)、[版本](https://www.npmjs.com/package/meshcentral)
- JumpServer：[代码仓库](https://github.com/jumpserver/jumpserver)、[架构](https://www.jumpserver.com/docs/operations/architecture)、[网域和网关](https://www.jumpserver.com/docs/features/console/assets/zones)、[连接方式](https://www.jumpserver.com/docs/features/workbench/web-terminal/asset-connection)、[作业](https://www.jumpserver.com/docs/features/workbench/job-center/jobs)、[角色](https://www.jumpserver.com/docs/features/system-settings/general/roles)、[账号](https://www.jumpserver.com/docs/features/console/accounts)、[命令过滤](https://www.jumpserver.com/docs/features/console/policies/acls/command-filter)、[版本对比](https://www.jumpserver.com/docs/reference/compare-editions)、[产品介绍（中文）](https://docs.fit2cloud.com/jumpserver/v4/)
- 监控系统：[Prometheus](https://prometheus.io/docs/introduction/overview/)、[配合 Grafana](https://prometheus.io/docs/visualization/grafana/)、[Zabbix](https://www.zabbix.com/documentation/current/en/manual/introduction/about)
