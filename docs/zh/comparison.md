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
| 入站连接 | 不需要 | 需要 | 需要 | 不需要 | 不需要 | 需要 |
| 主机上安装 | agent | SSH 服务 | Python | agent 或 OpenSSH | 通常为 agent | 无 agent |
| 主要用途 | 管理主机 | 远程登录 | 批量配置 | 访问控制 | 远程控制 | 访问审计 |
| 网页终端和录制 | 支持 | – | – | 支持 | 支持 | 支持 |
| 远程桌面 | 默认关闭 | – | – | 支持 | 支持 | 支持 |

“入站连接”指主机是否需要接受来自外部的连接；“–”表示不属于该工具的用途。

## SSH

配合密钥、`tmux` 和少量脚本使用时，SSH 无需另外部署服务端，也不会增加需要保护的系统。

- **适合使用 SSH**：主机数量少且可以直接访问，登录的人也不多。
- **适合使用 Platypus**：主机无法从外部访问，或需要了解主机上有什么、谁执行过什么操作、发生了哪些变化。
- **同时使用**：保留 SSH 作为服务端或 agent 停止运行时的备用途径。Platypus 可列出各主机的
  [SSH 密钥和配置](inventory/access.md#ssh-审计)。

许可证和维护：OpenSSH 采用 BSD 类许可证，始于 1999 年，由 OpenBSD 项目维护。

## Ansible

playbook 描述主机应有的状态，重复执行时不会改动已符合要求的部分；还可分批处理主机，并在失败过多时停止。
Platypus 提供[脚本](scripts.md)和[批量命令](hosts.md#批量操作)，执行后显示每台主机的输出，但不描述目标状态。

- **适合使用 Ansible**：反复将多台主机配置成一致的状态，或发布新版本。Ansible 更擅长这类工作。
- **适合使用 Platypus**：查看主机、排查故障、打开终端，或在出现问题时接收告警。
- **同时使用**：由 Ansible 配置主机，在 Platypus 中查看主机状态和[变化](inventory/changes.md)。

许可证和维护：GPL-3.0，1.0 版发布于 2013 年，由红帽赞助；红帽另有付费平台。网页界面 AWX 已暂停发布新版本。

## Teleport

Teleport 为每个人签发短期证书，并对 SSH、Kubernetes、数据库、Web 应用和桌面的访问进行控制和记录。
Platypus 使用密码和[第二步验证](hardening.md#第二步验证)登录，不支持单点登录；对数据库仅提供[端口转发](port-forwarding.md)，不记录查询内容。

- **适合使用 Teleport**：以访问控制为重点，需要身份管理、短期授权、审计和多种协议。
- **适合使用 Platypus**：以主机管理为重点，需要了解主机上运行着什么、哪些出现故障、哪些需要更新。
- **同时使用**：通过 Teleport 登录主机；在 Platypus 中分配只能查看主机资产和告警、不能打开终端的[角色](permissions.md#内置角色)。

许可证和维护：源代码为 AGPL-3.0，2015 年开源，由公司维护，有付费版。官方编译的社区版仅限员工少于 100 人且年收入低于 1000 万美元的公司使用。

## MeshCentral

MeshCentral 同样采用由 agent 连接自建服务端的方式，主要用于远程控制计算机。对支持 Intel AMT 的设备，
可以在操作系统未运行时开机和关机。

- **适合使用 MeshCentral**：为 Windows、macOS 或 Linux 计算机的使用者提供远程协助。
- **适合使用 Platypus**：主机以 Linux 服务器为主，主机资产、安全检查和告警比远程桌面更重要。
- **同时使用**：用 MeshCentral 管理办公计算机，用 Platypus 管理服务器。

许可证和维护：Apache-2.0，2017 年发布到 npm，由社区维护。

## JumpServer

JumpServer 是堡垒机：用户经由它访问主机、网络设备、数据库和 Kubernetes，会话由它记录。
它还可以托管这些系统的账号，并拦截指定的命令。Platypus 没有这两项功能。

- **适合使用 JumpServer**：所有访问都必须经过统一的入口并接受审计，或有大量网络设备和数据库。
- **适合使用 Platypus**：服务端无法访问主机，或除登录记录外还需要了解主机的更多信息。
- **同时使用**：与 Teleport 类似，通过 JumpServer 访问主机，在 Platypus 中查看主机资产和告警。

许可证和维护：GPL-3.0，始于 2014 年，由飞致云维护。社区版最多管理 5000 个资产；自定义角色等功能需付费的企业版。

## 监控系统

Prometheus（配合 Grafana）和 Zabbix 可以采集多种系统以及自有应用的指标，并对任意指标设置告警规则。
Platypus 只记录主机的 CPU、内存、磁盘和网络用量，[告警规则的种类](alerts.md#规则)是固定的，不能替代监控系统。
Platypus 也不执行备份，只[检查备份是否存在](inventory/health.md#备份)。

## Platypus 的局限

- **项目较新**：第 2 版是全新的程序，2026 年 12 月发布，由一名维护者维护。许可证为 LGPL-3.0，无付费版。
  仅[最新的次版本](../../SECURITY.md#supported-versions)会收到修复。
- **服务端可以在所有主机上执行命令**：控制了服务端，就控制了所有主机。请像保护跳板机一样保护服务端，参见[安全加固](hardening.md)。
- **访问依赖服务端**：服务端停止运行时，无法通过 Platypus 访问主机。重要的主机请保留其他访问途径。
- **主机资产大多仅限 Linux**：Windows 和 macOS 支持的功能参见[兼容性](https://platypus.overflow.host/zh/platforms/)。
- **主机数量**：超过 5,000 台主机的情况[尚未测量](performance.md)；超过 1,000 台时，仅使用 PostgreSQL 和模拟主机测量过一次。

## 来源

以下页面除特别注明外均为英文。

- SSH：[ssh(1)](https://man.openbsd.org/ssh.1)、[OpenSSH](https://www.openssh.org/)、[历史](https://www.openssh.org/history.html)
- Ansible：[简介](https://docs.ansible.com/projects/ansible/latest/getting_started/introduction.html)、[安装要求](https://docs.ansible.com/projects/ansible/latest/installation_guide/intro_installation.html)、[分批执行](https://docs.ansible.com/projects/ansible/latest/playbook_guide/playbooks_strategies.html)、[代码仓库](https://github.com/ansible/ansible)、[AWX](https://github.com/ansible/awx)、[红帽的平台](https://www.redhat.com/en/technologies/management/ansible/pricing)、[版本](https://pypi.org/project/ansible/#history)
- Teleport：[各版本的功能](https://goteleport.com/docs/feature-matrix/)、[agent](https://goteleport.com/docs/reference/architecture/agents/)、[无 agent 模式](https://goteleport.com/docs/enroll-resources/server-access/openssh/openssh-agentless/)、[会话录制](https://goteleport.com/docs/reference/architecture/session-recording/)、[桌面](https://goteleport.com/docs/enroll-resources/desktop-access/)、[许可证](https://goteleport.com/blog/teleport-community-license/)、[代码仓库](https://github.com/gravitational/teleport)
- MeshCentral：[文档](https://docs.meshcentral.com/)、[使用指南](https://docs.meshcentral.com/meshcentral/)、[设计](https://docs.meshcentral.com/design/)、[配置项](https://github.com/Ylianst/MeshCentral/blob/master/meshcentral-config-schema.json)、[版本](https://www.npmjs.com/package/meshcentral)
- JumpServer：[代码仓库](https://github.com/jumpserver/jumpserver)、[架构](https://www.jumpserver.com/docs/operations/architecture)、[网域和网关](https://www.jumpserver.com/docs/features/console/assets/zones)、[连接方式](https://www.jumpserver.com/docs/features/workbench/web-terminal/asset-connection)、[角色](https://www.jumpserver.com/docs/features/system-settings/general/roles)、[账号](https://www.jumpserver.com/docs/features/console/accounts)、[命令过滤](https://www.jumpserver.com/docs/features/console/policies/acls/command-filter)、[版本对比](https://www.jumpserver.com/docs/reference/compare-editions)、[产品介绍（中文）](https://docs.fit2cloud.com/jumpserver/v4/)
- 监控系统：[Prometheus](https://prometheus.io/docs/introduction/overview/)、[配合 Grafana](https://prometheus.io/docs/visualization/grafana/)、[Zabbix](https://www.zabbix.com/documentation/current/en/manual/introduction/about)
